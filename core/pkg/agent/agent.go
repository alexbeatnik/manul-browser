// Package agent is the batteries-included facade for embedding Manul Browser in
// agent and assistant applications.
//
// It owns the entire browser lifecycle so a consumer never has to spawn
// Chrome, speak CDP, or assemble the runtime/scorer pipeline itself:
//
//	sess, err := agent.Launch(ctx, agent.Options{Headless: true})
//	defer sess.Close()
//	v, _ := sess.Read(ctx, "the order total")   // zero-scan text read
//	out, _ := sess.Step(ctx, "Click the 'Checkout' button")
//
// The API returns compact, agent-friendly results (no full scorer breakdown)
// and machine-readable failure reasons, so callers don't have to parse
// human-readable error strings.
//
// Concurrency: a Session owns one runtime.Runtime, which is single-goroutine
// by design (see the package docs in pkg/runtime). Do not call methods on the
// same Session from multiple goroutines concurrently — Session serializes its
// own calls with a mutex to make accidental misuse safe, but it does not make
// concurrent browser work parallel. For parallel hunts, use one Session per
// goroutine (or pkg/worker).
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/alexbeatnik/manul-browser/core/pkg/browser"
	"github.com/alexbeatnik/manul-browser/core/pkg/config"
	"github.com/alexbeatnik/manul-browser/core/pkg/data"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/explain"
	"github.com/alexbeatnik/manul-browser/core/pkg/heuristics"
	"github.com/alexbeatnik/manul-browser/core/pkg/runtime"
	"github.com/alexbeatnik/manul-browser/core/pkg/scan"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

// Options configures a Session.
type Options struct {
	// Headless runs the browser without a visible window. Default: false.
	Headless bool
	// Port is the debug port for a Launch-managed browser. 0 → the browser
	// picks a free port.
	// Ignored by Attach. Connect uses it to both probe for an existing Chrome
	// (0 → probes 9222) and, failing that, to Launch one.
	Port int
	// CDPURL is an explicit CDP HTTP endpoint (e.g. "http://127.0.0.1:9222").
	// Used by Connect: when set it takes precedence over Port for the
	// attach probe. Ignored by Launch.
	CDPURL string
	// ExecutablePath overrides the browser binary location (Launch only).
	ExecutablePath string
	// UserDataDir overrides the browser profile directory (Launch only).
	// Empty → a unique temp profile is created and removed on Close.
	UserDataDir string
	// Browser selects the engine to launch: "chromium" (default) or
	// "firefox". Empty falls back to Config.Browser, then to Chromium.
	// Ignored by Attach, which infers the protocol from the endpoint.
	Browser string
	// Config is the engine configuration. Zero value → config.Default().
	Config *config.Config
	// Logger sinks engine logs. Nil → a logger that discards output, so an
	// embedding app's stdout/stderr stays clean unless it opts in.
	Logger *utils.Logger
}

// Session is a live, owned browser connection plus the targeting runtime.
// Create one with Launch (Manul Browser spawns Chrome) or Attach (connect to an
// already-running Chrome). Always Close it.
type Session struct {
	mu       sync.Mutex
	rt       *runtime.Runtime
	page     browser.Page
	proc     browser.Process // non-nil only when this Session launched the browser
	endpoint string          // protocol endpoint, for opening background tabs
	closed   bool
	// cfg and logger are what the session's runtime was made with, for the
	// runtimes RunSuiteFile makes. isolate is whether a suite's hunts each
	// get a browser context of their own: config.Isolate, in a browser this
	// session launched on a profile of its own.
	cfg     config.Config
	logger  *utils.Logger
	isolate bool
}

