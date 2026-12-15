package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/alexbeatnik/manul-browser/core/pkg/dom"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/explain"
	"github.com/alexbeatnik/manul-browser/core/pkg/heuristics"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

// prints returns what each PRINT of a run printed, in order.
func prints(res *explain.HuntResult) []string {
	var out []string
	for _, r := range res.Results {
		if r.CommandType == "PRINT" {
			out = append(out, r.ActionValue)
		}
	}
	return out
}

// REPEAT {n} TIMES counts with the value {n} has when it runs. The parser
// wrote the @var:'s value into the line, ignoring the SET after it: the loop
// ran 0 times and passed.
func TestRepeat_CountsWithTheValueSetWhileTheHuntRuns(t *testing.T) {
	res, err := runSource(t, &MockPage{}, "@var: {n} = 0\nSET {n} = 2\nREPEAT {n} TIMES:\n    PRINT 'pass {i}'\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(prints(res), ","); got != "pass 0,pass 1" {
		t.Errorf("printed %q, want two passes", got)
	}
}

// A count below zero is not a number of times. REPEAT -1 TIMES ran nothing
// and passed.
func TestRepeat_ANegativeCountFails(t *testing.T) {
	res, err := runSource(t, &MockPage{}, "REPEAT -1 TIMES:\n    PRINT 'x'\n")
	if err == nil || res.Success {
		t.Fatalf("REPEAT -1 TIMES passed: %v", err)
	}
}

// The counter is the loop's own. An inner REPEAT counts with {i} too, and the
// outer body read the inner loop's last value: 2, 2 where it was 0, 1.
func TestRepeat_AnInnerLoopLeavesTheOuterCounterAlone(t *testing.T) {
	src := "REPEAT 2 TIMES:\n    REPEAT 3 TIMES:\n        PRINT 'inner'\n    PRINT 'outer {i}'\n"
	res, err := runSource(t, &MockPage{}, src)
	if err != nil {
		t.Fatal(err)
	}
	var outer []string
	for _, p := range prints(res) {
		if strings.HasPrefix(p, "outer") {
			outer = append(outer, p)
		}
	}
	if got := strings.Join(outer, ","); got != "outer 0,outer 1" {
		t.Errorf("outer body printed %q, want outer 0,outer 1", got)
	}
}

// A condition takes @var: values. The parser put them in first, and the
// runtime was asked about admin == 'admin': "unknown condition format".
func TestIf_ComparesAVarDeclaredValue(t *testing.T) {
	for _, cond := range []string{"{role} == 'admin'", "'{role}' == 'admin'", "{role} != 'guest'"} {
		src := "@var: {role} = admin\nIF " + cond + ":\n    PRINT 'yes'\nELSE:\n    PRINT 'no'\n"
		res, err := runSource(t, &MockPage{}, src)
		if err != nil {
			t.Errorf("IF %s: %v", cond, err)
			continue
		}
		if got := strings.Join(prints(res), ","); got != "yes" {
			t.Errorf("IF %s printed %q, want yes", cond, got)
		}
	}

	// ELIF as IF: the branch the value picks.
	src := "@var: {mode} = dark\nIF {mode} == 'light':\n    PRINT 'l'\nELIF {mode} == 'dark':\n    PRINT 'd'\nELSE:\n    PRINT 'other'\n"
	res, err := runSource(t, &MockPage{}, src)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(prints(res), ","); got != "d" {
		t.Errorf("ELIF printed %q, want d", got)
	}
}

// CONTAINS is CONTAINS in any case. In capitals it was not seen, the
// condition was taken for a bare variable, and that was true because it was
// not empty: the wrong branch ran.
func TestIf_ContainsInAnyCase(t *testing.T) {
	for _, op := range []string{"CONTAINS", "Contains", "contains"} {
		src := "SET {role} = admin\nIF {role} " + op + " 'guest':\n    PRINT 'yes'\nELSE:\n    PRINT 'no'\n"
		res, err := runSource(t, &MockPage{}, src)
		if err != nil {
			t.Errorf("%s: %v", op, err)
			continue
		}
		if got := strings.Join(prints(res), ","); got != "no" {
			t.Errorf("IF {role} %s 'guest' printed %q, want no", op, got)
		}
	}
}

// A variable followed by anything but an operator is no known condition, not
// a true one.
func TestIf_AVariableWithAnUnknownOperatorFails(t *testing.T) {
	res, err := runSource(t, &MockPage{}, "SET {n} = 5\nIF {n} > 3:\n    PRINT 'yes'\n")
	if err == nil || res.Success {
		t.Fatalf("IF {n} > 3 passed: %v, printed %q", err, prints(res))
	}
}

