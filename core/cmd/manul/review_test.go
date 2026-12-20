package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/alexbeatnik/manul-browser/core/pkg/config"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/lifecycle"
	"github.com/alexbeatnik/manul-browser/core/pkg/pages"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

// --break-lines with a word in it skipped the word; with nothing but words it
// turned the debugger on with no breakpoint, pausing at every step.
func TestParseBreakLines(t *testing.T) {
	if got, err := parseBreakLines(" 3, 9 ,12"); err != nil || len(got) != 3 || got[0] != 3 || got[2] != 12 {
		t.Errorf("3, 9, 12: %v %v", got, err)
	}
	for _, bad := range []string{"3,x", "abc", "0", "-2", " , "} {
		if _, err := parseBreakLines(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

// manul record <URL> [output_file]: the contract's second argument names the
// file, as --output does. It was ignored.
func TestRecordArgs(t *testing.T) {
	const def = "tests/recorded_mission.hunt"
	for _, tc := range []struct {
		args         []string
		output       string
		outputPassed bool
		url, out     string
		fails        bool
	}{
		{args: []string{"https://x.test"}, output: def, url: "https://x.test", out: def},
		{args: []string{"https://x.test", "flows/login.hunt"}, output: def, url: "https://x.test", out: "flows/login.hunt"},
		{args: []string{"https://x.test"}, output: "a.hunt", outputPassed: true, url: "https://x.test", out: "a.hunt"},
		{args: []string{"https://x.test", "b.hunt"}, output: "a.hunt", outputPassed: true, fails: true},
		{args: nil, output: def, fails: true},
		{args: []string{"https://x.test", "a.hunt", "b.hunt"}, output: def, fails: true},
	} {
		url, out, err := recordArgs(tc.args, tc.output, tc.outputPassed)
		if tc.fails {
			if err == nil {
				t.Errorf("%v: took %q %q", tc.args, url, out)
			}
			continue
		}
		if err != nil || url != tc.url || out != tc.out {
			t.Errorf("%v: %q %q %v", tc.args, url, out, err)
		}
	}
}

// A group's teardown runs when its hunt never got a page. With the browser not
// there, the hunt was skipped after the group's before hook had run, and the
// after hook, which lifecycle.go says always runs, did not.
func TestRunSequential_AfterGroupRunsWhenThePageCannotBeOpened(t *testing.T) {
	lifecycle.Reset()
	defer lifecycle.Reset()
	var ran []string
	hook := func(name string) lifecycle.Handler {
		return func(context.Context, *lifecycle.GlobalContext) error {
			ran = append(ran, name)
			return nil
		}
	}
	if err := lifecycle.RegisterBeforeGroup("smoke", hook("before")); err != nil {
		t.Fatal(err)
	}
	if err := lifecycle.RegisterAfterGroup("smoke", hook("after")); err != nil {
		t.Fatal(err)
	}
	hunt, err := dsl.Parse(strings.NewReader("@tags: smoke\nSTEP 1: x\n    PRINT \"x\"\nDONE.\n"))
	if err != nil {
		t.Fatal(err)
	}
	hunt.SourcePath = "smoke.hunt"
	logger := utils.NewLoggerTo(io.Discard, nil)

	// A hunt that never got a page did not run: it is not a failed one.
	failed, notRun := runSequential(context.Background(), config.Default(), []*dsl.Hunt{hunt}, outputOpts{},
		"http://127.0.0.1:1", "", "", logger, lifecycle.NewGlobalContext())
	if failed != 0 || notRun != 1 {
		t.Errorf("failed = %d, not run = %d, want 0 and 1", failed, notRun)
	}
	if strings.Join(ran, ",") != "before,after" {
		t.Errorf("hooks ran: %v", ran)
	}
}

// A hunt that never ran is not a failed one. A browser that never answered
// kept thirty hunts from starting, and the run said "30/30 hunt file(s)
// failed".
func TestRunSummary_CountsWhatDidNotRunApart(t *testing.T) {
	for _, tc := range []struct {
		failed, notRun, total int
		want                  string
	}{
		{0, 0, 3, ""},
		{2, 0, 3, "2/3 hunt file(s) failed"},
		{0, 30, 30, "30/30 hunt file(s) not run"},
		{1, 28, 30, "1/30 hunt file(s) failed, 28 not run"},
	} {
		err := runSummaryErr(tc.failed, tc.notRun, tc.total)
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("runSummaryErr(%d, %d, %d) = %q, want %q", tc.failed, tc.notRun, tc.total, got, tc.want)
		}
	}
}

// --help and -h print the usage of every subcommand. They start with "-",
// and were taken for a flag of run: `manul --help` printed run's flags alone.
func TestIsImplicitRun_HelpIsNotARun(t *testing.T) {
	for _, arg := range []string{"--help", "-help", "-h", "help"} {
		if isImplicitRun(arg) {
			t.Errorf("%s is taken for run", arg)
		}
	}
	for _, arg := range []string{"--headless", "-workers", "x.hunt", "."} {
		if !isImplicitRun(arg) {
			t.Errorf("%s is not taken for run", arg)
		}
	}
}

// manul --help names every flag of run. The VS Code extension up to 0.1.4
// reads from it which flags the engine takes, and 0.2.1 replaced run's own
// list there with a text that left seven out: the extension ran hunts without
// --jsonl, --hooks, --debug and --locale (found updating it to 0.2.2).
func TestUsage_NamesEveryFlagOfRun(t *testing.T) {
	stderrOf := func(print func()) string {
		f, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		was := os.Stderr
		os.Stderr = f
		defer func() { os.Stderr = was }()
		print()
		raw, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	// As the extension reads them.
	listed := regexp.MustCompile(`(?m)^\s+--?([a-z][a-z0-9-]*)\b`)

	usage := map[string]bool{}
	for _, m := range listed.FindAllStringSubmatch(stderrOf(printUsage), -1) {
		usage[m[1]] = true
	}
	flags := listed.FindAllStringSubmatch(stderrOf(func() { _ = cmdRun(nil) }), -1)
	if len(flags) < 20 {
		t.Fatalf("run lists %d flags", len(flags))
	}
	for _, m := range flags {
		if !usage[m[1]] {
			t.Errorf("manul --help leaves out --%s", m[1])
		}
	}
}

// pages list prints what the registry names. It printed the directory and a
// hint to cat the fragments, whatever they held.
func TestListPages_PrintsWhatTheRegistryNames(t *testing.T) {
	dir := t.TempDir()
	frag := `{"site": "https://shop.example/", "Domain": "Shop", "/login": "Sign in"}`
	if err := os.WriteFile(filepath.Join(dir, "shop.example.json"), []byte(frag), 0o644); err != nil {
		t.Fatal(err)
	}
	page := "@page: Checkout\n@url: /checkout\n\nSTEP 1: Pay\n    CLICK 'Pay'\n"
	if err := os.WriteFile(filepath.Join(dir, "checkout.hunt"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	listPages(&out, pages.NewRegistry(dir))
	for _, want := range []string{"https://shop.example/", "Domain  → Shop", "/login  → Sign in", "any site", "/checkout  → Checkout"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("%q is not in:\n%s", want, out.String())
		}
	}

	out.Reset()
	listPages(&out, pages.NewRegistry(t.TempDir()))
	if !strings.HasPrefix(out.String(), "No pages under ") {
		t.Errorf("an empty registry printed %q", out.String())
	}
}

// --cdp implies --attach, whatever the configuration's browser_mode says.
func TestServeMode_CDPAttachesWhateverTheConfigSays(t *testing.T) {
	cfg := config.Default()
	cfg.BrowserMode = config.ModeLaunch
	serveMode(&cfg, "http://127.0.0.1:9333", false, false)
	if cfg.BrowserMode != config.ModeAttach || cfg.CDPEndpoint != "http://127.0.0.1:9333" {
		t.Errorf("--cdp with browser_mode launch: mode %q, endpoint %q", cfg.BrowserMode, cfg.CDPEndpoint)
	}
	cfg = config.Default()
	serveMode(&cfg, "", false, true)
	if cfg.BrowserMode != config.ModeLaunch {
		t.Errorf("--launch: mode %q", cfg.BrowserMode)
	}
}

// map, schema and serve take no positional argument and refuse one. They
// stopped at the first and dropped the rest: `manul map extra --tab shop`
// attached to the first tab.
func TestFlagsOnly_RefusesAPositionalArgument(t *testing.T) {
	if err := cmdSchema([]string{"extra"}); err == nil || !strings.Contains(err.Error(), `unexpected argument "extra"`) {
		t.Errorf("schema extra: %v", err)
	}
	if err := cmdMap([]string{"extra", "--tab", "shop"}); err == nil || !strings.Contains(err.Error(), `unexpected argument "extra"`) {
		t.Errorf("map extra --tab shop: %v", err)
	}
}

// The daemon refuses an engine it cannot launch before it starts. It started,
// and failed each hunt at its scheduled time.
func TestDaemon_RefusesAnUnknownBrowserAtOnce(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.hunt"), []byte("@schedule: every 1 hour\nSTEP 1:\n    WAIT 1\nDONE.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmdDaemon([]string{dir, "--browser", "netscape"}) }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "unsupported browser") {
			t.Errorf("got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the daemon started with --browser netscape")
	}
}

// Every line manul schema gives an agent is a step the parser reads, and
// every placeholder in it lands in the command. "Drag '<label>' to
// '<target>'" parsed with neither end, "Double-click the '<label>'" was not
// a command at all, and "Scroll to '<label>'" scrolled the window.
func TestSchema_EverySyntaxParsesWithEveryPlaceholder(t *testing.T) {
	placeholder := regexp.MustCompile(`<[^<>]+>`)
	for _, v := range engineSchema()["verbs"].([]schemaVerb) {
		// A placeholder that only takes a word of a kind gets one, and is
		// not looked for afterwards.
		literal := map[string]string{"<METHOD>": "GET", "<n>": "2", "<seconds>": "2"}
		n := 0
		filled := placeholder.ReplaceAllStringFunc(v.Syntax, func(p string) string {
			if lit, ok := literal[p]; ok {
				return lit
			}
			n++
			return fmt.Sprintf("zq%d", n)
		})
		// [optional] parts are included; a|b alternatives are tried each.
		filled = strings.NewReplacer("[", "", "]", "").Replace(filled)
		for _, line := range syntaxAlternatives(filled) {
			if v.Verb == "IF" || v.Verb == "WHILE" {
				line = strings.Replace(line, "zq1", "{zq1} == 'b'", 1)
			}
			h, err := dsl.Parse(strings.NewReader(line + "\n    PRINT 'body'\n"))
			if err != nil || len(h.Commands) == 0 {
				t.Errorf("%s: %q does not parse: %v", v.Verb, line, err)
				continue
			}
			cmd := h.Commands[0]
			if cmd.Type == dsl.CmdUnknown {
				t.Errorf("%s: %q is not a command", v.Verb, line)
				continue
			}
			cmd.Raw, cmd.Verb, cmd.Body = "", "", nil
			fields, _ := json.Marshal(cmd)
			for i := 1; i <= n; i++ {
				if tok := fmt.Sprintf("zq%d", i); strings.Contains(line, tok) && !strings.Contains(string(fields), tok) {
					t.Errorf("%s: %q drops %s: %s", v.Verb, line, tok, fields)
				}
			}
		}
	}
}

// syntaxAlternatives expands every word written a|b into one line each.
func syntaxAlternatives(s string) []string {
	out := []string{""}
	for _, w := range strings.Fields(s) {
		alts := []string{w}
		if strings.Contains(w, "|") && !strings.Contains(w, "{") {
			alts = strings.Split(w, "|")
		}
		var next []string
		for _, o := range out {
			for _, a := range alts {
				next = append(next, strings.TrimSpace(o+" "+a))
			}
		}
		out = next
	}
	return out
}