// Launch spawns a browser process owned by Manul Browser, attaches to its
// first page, and returns a ready Session. The process (and its temp profile,
// when one was created) is torn down by Close.
//
// Which browser it is comes from Options.Browser, or Config.Browser when that
// is empty: Chromium is driven over CDP, Firefox over WebDriver BiDi.
func Launch(ctx context.Context, opts Options) (*Session, error) {
	launchOpts := browser.DefaultLaunchOptions()
	launchOpts.Browser = opts.browserName()
	launchOpts.Headless = opts.Headless
	if opts.Port != 0 {
		launchOpts.Port = opts.Port
	}
	if opts.ExecutablePath != "" {
		launchOpts.ExecutablePath = opts.ExecutablePath
	}
	if opts.UserDataDir != "" {
		launchOpts.UserDataDir = opts.UserDataDir
	}
	// The language and the binary come from the engine configuration, as
	// they do for `manul run`; Launch used to drop both, so a session asked
	// for en-US whatever `locale` said.
	if opts.Config != nil {
		launchOpts.Locale = opts.Config.Locale
		launchOpts.Args = opts.Config.BrowserArgs
		if opts.Config.Channel != nil {
			launchOpts.Channel = *opts.Config.Channel
		}
	}

	proc, err := browser.Launch(ctx, launchOpts)
	if err != nil {
		return nil, fmt.Errorf("agent: launch browser: %w", err)
	}

	page, err := attachPage(ctx, func(ctx context.Context) (browser.Page, error) {
		return browser.Connect(proc.Endpoint()).FirstPage(ctx)
	})
	if err != nil {
		_ = proc.Close()
		return nil, fmt.Errorf("agent: attach to launched browser: %w", err)
	}

	sess := newSession(opts, page, proc, proc.Endpoint())
	sess.isolate = sess.cfg.Isolate && opts.UserDataDir == ""
	return sess, nil
}

// browserName resolves the engine to launch: the explicit option first, then
// the engine configuration, then the Chromium default.
func (o Options) browserName() string {
	if o.Browser != "" {
		return o.Browser
	}
	if o.Config != nil {
		return o.Config.Browser
	}
	return ""
}

// Attach connects to an already-running browser at the given endpoint — a CDP
// HTTP endpoint for Chromium ("http://127.0.0.1:9222"), or a WebDriver BiDi
// WebSocket URL for Firefox ("ws://127.0.0.1:9222/session"). Manul Browser
// does NOT own that process, so Close leaves it running. When urlSubstr is
// non-empty, the most recently active page whose URL contains it is selected;
// otherwise the first page.
func Attach(ctx context.Context, cdpURL, urlSubstr string, opts Options) (*Session, error) {
	if cdpURL == "" {
		return nil, fmt.Errorf("agent: Attach requires a CDP endpoint URL")
	}
	page, err := attachPage(ctx, func(ctx context.Context) (browser.Page, error) {
		return browser.Connect(cdpURL).PageMatching(ctx, urlSubstr)
	})
	if err != nil {
		return nil, fmt.Errorf("agent: attach: %w", err)
	}
	return newSession(opts, page, nil, cdpURL), nil
}

// attachPage runs attach so that ctx bounds how long attaching may take but
// not how long the page it returns lives.
//
// A page connection is closed when the context it was dialled with ends. That
// suits a run, which owns its context for as long as it owns the page. It does
// not suit a Session: ctx here typically scopes the one call that created it,
// the browser is deliberately left running past that call, and a Session whose
// browser is alive and whose connection is not answers nothing. Only Close
// ends a Session.
func attachPage(ctx context.Context, attach func(context.Context) (browser.Page, error)) (browser.Page, error) {
	type result struct {
		page browser.Page
		err  error
	}
	done := make(chan result, 1)
	go func() {
		page, err := attach(context.WithoutCancel(ctx))
		done <- result{page, err}
	}()
	select {
	case r := <-done:
		return r.page, r.err
	case <-ctx.Done():
		// Gave up waiting. Whatever the attempt still produces is not wanted.
		go func() {
			if r := <-done; r.page != nil {
				_ = r.page.Close()
			}
		}()
		return nil, ctx.Err()
	}
}

func newSession(opts Options, page browser.Page, proc browser.Process, endpoint string) *Session {
	cfg := config.Default()
	if opts.Config != nil {
		cfg = *opts.Config
	}
	logger := opts.Logger
	if logger == nil {
		// Truly discard: utils.NewLogger(nil) writes to os.Stdout (the nil is
		// the optional logFile, not the sink), which would corrupt the
		// structured JSON the CLI/agent consumers parse. Route to io.Discard.
		logger = utils.NewLoggerTo(io.Discard, nil)
	}
	return &Session{
		rt:       runtime.New(cfg, page, logger),
		page:     page,
		proc:     proc,
		endpoint: endpoint,
		cfg:      cfg,
		logger:   logger,
	}
}