// An IF in [SETUP] ends with the block. It went on taking the mission's
// lines, indented under their STEP, and the VERIFY that should have failed
// never ran.
func TestSetup_AnIfEndsWithTheBlock(t *testing.T) {
	for _, section := range []string{"SETUP", "TEARDOWN"} {
		src := "[" + section + "]\nIF false:\n    PRINT 'skip'\n[END " + section + "]\n\nSTEP 1: Test\n    VERIFY that 'Nowhere to be found' is present\n"
		res, err := runSource(t, &MockPage{}, src)
		if err == nil || res.Success {
			t.Errorf("[%s]: the mission's VERIFY of missing text passed", section)
		}
	}
}

// A STEP header closes the blocks opened at its indentation: the step's lines
// are not the IF's before it.
func TestStepHeader_EndsTheIfBeforeIt(t *testing.T) {
	src := "STEP 1: Choose\nIF false:\n    PRINT 'skip'\nSTEP 2: Test\n    PRINT 'step two'\n"
	res, err := runSource(t, &MockPage{}, src)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(prints(res), ","); got != "step two" {
		t.Errorf("printed %q, want step two", got)
	}
}

// VERIFY SOFTLY in the field form is soft. It was read as the hard check, and
// its failure stopped the hunt.
func TestVerifySoftly_TheFieldFormDoesNotStopTheHunt(t *testing.T) {
	email := regEl(1, "input", "")
	email.LabelText = "Email"
	email.Value = "ada@example.com"
	page := &MockPage{Elements: []dom.ElementSnapshot{email}}
	res, err := runSource(t, page, "VERIFY SOFTLY 'Email' has value 'bob@example.com'\nPRINT 'after'\n")
	if err != nil || !res.Success {
		t.Fatalf("a soft check stopped the hunt: %v", err)
	}
	if got := strings.Join(prints(res), ","); got != "after" {
		t.Errorf("printed %q, want the step after it to run", got)
	}
	if len(res.SoftErrors) != 1 || !strings.Contains(res.SoftErrors[0], "bob@example.com") {
		t.Errorf("soft errors: %q", res.SoftErrors)
	}
}

// extractArgsPage records what the extraction probe was asked.
type extractArgsPage struct {
	*MockPage
	args []any
}

func (p *extractArgsPage) CallProbe(ctx context.Context, fn string, arg any) ([]byte, error) {
	if fn == heuristics.BuildExtractProbe() {
		p.args, _ = arg.([]any)
	}
	return p.MockPage.CallProbe(ctx, fn, arg)
}

// EXTRACT takes NEAR, INSIDE and ON. They were parsed and never used: the
// probe was asked for 'Price' on the whole page, and a container that does
// not exist was no reason to fail.
func TestExtract_LooksWhereItsQualifiersPoint(t *testing.T) {
	heading := regEl(1, "h3", "Snow Leopard")
	price := regEl(2, "span", "Price: $31.00")
	page := &extractArgsPage{MockPage: &MockPage{Elements: []dom.ElementSnapshot{heading, price}}}
	hunt, err := dsl.Parse(strings.NewReader("EXTRACT 'Price' NEAR 'Snow Leopard' into {price}\n"))
	if err != nil {
		t.Fatal(err)
	}
	rt := New(regConfig(), page, utils.NewLoggerTo(nopWriter{}, nil))
	if _, err := rt.RunHunt(context.Background(), hunt); err != nil {
		t.Fatal(err)
	}
	if len(page.args) != 3 {
		t.Fatalf("probe args: %#v", page.args)
	}
	scope, _ := page.args[2].(*extractScope)
	if scope == nil || scope.Near != heading.XPath {
		t.Errorf("scope: %#v, want NEAR at %s", page.args[2], heading.XPath)
	}

	res, err := runSource(t, &MockPage{Elements: []dom.ElementSnapshot{price}}, "EXTRACT 'Price' INSIDE 'Missing' into {price}\n")
	if err == nil || res.Success || !strings.Contains(err.Error(), "inside container not found") {
		t.Errorf("INSIDE a container that is not there: %v", err)
	}
}

