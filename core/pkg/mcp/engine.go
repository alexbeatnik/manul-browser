package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/alexbeatnik/manul-browser/core/pkg/outcome"
)

// This file is the backend manul-mcp drives: the engine as a child process,
// `manul serve --stdio`, spoken to over the session protocol in
// spec/protocol.md — the way the Python and Node bindings speak to it. The
// MCP server carries no engine of its own, so a policy can allow one program
// and block the other.

// EngineOptions say which engine to start and what to open in it.
type EngineOptions struct {
	// Binary is the manul executable.
	Binary string
	// Verbose passes --verbose to the engine.
	Verbose bool
	// Open is the session the engine opens: launch or attach, and with what.
	Open OpenArgs
	// Stderr receives the engine's log. Nil discards it.
	Stderr io.Writer
}

// OpenArgs are the arguments of the protocol's open command. An empty field
// is left to the engine's configuration: manul.config.json in the working
// directory, then MANUL_* variables.
type OpenArgs struct {
	Mode           string `json:"mode,omitempty"`
	CDP            string `json:"cdp,omitempty"`
	Browser        string `json:"browser,omitempty"`
	Headless       *bool  `json:"headless,omitempty"`
	ExecutablePath string `json:"executablePath,omitempty"`
	Channel        string `json:"channel,omitempty"`
	UserDataDir    string `json:"userDataDir,omitempty"`
	Locale         string `json:"locale,omitempty"`
}

// engineEnv is what the engine is started with on top of this process's own
// environment. Nothing is written beside the client's working directory,
// which for a desktop app may be anywhere, or not writable at all.
var engineEnv = []string{"MANUL_SCREENSHOT=none", "MANUL_HTML_REPORT=false"}

// errEngineGone is a call to an engine that has exited: the browser went with
// it, and the server opens a new one as it does for a closed window.
var errEngineGone = errors.New("the engine (manul serve) exited")

// closeGrace is how long Close waits for the engine to close its browser and
// exit before it is killed.
const closeGrace = 10 * time.Second

// EngineOpener opens a session in a new engine process for each call: the
// first tool call that needs a browser, and again after the browser or the
// engine has gone away.
func EngineOpener(o EngineOptions) Opener {
	return func(ctx context.Context) (Backend, error) {
		e, err := startEngine(ctx, o)
		if err != nil {
			return nil, err
		}
		var opened struct {
			Mode string `json:"mode"`
		}
		if err := e.call(ctx, "open", o.Open, &opened); err != nil {
			_ = e.Close()
			return nil, err
		}
		// The engine decides: --cdp, --attach, browser_mode in the config.
		e.attached = opened.Mode == "attach"
		return e, nil
	}
}

type engine struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser

	// attached is a session the engine attached to a running browser, as its
	// answer to open says, rather than one it launched.
	attached bool

	writeMu sync.Mutex

	mu      sync.Mutex
	next    int
	pending map[int]chan engineReply
	gone    error

	exited chan struct{} // closed when the engine's output ends
	ready  chan string   // the protocol version of its ready event
}

type engineError struct {
	Code    string          `json:"code"`
	Message string          `json:"message"`
	Outcome json.RawMessage `json:"outcome"`
}

func (e *engineError) Error() string { return e.Message }

type engineReply struct {
	ID       *int            `json:"id"`
	OK       bool            `json:"ok"`
	Result   json.RawMessage `json:"result"`
	Error    *engineError    `json:"error"`
	Event    string          `json:"event"`
	Protocol string          `json:"protocol"`
}

func startEngine(ctx context.Context, o EngineOptions) (*engine, error) {
	args := []string{"serve", "--stdio"}
	if o.Verbose {
		args = append(args, "--verbose")
	}
	// Not bound to ctx: the engine outlives the call that started it.
	cmd := exec.Command(o.Binary, args...)
	cmd.Env = append(os.Environ(), engineEnv...)
	cmd.Stderr = o.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", o.Binary, err)
	}
	e := &engine{
		cmd:     cmd,
		stdin:   stdin,
		pending: map[int]chan engineReply{},
		exited:  make(chan struct{}),
		ready:   make(chan string, 1),
	}
	go e.readLoop(stdout)

	select {
	case protocol := <-e.ready:
		if major, _, _ := strings.Cut(protocol, "."); major != "1" {
			_ = e.Close()
			return nil, fmt.Errorf("%s speaks session protocol %s; this manul-mcp speaks 1.x", o.Binary, protocol)
		}
		return e, nil
	case <-e.exited:
		_ = cmd.Wait()
		return nil, fmt.Errorf("%s exited before it was ready (%v)", o.Binary, cmd.ProcessState)
	case <-ctx.Done():
		_ = e.Close()
		return nil, ctx.Err()
	}
}