// Close releases the page connection and, when this Session launched the
// browser, terminates that process and removes any temp profile it created.
// Safe to call multiple times.
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true

	var firstErr error
	if s.page != nil {
		if err := s.page.Close(); err != nil {
			firstErr = err
		}
	}
	if s.proc != nil {
		if err := s.proc.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// Value is the result of a Read.
type Value struct {
	// Text is the extracted, trimmed text. Empty when Found is false, and
	// when the target is a form control that holds nothing.
	Text string
	// Found reports whether the target resolved: to non-empty text, or to a
	// form control, whose current value Text then carries even if empty.
	Found bool
	// Reason classifies the outcome — ReasonOK when Found, ReasonNotFound
	// otherwise. Lets a caller branch without string-matching. (Read uses the
	// dedicated extraction probe, not the scorer pipeline, so it cannot offer
	// Near candidates — use Step/Map to retarget after a miss.)
	Reason Reason
}

// Read extracts the text of the element matching target, using only the
// dedicated extraction probe — a single CDP round-trip with no full-DOM
// snapshot. This is the cheapest way for an agent to read one piece of the
// page (a heading, a price, a status) without paying for a whole page scan.
//
// A target that names a form control — by its label, placeholder, aria-label,
// name, id or test id — reads what the control currently holds, which is how
// a value written by FILL is read back. A <select> answers with the option it
// shows as selected.
//
// A target that doesn't resolve (or resolves to empty) returns Found=false
// with a nil error — "nothing there" is a normal answer, not a failure.
func (s *Session) Read(ctx context.Context, target string) (Value, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return Value{}, fmt.Errorf("agent: session closed")
	}

	cmd := dsl.Command{
		Type:            dsl.CmdExtract,
		Target:          target,
		ExtractVar:      "_agent_read",
		InteractionMode: dsl.ModeNone,
	}
	res, err := s.rt.RunCommand(ctx, cmd)
	if err != nil {
		// CmdExtract reports "not found or empty" as an error; for Read we
		// translate that into a clean not-found rather than surfacing it as
		// a failure the caller has to string-match. Surface the top
		// candidates so the caller can retarget without a follow-up scan.
		if isNotFound(res, err) {
			return Value{Found: false, Reason: ReasonNotFound}, nil
		}
		return Value{}, fmt.Errorf("agent: read %q: %w", target, err)
	}
	// A form control that holds nothing was still found.
	found := res.ActionValue != "" || runtime.ExtractedFromField(res)
	reason := ReasonOK
	if !found {
		reason = ReasonNotFound
	}
	return Value{Text: res.ActionValue, Found: found, Reason: reason}, nil
}

// ErrBadSelector is returned by ReadText for a selector that is not valid CSS.
var ErrBadSelector = errors.New("not a valid CSS selector")

// ReadText returns the case-preserved, shadow-DOM-aware visible text of the
// page, sanitized of markup noise (base64 blobs, data-* attributes, SVG path
// data) so it's fit to hand to an LLM. Pass a CSS selector to scope extraction
// to one region; pass "" for the whole document body.
//
// A selector that matches nothing returns "" with a nil error — the region is
// not there, which is not the same as the whole page. A selector that cannot
// parse returns ErrBadSelector.
//
// This complements Read: Read resolves ONE element by a human label and
// returns its value; ReadText dumps a whole region's prose — the right tool
// when an agent needs to read content the semantic scan can't see (dynamic
// answer panels, article bodies). It is a single probe round-trip — no full
// snapshot, no scan.
func (s *Session) ReadText(ctx context.Context, selector string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", fmt.Errorf("agent: session closed")
	}

	raw, err := s.rt.Page().CallProbe(ctx, heuristics.BuildPageTextProbe(), selector)
	if err != nil {
		return "", fmt.Errorf("agent: read text: %w", err)
	}
	var refusal struct {
		InvalidSelector bool `json:"invalidSelector"`
	}
	if json.Unmarshal(raw, &refusal) == nil && refusal.InvalidSelector {
		return "", fmt.Errorf("agent: read text: %q: %w", selector, ErrBadSelector)
	}
	// CallProbe returns the JSON-encoded string value; unquote it.
	var text string
	if jsonErr := json.Unmarshal(raw, &text); jsonErr != nil {
		// Some backends hand back the bare string; use it as-is.
		text = string(raw)
	}
	return sanitizeText(text), nil
}

