package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexbeatnik/manul-browser/core/pkg/outcome"
)

// The engine the tests start is this test binary: with MCP_FAKE_ENGINE set it
// plays `manul serve --stdio`, answering with the protocol's shapes and
// writing every request, with the environment it was started in, to
// MCP_FAKE_LOG.
func TestMain(m *testing.M) {
	if os.Getenv("MCP_FAKE_ENGINE") == "1" {
		fakeEngine()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakeEngine() {
	logf, _ := os.OpenFile(os.Getenv("MCP_FAKE_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	defer logf.Close()
	fmt.Fprintf(logf, "argv %s screenshot=%s report=%s\n", strings.Join(os.Args[1:], " "), os.Getenv("MANUL_SCREENSHOT"), os.Getenv("MANUL_HTML_REPORT"))
	out := json.NewEncoder(os.Stdout)
	protocol := os.Getenv("MCP_FAKE_PROTOCOL")
	if protocol == "" {
		protocol = "1.1"
	}
	_ = out.Encode(map[string]any{"event": "ready", "protocol": protocol, "engine": "fake"})
	// An event in between is not a reply, and a reply nobody asked for is
	// dropped.
	_ = out.Encode(map[string]any{"event": "log", "level": "warn", "message": "noise"})

	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<20)
	for in.Scan() {
		var req struct {
			ID   json.RawMessage `json:"id"`
			Cmd  string          `json:"cmd"`
			Args json.RawMessage `json:"args"`
		}
		_ = json.Unmarshal(in.Bytes(), &req)
		fmt.Fprintf(logf, "%s %s\n", req.Cmd, req.Args)
		ok := func(result any) { _ = out.Encode(map[string]any{"id": req.ID, "ok": true, "result": result}) }
		fail := func(e map[string]any) { _ = out.Encode(map[string]any{"id": req.ID, "ok": false, "error": e}) }
		var a struct {
			Step, Source, Label, Selector string
			MaxChars                      int
		}
		_ = json.Unmarshal(req.Args, &a)
		switch req.Cmd {
		case "open":
			var o OpenArgs
			_ = json.Unmarshal(req.Args, &o)
			mode := "launch"
			if o.Mode != "" {
				mode = o.Mode
			}
			ok(map[string]any{"mode": mode})
		case "run-step":
			switch a.Step {
			case "CLICK 'Gone'":
				os.Exit(3)
			case "CLICK 'Pay'":
				ok(outcome.StepOutcome{Step: a.Step, Action: "click", Reason: outcome.ReasonNotFound, Error: "no element matches", URL: "https://shop.test/cart",
					Near: []outcome.Cand{{Text: "Pay now", Score: 0.4}}})
			default:
				ok(outcome.StepOutcome{OK: true, Step: a.Step, Action: "click", URL: "https://shop.test/", Reason: outcome.ReasonOK, Score: 1})
			}
		case "run":
			if strings.Contains(a.Source, "Done") {
				fail(map[string]any{"code": "step_failed", "message": "verification failed: 'Done' is not present", "outcome": outcome.RunOutcome{
					TotalSteps: 2, Passed: 1, Failed: 1, URL: "https://shop.test/",
					Results: []outcome.StepOutcome{
						{OK: true, Step: "NAVIGATE to https://shop.test/", Action: "navigate", Reason: outcome.ReasonOK},
						{Step: "VERIFY that 'Done' is present", Action: "verify", Reason: outcome.ReasonVerifyFailed, Error: "verification failed: 'Done' is not present"},
					}}})
				continue
			}
			if strings.Contains(a.Source, "NAVGATE") {
				fail(map[string]any{"code": "step_failed", "message": "agent: parse hunt: unknown command NAVGATE"})
				continue
			}
			ok(outcome.RunOutcome{OK: true, TotalSteps: 1, Passed: 1, URL: "https://shop.test/"})
		case "map":
			ok(outcome.PageMap{URL: "https://shop.test/", Page: "Shop", Groups: []outcome.MapGroup{
				{Name: "Main", Elements: []outcome.MapElement{{Label: "Add to cart", Role: "button"}}},
			}})
		case "read":
			switch {
			case a.Label == "Order total":
				ok(map[string]any{"value": "$61.20", "found": true, "reason": "ok"})
			case a.Label != "":
				ok(map[string]any{"value": "", "found": false, "reason": "not_found"})
			case a.Selector == "#bad[":
				fail(map[string]any{"code": "bad_request", "message": `agent: read text: "#bad[": not a valid CSS selector`})
			default:
				ok(map[string]any{"text": outcome.TruncateText(strings.Repeat("word ", 10), a.MaxChars), "selector": a.Selector})
			}
		default:
			fail(map[string]any{"code": "bad_request", "message": "unknown cmd"})
		}
	}
	fmt.Fprintln(logf, "eof")
}

// startFake starts the MCP server on an engine that is this test binary, and
// returns the client and the path of the engine's log.
func startFake(t *testing.T, open OpenArgs) (*client, string) {
	t.Helper()
	log := filepath.Join(t.TempDir(), "engine.log")
	t.Setenv("MCP_FAKE_ENGINE", "1")
	t.Setenv("MCP_FAKE_LOG", log)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return start(t, EngineOpener(EngineOptions{Binary: self, Open: open})), log
}

func engineLog(t *testing.T, path string) string {
	t.Helper()
	b, _ := os.ReadFile(path)
	return string(b)
}

// manul-mcp carries no engine: every tool is a command to `manul serve`, and
// the answers are rendered for the model as they were when the engine was
// built in.
func TestEngine_TheToolsAreTheSessionProtocol(t *testing.T) {
	on := true
	c, log := startFake(t, OpenArgs{Browser: "firefox", Headless: &on, Locale: "uk-UA", Channel: "firefox-esr", UserDataDir: "/tmp/profile"})

	if out, isErr := c.call("step", map[string]any{"step": "CLICK 'Sign in'"}); isErr || !strings.HasPrefix(out, "OK: CLICK 'Sign in'") {
		t.Errorf("step: %v %q", isErr, out)
	}
	if out, isErr := c.call("step", map[string]any{"step": "CLICK 'Pay'"}); !isErr || !strings.Contains(out, "'Pay now' (0.40)") || !strings.Contains(out, "https://shop.test/cart") {
		t.Errorf("failed step: %v %q", isErr, out)
	}
	if out, isErr := c.call("map", nil); isErr || !strings.Contains(out, "'Add to cart' [button — CLICK]") || !strings.Contains(out, "Shop (https://shop.test/)") {
		t.Errorf("map: %v %q", isErr, out)
	}
	if out, isErr := c.call("read", map[string]any{"target": "Order total"}); isErr || out != "$61.20" {
		t.Errorf("read: %v %q", isErr, out)
	}
	if out, isErr := c.call("read", map[string]any{"target": "Tax"}); !isErr || !strings.Contains(out, "Nothing on the page is labelled") {
		t.Errorf("read, not found: %v %q", isErr, out)
	}
	if out, isErr := c.call("read_text", map[string]any{"max_chars": 9}); isErr || !strings.HasSuffix(out, "[+41 chars truncated]") {
		t.Errorf("read_text: %v %q", isErr, out)
	}
	if out, isErr := c.call("read_text", map[string]any{"selector": "#bad["}); !isErr || !strings.Contains(out, `"#bad[" is not a valid CSS selector`) {
		t.Errorf("read_text, bad selector: %v %q", isErr, out)
	}
	// A run that failed a step says which one, from the outcome the error
	// reply carries.
	out, isErr := c.call("run_hunt", map[string]any{"script": "NAVIGATE to https://shop.test/\nVERIFY that 'Done' is present"})
	if !isErr || !strings.HasPrefix(out, "FAILED: ran 2 step(s) — 1 passed, 1 failed.") ||
		!strings.Contains(out, "OK: NAVIGATE to https://shop.test/") || !strings.Contains(out, "FAILED: VERIFY that 'Done' is present") {
		t.Errorf("run_hunt, failed step: %v %q", isErr, out)
	}
	if out, isErr := c.call("run_hunt", map[string]any{"script": "NAVGATE to x"}); !isErr || !strings.Contains(out, "unknown command NAVGATE") {
		t.Errorf("run_hunt, no step ran: %v %q", isErr, out)
	}
	if c.opens != 1 {
		t.Errorf("the engine was opened %d times, want once", c.opens)
	}

	_ = c.in.Close()
	if err := <-c.done; err != nil {
		t.Fatal(err)
	}
	got := engineLog(t, log)
	for _, want := range []string{
		"argv serve --stdio screenshot=none report=false",
		`open {"browser":"firefox","headless":true,"channel":"firefox-esr","userDataDir":"/tmp/profile","locale":"uk-UA"}`,
		`run-step {"step":"CLICK 'Sign in'"}`,
		`map {"includeUnlabeled":false,"maxPerGroup":0}`,
		`read {"label":"Order total"}`,
		// The whole page is the body, and the engine cuts the text.
		`read {"maxChars":9,"selector":"body"}`,
		`run {"source":"NAVIGATE to https://shop.test/\nVERIFY that 'Done' is present"}`,
		"eof",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the engine did not get %s:\n%s", want, got)
		}
	}
}

// An engine that dies takes the browser with it; the next call starts another,
// as a closed browser window does.
func TestEngine_AnEngineThatExitedIsStartedAgain(t *testing.T) {
	c, log := startFake(t, OpenArgs{})
	if _, isErr := c.call("step", map[string]any{"step": "CLICK 'Sign in'"}); isErr {
		t.Fatal("first step failed")
	}
	out, isErr := c.call("step", map[string]any{"step": "CLICK 'Gone'"})
	if c.opens != 2 || !strings.Contains(out, "a new one was opened") {
		t.Errorf("opens %d, %v %q", c.opens, isErr, out)
	}
	if n := strings.Count(engineLog(t, log), "argv serve --stdio"); n != 2 {
		t.Errorf("%d engines started, want 2", n)
	}
}

// An engine whose protocol has another major version is refused, not driven
// with shapes it does not speak.
func TestEngine_AnotherMajorProtocolIsRefused(t *testing.T) {
	t.Setenv("MCP_FAKE_PROTOCOL", "2.0")
	c, _ := startFake(t, OpenArgs{})
	out, isErr := c.call("map", nil)
	if !isErr || !strings.Contains(out, "speaks session protocol 2.0") {
		t.Errorf("%v %q", isErr, out)
	}
}

// A missing engine is told at the first tool call, and the guide still works.
func TestEngine_AMissingEngineIsToldAtTheFirstCall(t *testing.T) {
	c := start(t, EngineOpener(EngineOptions{Binary: filepath.Join(t.TempDir(), "manul")}))
	if out, isErr := c.call("suite_guide", nil); isErr || out == "" {
		t.Errorf("suite_guide: %v", isErr)
	}
	if out, isErr := c.call("map", nil); !isErr || !strings.Contains(out, "Could not start the browser") {
		t.Errorf("%v %q", isErr, out)
	}
}

// A browser the engine attached to is attached to again, and the note says
// so: "a new one was opened" was said, under --cdp, of the same browser
// (found testing Freetter).
func TestEngine_AnAttachedBrowserIsReattachedNotReplaced(t *testing.T) {
	for mode, want := range map[string]string{
		"attach": "the connection to the browser was lost, so manul reattached to it",
		"":       "the browser had been closed, so a new one was opened",
	} {
		c, _ := startFake(t, OpenArgs{Mode: mode, CDP: "http://127.0.0.1:9222"})
		if _, isErr := c.call("step", map[string]any{"step": "CLICK 'Sign in'"}); isErr {
			t.Fatal("first step failed")
		}
		out, _ := c.call("step", map[string]any{"step": "CLICK 'Gone'"})
		if !strings.Contains(out, want) {
			t.Errorf("mode %q: want %q in\n%s", mode, want, out)
		}
	}
}