// readLoop hands each reply to the call waiting for it. A reply nobody waits
// for — the call was cancelled — is dropped, and so is anything that is not
// a reply: this client registers no handlers, so the engine has nothing to
// ask it.
func (e *engine) readLoop(stdout io.Reader) {
	r := bufio.NewReaderSize(stdout, 64*1024)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var rep engineReply
			if json.Unmarshal(line, &rep) == nil {
				switch {
				case rep.Event == "ready":
					select {
					case e.ready <- rep.Protocol:
					default:
					}
				case rep.ID != nil:
					e.mu.Lock()
					ch := e.pending[*rep.ID]
					delete(e.pending, *rep.ID)
					e.mu.Unlock()
					if ch != nil {
						ch <- rep
					}
				}
			}
		}
		if err != nil {
			e.mu.Lock()
			e.gone = errEngineGone
			for id, ch := range e.pending {
				close(ch)
				delete(e.pending, id)
			}
			e.mu.Unlock()
			close(e.exited)
			return
		}
	}
}

// call sends one command and decodes its result into result, when given. A
// reply with ok:false comes back as an *engineError.
func (e *engine) call(ctx context.Context, cmd string, args, result any) error {
	e.mu.Lock()
	if e.gone != nil {
		e.mu.Unlock()
		return e.gone
	}
	e.next++
	id := e.next
	ch := make(chan engineReply, 1)
	e.pending[id] = ch
	e.mu.Unlock()

	line, err := json.Marshal(map[string]any{"id": id, "cmd": cmd, "args": args})
	if err != nil {
		e.forget(id)
		return err
	}
	e.writeMu.Lock()
	_, err = e.stdin.Write(append(line, '\n'))
	e.writeMu.Unlock()
	if err != nil {
		e.forget(id)
		return fmt.Errorf("%w: %v", errEngineGone, err)
	}

	select {
	case rep, ok := <-ch:
		if !ok {
			return errEngineGone
		}
		if !rep.OK {
			if rep.Error == nil {
				return fmt.Errorf("%s failed", cmd)
			}
			return rep.Error
		}
		if result == nil {
			return nil
		}
		if err := json.Unmarshal(rep.Result, result); err != nil {
			return fmt.Errorf("decode %s: %w", cmd, err)
		}
		return nil
	case <-ctx.Done():
		// The engine finishes the command; nobody reads its answer.
		e.forget(id)
		return ctx.Err()
	}
}

func (e *engine) forget(id int) {
	e.mu.Lock()
	delete(e.pending, id)
	e.mu.Unlock()
}

func (e *engine) Step(ctx context.Context, instruction string) (outcome.StepOutcome, error) {
	var out outcome.StepOutcome
	if err := e.call(ctx, "run-step", map[string]string{"step": instruction}, &out); err != nil {
		return outcome.StepOutcome{Step: instruction, Reason: outcome.ReasonActionFailed, Error: err.Error()}, err
	}
	if !out.OK {
		msg := out.Error
		if msg == "" {
			msg = "step failed"
		}
		return out, errors.New(msg)
	}
	return out, nil
}

// Run runs a script. A run with a failed step is an error reply that carries
// the run's outcome, which is what the model is told.
func (e *engine) Run(ctx context.Context, huntScript string) (outcome.RunOutcome, error) {
	var out outcome.RunOutcome
	err := e.call(ctx, "run", map[string]string{"source": huntScript}, &out)
	var ee *engineError
	if errors.As(err, &ee) && len(ee.Outcome) > 0 {
		if json.Unmarshal(ee.Outcome, &out) != nil {
			out = outcome.RunOutcome{}
		}
	}
	return out, err
}

func (e *engine) Map(ctx context.Context, budget outcome.MapBudget) (outcome.PageMap, error) {
	var pm outcome.PageMap
	err := e.call(ctx, "map", map[string]any{"maxPerGroup": budget.MaxPerGroup, "includeUnlabeled": budget.IncludeUnlabeled}, &pm)
	return pm, err
}

func (e *engine) Read(ctx context.Context, target string) (outcome.Value, error) {
	var v struct {
		Value  string `json:"value"`
		Found  bool   `json:"found"`
		Reason string `json:"reason"`
	}
	if err := e.call(ctx, "read", map[string]string{"label": target}, &v); err != nil {
		return outcome.Value{}, err
	}
	return outcome.Value{Text: v.Value, Found: v.Found, Reason: outcome.Reason(v.Reason)}, nil
}

func (e *engine) ReadText(ctx context.Context, selector string, maxChars int) (string, error) {
	// The protocol reads by label or by selector, and the page-text probe
	// reads the body for an empty selector: "body" is the same region.
	if selector == "" {
		selector = "body"
	}
	var t struct {
		Text string `json:"text"`
	}
	err := e.call(ctx, "read", map[string]any{"selector": selector, "maxChars": maxChars}, &t)
	var ee *engineError
	if errors.As(err, &ee) && ee.Code == "bad_request" && strings.Contains(ee.Message, outcome.ErrBadSelector.Error()) {
		return "", fmt.Errorf("%s: %w", ee.Message, outcome.ErrBadSelector)
	}
	return t.Text, err
}

// Attached reports whether the session is attached to a browser the engine
// did not launch.
func (e *engine) Attached() bool { return e.attached }

// Close ends the engine's input, which closes its session and the browser it
// launched, and waits for it to exit; one that does not is killed.
func (e *engine) Close() error {
	_ = e.stdin.Close()
	done := make(chan error, 1)
	go func() { done <- e.cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(closeGrace):
		_ = e.cmd.Process.Kill()
		<-done
	}
	return nil
}