// sanitizeText strips markup noise from page text so an LLM isn't drowned in
// base64 blobs, data-* attribute dumps, or SVG path data. Mirrors the cleanup
// consumers (e.g. OS-MANUL) previously hand-rolled around raw CDP text.
func sanitizeText(raw string) string {
	if raw == "" {
		return ""
	}
	var cleaned []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// Base64 / data URIs.
		if strings.HasPrefix(line, "data:image/") || strings.HasPrefix(line, "data:text/") ||
			(len(line) > 80 && !strings.Contains(line, " ") && !strings.Contains(line, "-")) {
			continue
		}
		// HTML attribute / framework noise.
		if strings.HasPrefix(line, "data-") || strings.HasPrefix(line, "jsaction=") ||
			strings.HasPrefix(line, "jscontroller=") || strings.HasPrefix(line, "jsuid=") {
			continue
		}
		// SVG path data (long M…Z command strings).
		if strings.Contains(line, "M") && strings.Contains(line, "Z") && len(line) > 100 {
			continue
		}
		// Drop consecutive duplicate lines (repeated nav/chrome text) so the
		// LLM isn't billed for the same string twice in a row.
		if len(cleaned) > 0 && cleaned[len(cleaned)-1] == line {
			continue
		}
		cleaned = append(cleaned, line)
	}
	return strings.Join(cleaned, "\n")
}

// TruncateText caps text to maxChars (counted by rune), appending a short
// "[+N chars truncated]" marker so a consumer knows the read was budgeted.
// maxChars <= 0 returns s unchanged. This is the cheap way for an LLM caller
// to bound how much page prose lands in a prompt.
func TruncateText(s string, maxChars int) string {
	if maxChars <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= maxChars {
		return s
	}
	dropped := len(runes) - maxChars
	return strings.TrimRight(string(runes[:maxChars]), " \n") +
		fmt.Sprintf("\n[+%d chars truncated]", dropped)
}

// Reason is the agent-facing, machine-readable classification of a step's
// outcome. It mirrors explain.FailureReason but is owned by the agent API so
// callers depend on a stable surface, not on internal runtime types.
type Reason string

const (
	ReasonOK           Reason = "ok"
	ReasonNotFound     Reason = "not_found"
	ReasonAmbiguous    Reason = "ambiguous"
	ReasonTimeout      Reason = "timeout"
	ReasonVerifyFailed Reason = "verify_failed"
	ReasonActionFailed Reason = "action_failed"
)

func reasonFrom(fr explain.FailureReason) Reason {
	switch fr {
	case explain.ReasonNotFound:
		return ReasonNotFound
	case explain.ReasonAmbiguous:
		return ReasonAmbiguous
	case explain.ReasonTimeout:
		return ReasonTimeout
	case explain.ReasonVerifyFailed:
		return ReasonVerifyFailed
	case explain.ReasonActionFailed:
		return ReasonActionFailed
	default:
		return ReasonActionFailed
	}
}

// Cand is a compact candidate: just the human-visible label and its score.
// Surfaced on a failed/low-confidence Step so an agent can retarget ("you
// almost matched 'Log In' at 0.18") without a follow-up page scan.
type Cand struct {
	Text  string  `json:"text"`
	Score float64 `json:"score"`
}

// StepOutcome is the compact result of one Step — the agent-facing subset of
// explain.ExecutionResult, with the full scorer breakdown deliberately dropped.
type StepOutcome struct {
	// OK is true when the step succeeded.
	OK bool `json:"ok"`
	// Step is the raw DSL line that was executed (e.g. "CLICK 'Login'").
	// Carried so DescribeForLLM can echo the exact command back to a model.
	Step string `json:"step,omitempty"`
	// Action is the lowercase command kind (click, fill, navigate, …).
	Action string `json:"action"`
	// Value is the value used/extracted (fill value, extracted text, URL).
	Value string `json:"value,omitempty"`
	// URL is the page URL after the step ran.
	URL string `json:"url,omitempty"`
	// Page is what pages/ calls that page, when it has a name for it.
	Page string `json:"page,omitempty"`
	// Reason classifies the outcome — ReasonOK on success.
	Reason Reason `json:"reason"`
	// Error is the raw error message when OK is false (for logs/diagnostics).
	Error string `json:"error,omitempty"`
	// Score is the winning candidate's score (0 when no target was resolved).
	Score float64 `json:"score,omitempty"`
	// Near lists the top candidates, populated only when the step failed to
	// resolve a target or matched with low confidence. Empty otherwise.
	Near []Cand `json:"near,omitempty"`
}

