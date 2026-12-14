package main

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/alexbeatnik/manul-browser/core/pkg/config"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/lifecycle"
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