// Checked and unchecked are states of a box. Asked of <span>Price</span>, its
// IsChecked false read as unchecked, and the check passed.
func TestVerify_CheckedIsAskedOfABox(t *testing.T) {
	page := &MockPage{Elements: []dom.ElementSnapshot{regEl(1, "span", "Price")}}
	for _, step := range []string{"VERIFY that 'Price' is unchecked", "VERIFY that 'Price' is NOT checked"} {
		if res, err := runSource(t, page, step+"\n"); err == nil || res.Success {
			t.Errorf("%s passed on a span", step)
		}
	}
	box := regEl(1, "input", "")
	box.InputType = "checkbox"
	box.LabelText = "Gift wrap"
	if _, err := runSource(t, &MockPage{Elements: []dom.ElementSnapshot{box}}, "VERIFY that 'Gift wrap' is unchecked\n"); err != nil {
		t.Errorf("a box that is unchecked: %v", err)
	}

	res, err := runSource(t, page, "VERIFY SOFTLY that 'Price' is unchecked\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.SoftErrors) != 1 {
		t.Errorf("VERIFY SOFTLY on a span: soft errors %q, want one", res.SoftErrors)
	}
}

// A disabled button exists. The scorer zeroes a disabled element, and IF
// button 'Pay' exists took the score for its absence.
func TestIf_ADisabledButtonExists(t *testing.T) {
	pay := regEl(1, "button", "Pay")
	pay.IsDisabled = true
	res, err := runSource(t, &MockPage{Elements: []dom.ElementSnapshot{pay}}, "IF button 'Pay' exists:\n    PRINT 'yes'\nELSE:\n    PRINT 'no'\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(prints(res), ","); got != "yes" {
		t.Errorf("printed %q, want yes", got)
	}
}

// A failed [TEARDOWN] is logged and does not override the mission's result,
// as the contracts say. It turned a passed hunt into a failed one.
func TestTeardown_AFailureDoesNotFailThePassedMission(t *testing.T) {
	src := "PRINT 'mission'\n[TEARDOWN]\nVERIFY that 'Nowhere to be found' is present\n[END TEARDOWN]\n"
	res, err := runSource(t, &MockPage{}, src)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Success || res.Failed != 0 {
		t.Errorf("success %v, failed %d: the teardown failed the mission", res.Success, res.Failed)
	}
	last := res.Results[len(res.Results)-1]
	if last.CommandType != "VERIFY" || last.Success {
		t.Errorf("the teardown's failed step is not in the results: %+v", last)
	}
}

// A cancelled run still cleans up. The teardown ran on the cancelled context,
// and every step of it failed without running.
func TestTeardown_RunsAfterTheRunWasCancelled(t *testing.T) {
	hunt, err := dsl.Parse(strings.NewReader("PRINT 'one'\nPRINT 'two'\n[TEARDOWN]\nPRINT 'cleaned up'\n[END TEARDOWN]\n"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt := New(regConfig(), &MockPage{}, utils.NewLoggerTo(nopWriter{}, nil))
	rt.SetOnStep(func(explain.ExecutionResult) { cancel() })
	res, _ := rt.RunHunt(ctx, hunt)
	cleaned := false
	for _, r := range res.Results {
		if r.CommandType == "PRINT" && r.ActionValue == "cleaned up" && r.Success {
			cleaned = true
		}
	}
	if !cleaned {
		t.Errorf("the teardown did not run: %+v", res.Results)
	}
}

// The log says what matched. A query that is only the start of the text
// scores up to 0.75, and 'Заявки' on "Заявки 1" was a "High confidence
// match".
func TestClick_TheLogSaysWhetherTheMatchWasExact(t *testing.T) {
	for _, tc := range []struct {
		query, text, want string
	}{
		{"Заявки", "Заявки 1", "Partial match"},
		{"Ранкова кава", "Ранкова кава Домашній оркестр 0:09", "Partial match"},
		{"Заявки", "Заявки", "Exact match"},
	} {
		hunt, err := dsl.Parse(strings.NewReader("CLICK '" + tc.query + "'\n"))
		if err != nil {
			t.Fatal(err)
		}
		var log strings.Builder
		page := &MockPage{Elements: []dom.ElementSnapshot{regEl(1, "button", tc.text)}}
		if _, err := New(regConfig(), page, utils.NewLoggerTo(&log, nil)).RunHunt(context.Background(), hunt); err != nil {
			t.Fatalf("%q on %q: %v", tc.query, tc.text, err)
		}
		line := ""
		for _, l := range strings.Split(log.String(), "\n") {
			if strings.Contains(l, "DOM HEURISTICS") {
				line = l
			}
		}
		if !strings.Contains(line, tc.want+" — '"+tc.query+"'") || strings.Contains(line, "confidence") {
			t.Errorf("%q on %q logged %q, want %s", tc.query, tc.text, line, tc.want)
		}
	}
}