// lowConfidence is the score below which a "successful" target match is worth
// surfacing candidates for. Picked to match OS-MANUL's empirically-tuned 0.35.
const lowConfidence = 0.35

// Step runs a single plain-English instruction (one DSL line, e.g.
// "Click the 'Login' button") and returns a compact outcome. Failures carry a
// machine-readable Reason and, for target-resolution problems, the top
// candidates in Near — so an agent can correct course without scanning.
func (s *Session) Step(ctx context.Context, instruction string) (StepOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return StepOutcome{}, fmt.Errorf("agent: session closed")
	}

	hunt, perr := dsl.Parse(strings.NewReader(instruction))
	if perr != nil {
		return StepOutcome{OK: false, Reason: ReasonActionFailed, Error: perr.Error()}, perr
	}
	if len(hunt.Commands) == 0 {
		return StepOutcome{OK: true, Reason: ReasonOK}, nil
	}

	if c := hunt.Commands[0]; c.Type == dsl.CmdUse || c.Type == dsl.CmdCallStep {
		return s.useBlock(ctx, instruction, hunt)
	}
	res, execErr := s.rt.RunCommand(ctx, hunt.Commands[0])
	return outcomeFrom(res, execErr), execErr
}

// useBlock runs a step that is USE <block>: the block's commands, one after
// another, on the session's runtime, stopping at the first that fails.
//
// A block exists only once a hunt's imports are resolved and its blocks
// expanded, which run_hunt does and a single step did not: USE Login.SignIn
// through the MCP step tool found no block, though the same line passed in a
// hunt. A page file's block is found in pages/ as a hunt finds it, and its
// @var: defaults are set at import scope, below what the session has set.
func (s *Session) useBlock(ctx context.Context, instruction string, hunt *dsl.Hunt) (StepOutcome, error) {
	fail := func(err error) (StepOutcome, error) {
		return StepOutcome{OK: false, Step: instruction, Action: "use", Reason: ReasonActionFailed, Error: err.Error()}, err
	}
	if err := dsl.ResolveImports(hunt); err != nil {
		return fail(err)
	}
	if err := hunt.Expand(); err != nil {
		return fail(err)
	}
	s.rt.SetImportVars(hunt.ImportVars)
	out := StepOutcome{OK: true, Step: instruction, Action: "use", Reason: ReasonOK}
	for _, c := range hunt.Commands {
		res, err := s.rt.RunCommand(ctx, c)
		step := outcomeFrom(res, err)
		if err != nil {
			// What failed is a line of the block: say which.
			step.Step = instruction + ": " + strings.TrimSpace(c.Raw)
			return step, err
		}
		if step.URL != "" {
			out.URL, out.Page = step.URL, step.Page
		}
	}
	return out, nil
}

// RunOutcome is the compact aggregate of running a whole hunt script.
type RunOutcome struct {
	OK         bool          `json:"ok"`
	URL        string        `json:"url,omitempty"`
	Page       string        `json:"page,omitempty"`
	TotalSteps int           `json:"total_steps"`
	Passed     int           `json:"passed"`
	Failed     int           `json:"failed"`
	Results    []StepOutcome `json:"results,omitempty"`
	Duration   int64         `json:"duration_ms"`
}

// Run executes a full .hunt script (multiple lines, STEP blocks, loops, etc.)
// against the session's page and returns a compact aggregate. Per-step compact
// outcomes are in Steps_, in order. Use this for the "agent emits a whole
// script" path; use Step for one-instruction-at-a-time control.
func (s *Session) Run(ctx context.Context, huntScript string) (RunOutcome, error) {
	return s.run(ctx, huntScript, "<agent>")
}

// RunFile executes the .hunt file at path. Unlike Run on the file's text, it
// keeps the file's location: `@import:` and MOCK paths resolve relative to the
// hunt, exactly as they do under `manul run <file>`.
func (s *Session) RunFile(ctx context.Context, path string) (RunOutcome, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return RunOutcome{}, fmt.Errorf("agent: read hunt: %w", err)
	}
	return s.run(ctx, string(src), path)
}

func (s *Session) run(ctx context.Context, huntScript, sourcePath string) (RunOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return RunOutcome{}, fmt.Errorf("agent: session closed")
	}
	return s.runWith(ctx, huntScript, sourcePath, func() (*runtime.Runtime, func(), error) {
		return s.rt, func() {}, nil
	})
}

