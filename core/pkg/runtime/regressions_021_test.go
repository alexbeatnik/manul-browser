package runtime

import (
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/explain"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

// A step of [SETUP] or [TEARDOWN] reports that block, not the STEP before
// it. A teardown after STEP 1 reported "STEP 1: Mission", and once a failed
// cleanup no longer failed the hunt, an editor that places results by their
// block showed STEP 1 failed in a hunt that had passed.
func TestSetupAndTeardownStepsReportTheirOwnBlock(t *testing.T) {
	src := "[SETUP]\nPRINT 'setting up'\n[END SETUP]\n" +
		"STEP 1: Mission\n    PRINT 'mission'\n" +
		"[TEARDOWN]\nPRINT 'cleaning up'\nIF 'Nowhere' is present:\n    PRINT 'never'\nELSE:\n    VERIFY that 'Nowhere to be found' is present\n[END TEARDOWN]\n"
	res, err := runSource(t, &MockPage{}, src)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Success {
		t.Errorf("the hunt failed: the teardown's failure counted")
	}
	want := map[string]string{
		"PRINT 'setting up'":                           "[SETUP]",
		"PRINT 'mission'":                              "STEP 1: Mission",
		"PRINT 'cleaning up'":                          "[TEARDOWN]",
		"VERIFY that 'Nowhere to be found' is present": "[TEARDOWN]",
	}
	seen := 0
	for _, r := range res.Results {
		if r.Block {
			if r.StepBlock != "[TEARDOWN]" {
				t.Errorf("the teardown's IF reports block %q", r.StepBlock)
			}
			continue
		}
		block, ok := want[r.Step]
		if !ok {
			continue
		}
		seen++
		if r.StepBlock != block {
			t.Errorf("%s reports block %q, want %q", r.Step, r.StepBlock, block)
		}
	}
	if seen != len(want) {
		t.Errorf("saw %d of the %d steps: %+v", seen, len(want), res.Results)
	}
}

// A debug pause that ends without a line — the browser's abort, here — left
// the reader it had started blocked on stdin. The next pause started another,
// the two raced for the next line, and the line went to the pause that was
// over: the next one waited for ever.
func TestDebug_APauseThatEndsWithoutALineLeavesTheNextItsInput(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	stdin, stdout := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = r, devnull
	resetDebugInput()
	defer func() {
		os.Stdin, os.Stdout = stdin, stdout
		_ = w.Close()
		_ = devnull.Close()
	}()

	cfg := regConfig()
	cfg.DebugMode = true
	logger := utils.NewLoggerTo(nopWriter{}, nil)
	parse := func() *dsl.Hunt {
		h, err := dsl.Parse(strings.NewReader("PRINT 'paused here'\n"))
		if err != nil {
			t.Fatal(err)
		}
		return h
	}

	aborting := &MockPage{EvalResult: func(expr string) ([]byte, bool) {
		if strings.Contains(expr, "__manul_debug_action") {
			return []byte(`"abort"`), true
		}
		return nil, false
	}}
	if _, err := New(cfg, aborting, logger).RunHunt(context.Background(), parse()); err == nil {
		t.Fatal("the pause was not aborted")
	}

	// Typed for the next pause, before it begins.
	if _, err := w.Write([]byte("next\n")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := New(cfg, &MockPage{}, logger).RunHunt(ctx, parse())
		done <- err
	}()
	if err := <-done; err != nil {
		t.Fatalf("the next pause did not get its line: %v", err)
	}
}

// A CLICK that a dropdown shortcut handles pauses under --debug. The pause
// came after resolution, which the shortcut, clicking first, never reached:
// the step ran without stopping.
func TestDebug_ADropdownShortcutPausesFirst(t *testing.T) {
	in, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_ = inW.Close() // no input: each pause goes on to the next step
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, stdout := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = in, outW
	resetDebugInput()
	var captured bytes.Buffer
	copied := make(chan struct{})
	go func() { _, _ = io.Copy(&captured, outR); close(copied) }()

	cfg := regConfig()
	cfg.DebugMode = true
	page := &MockPage{EvalResult: func(expr string) ([]byte, bool) {
		if strings.Contains(expr, "triggerSelectors") {
			return []byte("true"), true
		}
		return nil, false
	}}
	hunt, err := dsl.Parse(strings.NewReader("CLICK the 'Country dropdown'\n"))
	if err != nil {
		t.Fatal(err)
	}
	res, runErr := New(cfg, page, utils.NewLoggerTo(nopWriter{}, nil)).RunHunt(context.Background(), hunt)

	os.Stdin, os.Stdout = stdin, stdout
	_ = outW.Close()
	<-copied
	resetDebugInput()
	if runErr != nil {
		t.Fatal(runErr)
	}
	if len(res.Results) == 0 || res.Results[0].ProbeMetadata["resolution_strategy"] != "dropdown-trigger-direct" {
		t.Fatalf("the shortcut did not take the click: %+v", res.Results)
	}
	if !strings.Contains(captured.String(), "MANUL_DEBUG_PAUSE") {
		t.Errorf("the step did not pause; stdout: %q", captured.String())
	}
}

// resetDebugInput lets the next pause start the debugger's reader afresh, on
// whatever os.Stdin is then: another test's pause may have started it on the
// test binary's own input, which is over at once.
func resetDebugInput() {
	debugInput.once = sync.Once{}
	debugInput.lines = nil
	debugInput.from = nil
}

func printedValues(res *explain.HuntResult) []string {
	var printed []string
	for _, r := range res.Results {
		if r.CommandType == string(dsl.CmdPrint) {
			printed = append(printed, r.ActionValue)
		}
	}
	return printed
}

// A FOR EACH's variable is the loop's own, as REPEAT's counter is. It was
// left at the last item, over a value of the same name the hunt had before
// the loop: an inner loop over {n} left the outer one at its last item.
func TestForEach_TheLoopVariableIsTheLoopsOwn(t *testing.T) {
	src := "SET {n} = before\n" +
		"FOR EACH {n} IN Ada, Grace:\n    PRINT 'in {n}'\n" +
		"PRINT 'after {n}'\n"
	res, err := runSource(t, &MockPage{}, src)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(printedValues(res), ","); got != "in Ada,in Grace,after before" {
		t.Errorf("printed %s", got)
	}
}

// A hunt's @var: values are its own. A runtime that runs one hunt after
// another — a session's — kept the first one's, and the second, which set
// no role, ran as the first's admin.
func TestRunHunt_AHuntDoesNotInheritTheLastOnesVars(t *testing.T) {
	rt := New(regConfig(), &MockPage{}, utils.NewLoggerTo(nopWriter{}, nil))
	first, err := dsl.Parse(strings.NewReader("@var: {role} = admin\nPRINT 'role {role}'\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.RunHunt(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	second, err := dsl.Parse(strings.NewReader("PRINT 'role {role}'\n"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := rt.RunHunt(context.Background(), second)
	if err != nil {
		t.Fatal(err)
	}
	if got := printedValues(res); len(got) != 1 || strings.Contains(got[0], "admin") {
		t.Errorf("the second hunt printed %v", got)
	}
}

// A hunt's file is where its relative paths are found while it runs, and
// only then: a session's steps after it looked for their files beside it.
func TestRunHunt_TheHuntsFileIsForgottenAfterIt(t *testing.T) {
	rt := New(regConfig(), &MockPage{}, utils.NewLoggerTo(nopWriter{}, nil))
	hunt, err := dsl.Parse(strings.NewReader("PRINT 'x'\n"))
	if err != nil {
		t.Fatal(err)
	}
	hunt.SourcePath = "/suites/shop/checkout.hunt"
	if _, err := rt.RunHunt(context.Background(), hunt); err != nil {
		t.Fatal(err)
	}
	if rt.sourcePath != "" {
		t.Errorf("after the hunt its file is still %q", rt.sourcePath)
	}
}

// An explicit wait lasts at least as long as the configured timeout. With
// timeout 30000 a CLICK waited 30 s for its target, and WAIT FOR for the same
// one gave up after 15.
func TestExplicitWait_IsAtLeastTheConfiguredTimeout(t *testing.T) {
	cfg := regConfig()
	cfg.DefaultTimeout = 30 * time.Second
	if got := New(cfg, &MockPage{}, nil).explicitWait(); got != 30*time.Second {
		t.Errorf("with timeout 30s an explicit wait is %s", got)
	}
	cfg.DefaultTimeout = 5 * time.Second
	if got := New(cfg, &MockPage{}, nil).explicitWait(); got != 15*time.Second {
		t.Errorf("with timeout 5s an explicit wait is %s, want the 15s it always was", got)
	}
}

// A timeout under the default of 5 s is asked for to fail fast, and WAIT FOR
// went on for its 15 s whatever `--timeout 2s` said. One between the default
// and 15 s is asked for to be patient, and must not make a wait shorter:
// Krok runs with --timeout 10s. 0 turns off waiting for a target, not WAIT FOR.
func TestExplicitWait_ATimeoutUnderTheDefaultBoundsIt(t *testing.T) {
	for timeout, want := range map[time.Duration]time.Duration{
		0:                       15 * time.Second,
		300 * time.Millisecond:  300 * time.Millisecond,
		2 * time.Second:         2 * time.Second,
		4999 * time.Millisecond: 4999 * time.Millisecond,
		5 * time.Second:         15 * time.Second,
		10 * time.Second:        15 * time.Second,
		20 * time.Second:        20 * time.Second,
	} {
		cfg := regConfig()
		cfg.DefaultTimeout = timeout
		if got := New(cfg, &MockPage{}, nil).explicitWait(); got != want {
			t.Errorf("with timeout %s an explicit wait is %s, want %s", timeout, got, want)
		}
	}
}