// RunSuiteFile runs one hunt of a suite, with the variables the suite's hooks
// published at global scope. In a browser this session launched on a profile
// of its own (config.Isolate), each @data: row runs in a browser context of
// its own on a fresh Runtime, as a hunt of `manul run` does: a suite's hunts
// shared the session's tab, and the cookies and storage one left were there
// for the next. Otherwise it runs on the session's own page, as RunFile does.
func (s *Session) RunSuiteFile(ctx context.Context, path string, globals map[string]string) (RunOutcome, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return RunOutcome{}, fmt.Errorf("agent: read hunt: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return RunOutcome{}, fmt.Errorf("agent: session closed")
	}
	if !s.isolate {
		s.rt.SetGlobalVars(globals)
		return s.runWith(ctx, string(src), path, func() (*runtime.Runtime, func(), error) {
			return s.rt, func() {}, nil
		})
	}
	return s.runWith(ctx, string(src), path, func() (*runtime.Runtime, func(), error) {
		page, err := browser.Connect(s.endpoint).IsolatedPage(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("agent: open a browser context for the hunt: %w", err)
		}
		rt := runtime.New(s.cfg, page, s.logger)
		rt.SetGlobalVars(globals)
		return rt, func() { _ = page.Close() }, nil
	})
}

// runWith runs a hunt once per @data: row, each row on the Runtime rowRuntime
// gives it, released when the row is done. The caller holds s.mu.
func (s *Session) runWith(ctx context.Context, huntScript, sourcePath string, rowRuntime func() (*runtime.Runtime, func(), error)) (RunOutcome, error) {

	hunt, perr := dsl.Parse(strings.NewReader(huntScript))
	if perr != nil {
		return RunOutcome{}, fmt.Errorf("agent: parse hunt: %w", perr)
	}
	hunt.SourcePath = sourcePath
	if err := dsl.ResolveImports(hunt); err != nil {
		return RunOutcome{}, fmt.Errorf("agent: resolve imports: %w", err)
	}
	if err := hunt.Expand(); err != nil {
		return RunOutcome{}, fmt.Errorf("agent: expand hunt: %w", err)
	}

	// Once per @data: row, as `manul run` does — a single pass for a hunt
	// without one. The outcome adds the rows up.
	rows, derr := data.RowsFor(hunt.DataFile, hunt.SourcePath)
	if derr != nil {
		return RunOutcome{}, fmt.Errorf("agent: load data file: %w", derr)
	}

	out := RunOutcome{OK: true}
	var runErr error
	// The final URL lives on RunOutcome; per-step URLs are only emitted
	// when they CHANGE from the previous step, so a multi-step run on one
	// page doesn't repeat the same URL on every StepOutcome.
	prevURL := ""
	for _, row := range rows {
		rt, release, rerr := rowRuntime()
		if rerr != nil {
			return out, rerr
		}
		hr, err := rt.RunHunt(ctx, hunt, row)
		if url := lastURL(hrResults(hr)); url != "" {
			out.URL = url
			out.Page = rt.PageName(url)
		}
		release()
		if err != nil && runErr == nil {
			runErr = err
		}
		if hr == nil {
			out.OK = false
			continue
		}
		out.OK = out.OK && hr.Success
		out.TotalSteps += hr.TotalSteps
		out.Passed += hr.Passed
		out.Failed += hr.Failed
		out.Duration += hr.TotalDurationMS
		for _, r := range hr.Results {
			so := outcomeFrom(r, errFromResult(r))
			if so.URL == prevURL {
				so.URL, so.Page = "", ""
			} else if so.URL != "" {
				prevURL = so.URL
			}
			out.Results = append(out.Results, so)
		}
	}
	return out, runErr
}

func hrResults(hr *explain.HuntResult) []explain.ExecutionResult {
	if hr == nil {
		return nil
	}
	return hr.Results
}

// errFromResult reconstructs a non-nil error for a recorded failed step so
// outcomeFrom classifies it correctly. The HuntResult stores the message, not
// the error value.
func errFromResult(r explain.ExecutionResult) error {
	if r.Success {
		return nil
	}
	if r.Error != "" {
		return fmt.Errorf("%s", r.Error)
	}
	return fmt.Errorf("step failed")
}

func lastURL(results []explain.ExecutionResult) string {
	for i := len(results) - 1; i >= 0; i-- {
		if results[i].PageURL != "" {
			return results[i].PageURL
		}
	}
	return ""
}

// outcomeFrom collapses a full ExecutionResult into the compact StepOutcome,
// attaching Near candidates on failure or low-confidence success.
func outcomeFrom(res explain.ExecutionResult, execErr error) StepOutcome {
	out := StepOutcome{
		OK:     execErr == nil,
		Step:   res.Step,
		Action: res.ActionPerformed,
		Value:  res.ActionValue,
		URL:    res.PageURL,
		Page:   res.PageName,
		Score:  res.WinnerScore,
		Error:  res.Error,
	}
	if execErr == nil {
		out.Reason = ReasonOK
		// Surface candidates even on success when the match was weak, so the
		// agent can decide whether the click really landed where intended.
		if res.WinnerScore > 0 && res.WinnerScore < lowConfidence {
			out.Near = topCandidates(res.RankedCandidates, 3)
		}
		return out
	}
	out.Reason = reasonFrom(res.FailureReason)
	out.Near = topCandidates(res.RankedCandidates, 3)
	return out
}

// topCandidates trims the ranked list to the n most descriptive labels.
func topCandidates(cands []explain.Candidate, n int) []Cand {
	out := make([]Cand, 0, n)
	// One label once: three "Add to basket" buttons told an agent nothing it
	// could act on, and took the places of the labels that might have.
	seen := map[string]bool{}
	for _, c := range cands {
		if len(out) >= n {
			break
		}
		label := candidateLabel(c)
		key := strings.ToLower(strings.TrimSpace(label))
		if label == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, Cand{Text: label, Score: c.Score.Total})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// candidateLabel picks the most human-meaningful string for a candidate, in
// the order a person would name the element.
func candidateLabel(c explain.Candidate) string {
	for _, s := range []string{c.VisibleText, c.AriaLabel, c.Placeholder} {
		if t := strings.TrimSpace(s); t != "" {
			return t
		}
	}
	return ""
}

// MapBudget bounds a Map call so the result stays cheap for an LLM prompt.
type MapBudget struct {
	// MaxPerGroup caps how many elements are returned per landmark group.
	// 0 → DefaultMaxPerGroup.
	MaxPerGroup int
	// IncludeUnlabeled keeps elements with no human-visible label. Off by
	// default — unlabeled controls are rarely useful targets for an agent.
	IncludeUnlabeled bool
}

// DefaultMaxPerGroup is the per-group cap when MapBudget.MaxPerGroup is 0.
const DefaultMaxPerGroup = 8

// MapElement is one interactive element in a PageMap group.
type MapElement struct {
	Label string `json:"label"`
	Role  string `json:"role"`
	// Editable marks inputs an agent can FILL (omitted when false).
	Editable bool `json:"editable,omitempty"`
}

// MapGroup is a landmark region and its (budgeted) elements.
type MapGroup struct {
	// Name is the landmark label ("Page", "Main", "Nav: …", "… [shadow]").
	Name string `json:"name"`
	// Elements are the kept, deduped, capped elements in this group.
	Elements []MapElement `json:"elements"`
	// Truncated is how many elements were dropped by the per-group cap.
	Truncated int `json:"truncated,omitempty"`
}

// PageMap is the landmark-grouped, budgeted view of the current page. Groups
// are ordered for an agent: Page first, then useful landmarks (Main / forms /
// results), then chrome (header / nav / footer), then the rest alphabetically.
type PageMap struct {
	URL    string     `json:"url,omitempty"`
	Page   string     `json:"page,omitempty"`
	Groups []MapGroup `json:"groups"`
}

// Map returns a landmark-grouped, budgeted scan of the page currently loaded
// in the session — the structural map an agent uses to pick a target by its
// exact visible label. It runs a single full-scan JS probe (no navigation,
// no Chrome lifecycle) and applies the budget in Go.
//
// This is the deliberate, bounded alternative to dumping the whole DOM: the
// caller controls the cost via MapBudget, and gets back stable, deduped,
// ranked groups instead of raw element noise.
func (s *Session) Map(ctx context.Context, budget MapBudget) (PageMap, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return PageMap{}, fmt.Errorf("agent: session closed")
	}

	groups, err := scan.ScanCurrentPageFull(ctx, s.rt.Page())
	if err != nil {
		return PageMap{}, fmt.Errorf("agent: map: %w", err)
	}
	// Every iframe the engine enters, as steps reach into them: a payment
	// form or a widget in a frame used to be missing from the map while
	// CLICK and FILL found it, so an agent was never shown what it could
	// act on there. A frame's groups are named after the frame; one that
	// cannot be scanned is left out, as the snapshot leaves it out.
	for _, f := range s.rt.Frames(ctx) {
		fctx, cancel := context.WithTimeout(ctx, frameScanTimeout)
		fg, ferr := scan.ScanCurrentPageFull(fctx, f.Page)
		cancel()
		if ferr != nil {
			continue
		}
		where := frameName(f.URL)
		for name, els := range fg {
			key := name + " (in frame " + where + ")"
			groups[key] = append(groups[key], els...)
		}
	}

	max := budget.MaxPerGroup
	if max <= 0 {
		max = DefaultMaxPerGroup
	}

	url, _ := s.rt.Page().CurrentURL(ctx)
	pm := PageMap{URL: url, Page: s.rt.PageName(url)}

	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sortGroupsForAgent(names)

	for _, name := range names {
		kept := dedupeUseful(groups[name], budget.IncludeUnlabeled)
		if len(kept) == 0 {
			continue
		}
		g := MapGroup{Name: name}
		if len(kept) > max {
			g.Truncated = len(kept) - max
			kept = kept[:max]
		}
		for _, e := range kept {
			role := e.Role
			if role == "" {
				role = e.Tag
			}
			g.Elements = append(g.Elements, MapElement{Label: strings.TrimSpace(e.Label), Role: role, Editable: e.Editable})
		}
		pm.Groups = append(pm.Groups, g)
	}
	return pm, nil
}

// frameScanTimeout bounds the scan of one iframe, so an ad frame that hangs
// does not stall the map.
const frameScanTimeout = 2 * time.Second

// frameName is how a frame's groups are told apart in the map: its host, or
// its URL when it has none (about:blank, a data: URL).
func frameName(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	if raw == "" {
		return "about:blank"
	}
	return raw
}

// dedupeUseful drops unlabeled (unless allowed) and duplicate-label elements,
// preserving order. Mirrors the filtering a consumer would otherwise hand-roll.
func dedupeUseful(items []scan.FullElement, includeUnlabeled bool) []scan.FullElement {
	seen := make(map[string]bool, len(items))
	out := make([]scan.FullElement, 0, len(items))
	for _, e := range items {
		label := strings.TrimSpace(e.Label)
		if label == "" && !includeUnlabeled {
			continue
		}
		key := strings.ToLower(label)
		if key == "" {
			key = e.Tag + "|" + e.Locator
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, e)
	}
	return out
}

// sortGroupsForAgent orders landmark groups so the most target-rich regions
// come first. The ranking is guidance, not contract — callers should treat
// the order as a hint. Within the same rank, groups sort alphabetically.
func sortGroupsForAgent(groups []string) {
	sort.Slice(groups, func(i, j int) bool {
		ri, rj := groupRank(groups[i]), groupRank(groups[j])
		if ri != rj {
			return ri < rj
		}
		return groups[i] < groups[j]
	})
}

func groupRank(name string) int {
	u := strings.ToUpper(name)
	switch {
	case u == "PAGE":
		return 0
	case strings.HasPrefix(u, "MAIN"):
		return 1
	case strings.Contains(u, "SEARCH") || strings.Contains(u, "RESULT"):
		return 2
	case strings.HasPrefix(u, "FORM") || strings.HasPrefix(u, "DIALOG"):
		return 3
	case strings.HasPrefix(u, "ARTICLE") || strings.HasPrefix(u, "SECTION"):
		return 4
	case strings.HasPrefix(u, "HEADER") || strings.Contains(u, "MASTHEAD"):
		return 7
	case strings.HasPrefix(u, "NAV"):
		return 8
	case strings.HasPrefix(u, "ASIDE") || strings.HasPrefix(u, "SIDEBAR"):
		return 9
	case strings.HasPrefix(u, "FOOTER"):
		return 10
	}
	return 5
}

// isNotFound reports whether an EXTRACT result represents "target resolved to
// nothing" rather than a real execution failure (probe crash, page gone, etc).
// CmdExtract signals empty/missing targets via a sentinel error message; we
// match it here so Read can map it to a clean Found=false.
func isNotFound(res explain.ExecutionResult, err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "extract target not found or empty")
}
