package runtime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/alexbeatnik/manul-browser/core/pkg/browser"
	"github.com/alexbeatnik/manul-browser/core/pkg/config"
	"github.com/alexbeatnik/manul-browser/core/pkg/dom"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/explain"
	"github.com/alexbeatnik/manul-browser/core/pkg/heuristics"
	"github.com/alexbeatnik/manul-browser/core/pkg/pagejs"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

// Each test here pins a behaviour that was wrong and looked right: the step
// passed, or failed for a reason that pointed somewhere else.

func regEl(id int, tag, text string) dom.ElementSnapshot {
	return dom.ElementSnapshot{
		ID:          id,
		Tag:         tag,
		XPath:       fmt.Sprintf("/html/body/%s[%d]", tag, id),
		VisibleText: text,
		IsVisible:   true,
		Rect:        dom.Rect{Top: float64(id * 40), Left: 10, Width: 100, Height: 30, Bottom: float64(id*40 + 30), Right: 110},
	}
}

func regConfig() config.Config {
	cfg := config.Default()
	cfg.DefaultTimeout = 300 * time.Millisecond
	return cfg
}

// runSource parses src and runs it as a hunt against page.
func runSource(t *testing.T, page *MockPage, src string) (*explain.HuntResult, error) {
	t.Helper()
	return runSourceOn(t, page, src)
}

func runSourceOn(t *testing.T, page browser.Page, src string) (*explain.HuntResult, error) {
	t.Helper()
	hunt, err := dsl.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	rt := New(regConfig(), page, utils.NewLoggerTo(nopWriter{}, nil))
	return rt.RunHunt(context.Background(), hunt)
}

// ── State is readable on a disabled element ──────────────────────────────────

// The scorer zeroes a disabled element, so the one element `is disabled` asks
// about could never be found, and the step failed as "not found".
func TestVerify_DisabledElementIsFound(t *testing.T) {
	button := regEl(1, "button", "Submit")
	button.IsDisabled = true
	page := &MockPage{Elements: []dom.ElementSnapshot{button, regEl(2, "p", "hello")}}

	if _, err := runSource(t, page, "VERIFY that 'Submit' is disabled\n"); err != nil {
		t.Errorf("is disabled: %v", err)
	}

	_, err := runSource(t, page, "VERIFY that 'Submit' is enabled\n")
	if err == nil || !strings.Contains(err.Error(), "actual state disabled") {
		t.Errorf("is enabled: want a state mismatch, got %v", err)
	}
}

func TestVerify_DisabledCheckboxStateIsReadable(t *testing.T) {
	box := regEl(1, "input", "")
	box.InputType = "checkbox"
	box.LabelText = "Terms"
	box.IsChecked = true
	box.IsDisabled = true
	page := &MockPage{Elements: []dom.ElementSnapshot{box}}

	if _, err := runSource(t, page, "VERIFY that 'Terms' is checked\n"); err != nil {
		t.Errorf("a read-only checkbox should still report its state: %v", err)
	}
}

func TestWaitFor_SeesDisabledElement(t *testing.T) {
	button := regEl(1, "button", "Submit")
	button.IsDisabled = true
	page := &MockPage{Elements: []dom.ElementSnapshot{button}}
	rt := New(regConfig(), page, utils.NewLoggerTo(nopWriter{}, nil))

	for _, state := range []string{"disabled", "visible"} {
		ok, err := rt.elementStateSatisfied(context.Background(), dsl.Command{}, "Submit", state)
		if err != nil || !ok {
			t.Errorf("state %q: satisfied=%v err=%v", state, ok, err)
		}
	}
	if ok, _ := rt.elementStateSatisfied(context.Background(), dsl.Command{}, "Submit", "enabled"); ok {
		t.Error("a disabled button reported as enabled")
	}
}

// ── A target that is not there ───────────────────────────────────────────────

// A type hint and the right tag clear the confidence bar on their own, so each
// of these used to act on whichever element of the right kind came first.
func TestAction_TargetWithNoMatchOnThePageIsNotFound(t *testing.T) {
	email := regEl(3, "input", "")
	email.InputType = "text"
	email.Placeholder = "Email"
	terms := regEl(4, "input", "")
	terms.InputType = "checkbox"
	terms.LabelText = "Accept terms"
	page := &MockPage{Elements: []dom.ElementSnapshot{
		regEl(1, "button", "Pay now"), regEl(2, "button", "Cancel order"), email, terms,
	}}

	for _, step := range []string{
		"CLICK the 'Delete account' button",
		"CLICK 'Delete account'",
		"DOUBLE CLICK the 'Delete account' button",
		"HOVER over the 'Delete account' button",
		"FILL 'Phone number' field with '123'",
		"CHECK the checkbox for 'Newsletter'",
	} {
		res, err := runSource(t, page, step+"\n")
		if err == nil {
			t.Errorf("%q acted on a page that has no such target", step)
			continue
		}
		if got := res.Results[0].FailureReason; got != explain.ReasonNotFound {
			t.Errorf("%q: failure reason %q, want not_found (%v)", step, got, err)
		}
	}
	if len(page.Clicks) != 0 || len(page.Inputs) != 0 || terms.IsChecked {
		t.Errorf("the page was touched: clicks=%d inputs=%v", len(page.Clicks), page.Inputs)
	}

	// What is on the page still resolves, exactly and loosely.
	for _, step := range []string{
		"CLICK the 'Pay now' button",
		"CLICK the 'Cancel' button",
		"FILL 'Email' field with 'a@b.c'",
		"CHECK the checkbox for 'Accept terms'",
	} {
		if _, err := runSource(t, page, step+"\n"); err != nil {
			t.Errorf("%q: %v", step, err)
		}
	}
}

// The target is on the page — as a caption beside an unlabelled field. Pass 1
// used to settle for the first field in the document on the strength of its
// tag, before the caption was ever looked at. Later it settled for the caption
// itself, and "filled" the <div>.
func TestFill_CaptionBesideAFieldBeatsAnUnrelatedField(t *testing.T) {
	search := regEl(1, "input", "")
	search.InputType = "text"
	search.Placeholder = "Search"
	search.Rect = dom.Rect{Top: 0, Left: 600, Width: 100, Height: 30, Bottom: 30, Right: 700} // the header, far off
	caption := regEl(2, "div", "Phone number")
	phone := regEl(3, "input", "")
	phone.InputType = "text"
	page := &MockPage{Elements: []dom.ElementSnapshot{search, caption, phone}}

	if _, err := runSource(t, page, "FILL 'Phone number' field with '123'\n"); err != nil {
		t.Fatal(err)
	}
	if got := page.Inputs[phone.XPath]; got != "123" {
		t.Errorf("phone field = %q, want 123; inputs: %v", got, page.Inputs)
	}
}

// A column header names the field beneath it. It matched its own text
// perfectly, took pass 1, and FILL "typed" into the <th> — no error, so the
// step passed and the quantity never changed.
func TestFill_ColumnHeaderNamesTheFieldBelowIt(t *testing.T) {
	header := regEl(1, "th", "Qty.")
	qty := regEl(2, "input", "")
	qty.InputType = "text"
	page := &MockPage{Elements: []dom.ElementSnapshot{header, qty}}

	if _, err := runSource(t, page, "FILL 'Qty.' field with '2'\n"); err != nil {
		t.Fatal(err)
	}
	if got := page.Inputs[qty.XPath]; got != "2" {
		t.Errorf("quantity field = %q, want 2; inputs: %v", got, page.Inputs)
	}
}

// With no field anywhere, FILL fails rather than writing into the text.
func TestFill_NoFieldFailsInsteadOfTypingIntoText(t *testing.T) {
	page := &MockPage{Elements: []dom.ElementSnapshot{regEl(1, "th", "Qty.")}}

	_, err := runSource(t, page, "FILL 'Qty.' field with '2'\n")
	if err == nil || !strings.Contains(err.Error(), "not a field") {
		t.Fatalf("want a not-a-field failure, got %v", err)
	}
	if len(page.Inputs) != 0 {
		t.Errorf("wrote into %v", page.Inputs)
	}
}

func TestSelect_CustomDropdownMissingOptionFails(t *testing.T) {
	combo := regEl(1, "div", "Colour")
	combo.Role = "combobox"
	page := &MockPage{Elements: []dom.ElementSnapshot{
		combo, regEl(2, "li", "Red"), regEl(3, "li", "Green"), regEl(4, "button", "Buy"),
	}}

	_, err := runSource(t, page, "SELECT 'Purple' from the 'Colour' dropdown\n")
	if err == nil || !strings.Contains(err.Error(), "could not find option") {
		t.Fatalf("want a missing-option failure, got %v", err)
	}
	// One click opens the list. A second would be the bystander it used to pick.
	if len(page.Clicks) != 1 {
		t.Errorf("got %d clicks, want 1", len(page.Clicks))
	}

	page.Clicks = nil
	if _, err := runSource(t, page, "SELECT 'Green' from the 'Colour' dropdown\n"); err != nil {
		t.Errorf("an option that exists: %v", err)
	}
}

func TestDrag_MissingSourceOrDestinationFails(t *testing.T) {
	page := &MockPage{Elements: []dom.ElementSnapshot{regEl(1, "div", "Card A"), regEl(2, "div", "Column B")}}

	if _, err := runSource(t, page, "DRAG 'Card A' and drop it into 'Column B'\n"); err != nil {
		t.Fatalf("both present: %v", err)
	}
	_, err := runSource(t, page, "DRAG 'Sprocket' and drop it into 'Column B'\n")
	if err == nil || !strings.Contains(err.Error(), "drag source not found") {
		t.Errorf("missing source: %v", err)
	}
	_, err = runSource(t, page, "DRAG 'Card A' and drop it into 'Nowhere'\n")
	if err == nil || !strings.Contains(err.Error(), "drag destination not found") {
		t.Errorf("missing destination: %v", err)
	}
}

func TestHighlight_UnresolvableTargetFails(t *testing.T) {
	page := &MockPage{Elements: []dom.ElementSnapshot{regEl(1, "button", "Save")}}
	if _, err := runSource(t, page, "HIGHLIGHT the 'Save' button\n"); err != nil {
		t.Errorf("present: %v", err)
	}
	if _, err := runSource(t, page, "HIGHLIGHT the 'Qwertyuiop'\n"); err == nil {
		t.Error("a target nothing matches was highlighted")
	}
}

func TestVerifyField_UnknownLabelIsNotFound(t *testing.T) {
	field := regEl(1, "input", "")
	field.InputType = "text"
	field.LabelText = "Email"
	page := &MockPage{Elements: []dom.ElementSnapshot{field}}

	// The only element has an empty value, which used to satisfy this.
	_, err := runSource(t, page, "VERIFY 'Postcode' field has value ''\n")
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("want not found, got %v", err)
	}
}

// ── VERIFY ───────────────────────────────────────────────────────────────────

type brokenProbePage struct{ *MockPage }

func (p brokenProbePage) CallProbe(context.Context, string, any) ([]byte, error) {
	return nil, errors.New("execution context destroyed")
}

// With the probe failing, "not present" was never observed — it was assumed.
func TestVerify_NegatedDoesNotPassOnAProbeThatNeverAnswered(t *testing.T) {
	rt := New(regConfig(), brokenProbePage{&MockPage{}}, utils.NewLoggerTo(nopWriter{}, nil))
	hunt, _ := dsl.Parse(strings.NewReader("VERIFY that 'Error' is NOT present\n"))
	if _, err := rt.RunHunt(context.Background(), hunt); err == nil {
		t.Fatal("a VERIFY that could not read the page passed")
	}
}

func TestVerifySoftly_FailureIsRecordedAsSoftError(t *testing.T) {
	page := &MockPage{Elements: []dom.ElementSnapshot{regEl(1, "p", "hello")}}
	res, err := runSource(t, page, "VERIFY SOFTLY that 'Zzyzx banner' is present\nPRINT 'still running'\n")
	if err != nil || !res.Success {
		t.Fatalf("a soft failure must not fail the hunt: err=%v", err)
	}
	if len(res.SoftErrors) != 1 || !strings.Contains(res.SoftErrors[0], "Zzyzx banner") {
		t.Errorf("soft errors = %v", res.SoftErrors)
	}
}

// ── Conditions ───────────────────────────────────────────────────────────────

// The documented spelling is `is NOT present`; only the lower-case one worked.
func TestCondition_KeywordsAreCaseInsensitive(t *testing.T) {
	page := &MockPage{Elements: []dom.ElementSnapshot{regEl(1, "h1", "Dashboard")}}
	rt := New(regConfig(), page, utils.NewLoggerTo(nopWriter{}, nil))

	for cond, want := range map[string]bool{
		"'Dashboard' is present":         true,
		"'Dashboard' IS PRESENT":         true,
		"'Dashboard' is NOT present":     false,
		"'Zzyzx' is NOT present":         true,
		"button 'Zzyzx' NOT EXISTS":      true,
		"button 'Zzyzx' doesn’t exist":   true,
		"button 'Zzyzx' not  exists":     true,
		"TRUE":                           true,
		"'Is Present Banner' is present": false,
	} {
		got, err := rt.evaluateCondition(context.Background(), cond)
		if err != nil || got != want {
			t.Errorf("%q: got %v (err %v), want %v", cond, got, err, want)
		}
	}
}

// ── PRESS ────────────────────────────────────────────────────────────────────

type keyPage struct {
	*MockPage
	keys    []string
	focused []string
}

func (p *keyPage) DispatchKey(_ context.Context, key string, modifiers int) error {
	p.keys = append(p.keys, fmt.Sprintf("%s/%d", key, modifiers))
	return nil
}

func (p *keyPage) Focus(_ context.Context, _ int, xpath string) error {
	p.focused = append(p.focused, xpath)
	return nil
}

func TestSplitKeyChord(t *testing.T) {
	for chord, want := range map[string]string{
		"Enter":           "Enter/0",
		"Control+A":       "a/2",
		"ctrl+shift+P":    "p/10",
		"Shift+Tab":       "Tab/8",
		"Shift+A":         "A/8",
		"Alt+F4":          "F4/1",
		"Meta+K":          "k/4",
		"+":               "+/0",
		"Banana+A":        "Banana+A/0",
		"Control+":        "Control+/0",
		"Control + Enter": "Enter/2",
	} {
		key, mods := splitKeyChord(chord)
		if got := fmt.Sprintf("%s/%d", key, mods); got != want {
			t.Errorf("%q: got %s, want %s", chord, got, want)
		}
	}
}

func TestPress_ChordAndTarget(t *testing.T) {
	field := regEl(1, "input", "")
	field.InputType = "text"
	field.LabelText = "Username"
	page := &keyPage{MockPage: &MockPage{Elements: []dom.ElementSnapshot{field, regEl(2, "button", "Go")}}}
	rt := New(regConfig(), page, utils.NewLoggerTo(nopWriter{}, nil))

	hunt, _ := dsl.Parse(strings.NewReader("PRESS Control+A\nPRESS Tab ON 'Username'\n"))
	if _, err := rt.RunHunt(context.Background(), hunt); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(page.keys, " "); got != "a/2 Tab/0" {
		t.Errorf("keys = %q", got)
	}
	if len(page.focused) != 1 || page.focused[0] != field.XPath {
		t.Errorf("focused = %v, want the Username field", page.focused)
	}

	hunt, _ = dsl.Parse(strings.NewReader("PRESS Enter ON 'Zzyzx'\n"))
	if _, err := rt.RunHunt(context.Background(), hunt); err == nil {
		t.Error("PRESS ON a target that is not there should fail, not press anyway")
	}
}

func pressOn(t *testing.T, page *keyPage, src string) error {
	t.Helper()
	hunt, err := dsl.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	_, err = New(regConfig(), page, utils.NewLoggerTo(nopWriter{}, nil)).RunHunt(context.Background(), hunt)
	return err
}

// PRESS took any words for a key's name, and Chromium sent the page a keydown
// with an empty key: PRESS ArowDown pressed nothing and passed. No key of the
// line is pressed when one of them is wrong.
func TestPress_AnUnknownKeyFails(t *testing.T) {
	for step, key := range map[string]string{
		"PRESS NoSuchKey":             `"NoSuchKey"`,
		"PRESS ArowDown 3 TIMES":      `"ArowDown"`,
		"PRESS ArrowDown -3 TIMES":    `"ArrowDown -3 TIMES"`,
		"PRESS 3 TIMES":               `"3 TIMES"`,
		"PRESS Enter THEN NoSuchKey":  `"NoSuchKey"`,
		"PRESS Enter THEN":            `"Enter THEN"`,
		"PRESS Enter 2 TIMES 3 TIMES": `"Enter 2 TIMES"`,
		"PRESS Control+NoSuchKey":     `"NoSuchKey"`,
		"PRESS Banana+A":              `"Banana+A"`,
		"PRESS NoSuchKey ON 'Go'":     `"NoSuchKey"`,
		"PRESS {unset}":               `"{unset}"`,
	} {
		page := &keyPage{MockPage: &MockPage{Elements: []dom.ElementSnapshot{regEl(1, "button", "Go")}}}
		err := pressOn(t, page, step+"\n")
		if err == nil || !strings.Contains(err.Error(), "no key called "+key) {
			t.Errorf("%s: err = %v, want it to name the key %s", step, err, key)
		}
		if len(page.keys)+len(page.focused) != 0 {
			t.Errorf("%s: pressed %v, focused %v", step, page.keys, page.focused)
		}
	}
}

// PRESS ArrowDown 3 TIMES waits for the page after each press, as the PRESS
// of a REPEAT does; the keys THEN joins go out one after another, and the page
// is waited for after the last.
func TestPress_TimesAndThen(t *testing.T) {
	for step, want := range map[string]string{
		"PRESS ArrowDown 3 TIMES":                           "ArrowDown/0 wait ArrowDown/0 wait ArrowDown/0 wait",
		"PRESS arrowdown 1 time":                            "arrowdown/0 wait",
		"PRESS ArrowDown 0 TIMES":                           "",
		"SET {n} = 2\nPRESS Shift+Tab {n} TIMES":            "Tab/8 wait Tab/8 wait",
		"PRESS 3 2 TIMES":                                   "3/0 wait 3/0 wait",
		"PRESS Enter THEN Escape":                           "Enter/0 Escape/0 wait",
		"PRESS Enter then Escape then a":                    "Enter/0 Escape/0 a/0 wait",
		"PRESS ArrowDown 2 TIMES THEN Enter":                "ArrowDown/0 wait ArrowDown/0 Enter/0 wait",
		"PRESS Enter THEN ArrowDown 0 TIMES":                "Enter/0 wait",
		"PRESS ArrowDown 2 TIMES ON 'Go'":                   "focus ArrowDown/0 wait ArrowDown/0 wait",
		"PRESS ArrowDown ON 'Go' 2 TIMES":                   "focus ArrowDown/0 wait ArrowDown/0 wait",
		"PRESS ArrowDown ON 'Go' THEN Enter":                "focus ArrowDown/0 Enter/0 wait",
		"PRESS ArrowDown THEN Enter ON 'Go'":                "focus ArrowDown/0 Enter/0 wait",
		"PRESS Tab ON 'One THEN two 2 TIMES'":               "focus Tab/0 wait",
		"PRESS ArrowDown ON the 'Go' button 2 TIMES THEN a": "focus ArrowDown/0 wait ArrowDown/0 a/0 wait",
	} {
		page := &sequencePage{MockPage: &MockPage{Elements: []dom.ElementSnapshot{
			regEl(1, "button", "Go"), regEl(2, "button", "One THEN two 2 TIMES")}}}
		hunt, err := dsl.Parse(strings.NewReader(step + "\n"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := New(regConfig(), page, utils.NewLoggerTo(nopWriter{}, nil)).RunHunt(context.Background(), hunt); err != nil {
			t.Errorf("%s: %v", step, err)
		}
		if got := strings.Join(page.did, " "); got != want {
			t.Errorf("%s:\n got %q\nwant %q", step, got, want)
		}
	}
}

// With tv_keys a remote's button is pressed with the code the TV sends; the
// other keys stay a keyboard's. A browser that cannot say the code, Firefox,
// fails the step before anything is pressed.
func TestPress_TVKeys(t *testing.T) {
	press := func(page browser.Page, tvKeys, step string) error {
		hunt, err := dsl.Parse(strings.NewReader(step + "\n"))
		if err != nil {
			t.Fatal(err)
		}
		cfg := regConfig()
		cfg.TVKeys = tvKeys
		_, err = New(cfg, page, utils.NewLoggerTo(nopWriter{}, nil)).RunHunt(context.Background(), hunt)
		return err
	}
	remote := &remotePage{keyPage: keyPage{MockPage: &MockPage{}}}
	if err := press(remote, config.SamsungTVKeys, "PRESS MediaPlayPause THEN Back THEN Enter"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(remote.keys, " "); got != "MediaPlayPause=10252 Back=10009 Enter/0" {
		t.Errorf("keys = %q", got)
	}
	plain := &remotePage{keyPage: keyPage{MockPage: &MockPage{}}}
	if err := press(plain, "", "PRESS MediaPlayPause"); err != nil || strings.Join(plain.keys, " ") != "MediaPlayPause/0" {
		t.Errorf("without tv_keys: %q, %v", plain.keys, err)
	}
	if err := press(plain, "", "PRESS Back"); err == nil || !strings.Contains(err.Error(), `no key called "Back"`) {
		t.Errorf("Back without tv_keys: %v", err)
	}
	firefox := &keyPage{MockPage: &MockPage{}}
	if err := press(firefox, config.SamsungTVKeys, "PRESS Enter THEN MediaStop"); err == nil || !strings.Contains(err.Error(), "only Chromium") || len(firefox.keys) > 0 {
		t.Errorf("a page with no codes: %q, %v", firefox.keys, err)
	}
}

type remotePage struct{ keyPage }

func (p *remotePage) DispatchKeyCode(_ context.Context, key string, code, _ int) error {
	p.keys = append(p.keys, fmt.Sprintf("%s=%d", key, code))
	return nil
}

// sequencePage records what a PRESS does in order. The action window closes
// once in every wait for the page (settleNavigation).
type sequencePage struct {
	*MockPage
	did []string
}

func (p *sequencePage) DispatchKey(_ context.Context, key string, modifiers int) error {
	p.did = append(p.did, fmt.Sprintf("%s/%d", key, modifiers))
	return nil
}

func (p *sequencePage) Focus(context.Context, int, string) error {
	p.did = append(p.did, "focus")
	return nil
}

func (p *sequencePage) EvalJS(ctx context.Context, expr string) ([]byte, error) {
	if expr == pagejs.CloseActionWindow {
		p.did = append(p.did, "wait")
	}
	return p.MockPage.EvalJS(ctx, expr)
}

func TestPress_AKeyInAVariable(t *testing.T) {
	page := &keyPage{MockPage: &MockPage{}}
	if err := pressOn(t, page, "SET {key} = ArrowDown\nPRESS {key}\nPRESS Shift+{key}\n"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(page.keys, " "); got != "ArrowDown/0 ArrowDown/8" {
		t.Errorf("keys = %q", got)
	}
}

// ── Variables ────────────────────────────────────────────────────────────────

func TestInterpolate_BareNameEndsAtAWordBoundary(t *testing.T) {
	sv := NewScopedVariables()
	sv.Set("i", "0", LevelRow)
	sv.Set("user", "ann", LevelRow)

	for in, want := range map[string]string{
		"row $i of $items":   "row 0 of $items",
		"$user/$username":    "ann/$username",
		"{user} ${user} $i.": "ann ann 0.",
		"cost: $5":           "cost: $5",
	} {
		if got := sv.Interpolate(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestRepeat_NamedLoopVariable(t *testing.T) {
	res, err := runSource(t, &MockPage{}, "REPEAT 2 TIMES as {n}:\n    PRINT 'n={n}'\n")
	if err != nil {
		t.Fatal(err)
	}
	var printed []string
	for _, r := range res.Results {
		if r.CommandType == string(dsl.CmdPrint) {
			printed = append(printed, r.ActionValue)
		}
	}
	if strings.Join(printed, ",") != "n=0,n=1" {
		t.Errorf("printed %v", printed)
	}
}

// ── Reporting ────────────────────────────────────────────────────────────────

// Every step used to report index 0, so the HTML report numbered them all [1].
func TestResults_CarryStepIndexAndBlock(t *testing.T) {
	res, err := runSource(t, &MockPage{}, "STEP 1: One\n    PRINT 'a'\n    PRINT 'b'\nSTEP 2: Two\n    PRINT 'c'\n")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range res.Results {
		got = append(got, fmt.Sprintf("%s#%d", r.StepBlock, r.StepIndex))
	}
	if want := "STEP 1: One#0,STEP 1: One#1,STEP 2: Two#0"; strings.Join(got, ",") != want {
		t.Errorf("got %v", got)
	}
}

// A variable holding a '%' is data. As a format string it printed %!d(MISSING).
func TestDebugVars_PercentSurvives(t *testing.T) {
	var out bytes.Buffer
	rt := New(regConfig(), &MockPage{}, utils.NewLoggerTo(&out, nil))
	hunt, _ := dsl.Parse(strings.NewReader("SET {q} = a%20b%d\nDEBUG VARS\n"))
	if _, err := rt.RunHunt(context.Background(), hunt); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "q = a%20b%d") || strings.Contains(out.String(), "MISSING") {
		t.Errorf("log mangled the value:\n%s", out.String())
	}
}

func TestMdCell_TruncatesOnACharacterBoundary(t *testing.T) {
	cell := mdCell(strings.Repeat("ї", 80))
	if !utf8.ValidString(cell) {
		t.Errorf("truncation split a character: %q", cell)
	}
	if n := utf8.RuneCountInString(cell); n != 60 {
		t.Errorf("cell is %d characters, want 60", n)
	}
}

// ── Debugger ─────────────────────────────────────────────────────────────────

// The modal sets 'ABORT'; EvalJS returns it as bare bytes. The old check
// decoded it as JSON, which never succeeds on a bare word.
func TestDebugAbortRequested(t *testing.T) {
	for raw, want := range map[string]bool{
		"ABORT":   true,
		`"ABORT"`: true,
		"abort":   true,
		"":        false,
		"null":    false,
	} {
		if got := debugAbortRequested([]byte(raw)); got != want {
			t.Errorf("%q: got %v, want %v", raw, got, want)
		}
	}
}

// ── Reading a field back ─────────────────────────────────────────────────────

// fieldProbePage answers every probe with what the extraction probe sends for
// a form control.
type fieldProbePage struct {
	*MockPage
	answer string
}

func (p fieldProbePage) CallProbe(context.Context, string, any) ([]byte, error) {
	return []byte(p.answer), nil
}

// EXTRACT read text nodes only, so a field came back as its own label. Now the
// probe answers with the field, and an empty one is an answer — not the
// "not found or empty" that empty text is.
func TestExtract_FieldValueIsReadEvenWhenEmpty(t *testing.T) {
	for _, tc := range []struct{ answer, want string }{
		{`{"field":true,"value":"ada@example.com"}`, "ada@example.com"},
		{`{"field":true,"value":""}`, ""},
	} {
		rt := New(regConfig(), fieldProbePage{&MockPage{}, tc.answer}, utils.NewLoggerTo(nopWriter{}, nil))
		rt.vars.Set("e", "stale", LevelRow)
		res, err := rt.RunCommand(context.Background(), dsl.Command{Type: dsl.CmdExtract, Target: "Email", ExtractVar: "e"})
		if err != nil {
			t.Fatalf("%s: %v", tc.answer, err)
		}
		if got, _ := rt.vars.Resolve("e"); got != tc.want || res.ActionValue != tc.want {
			t.Errorf("%s: extracted %q into {e}=%q, want %q", tc.answer, res.ActionValue, got, tc.want)
		}
		if !ExtractedFromField(res) {
			t.Errorf("%s: not reported as a field", tc.answer)
		}
	}

	rt := New(regConfig(), fieldProbePage{&MockPage{}, ""}, utils.NewLoggerTo(nopWriter{}, nil))
	res, err := rt.RunCommand(context.Background(), dsl.Command{Type: dsl.CmdExtract, Target: "Email", ExtractVar: "e"})
	if err == nil || ExtractedFromField(res) {
		t.Errorf("empty text passed as found: err=%v", err)
	}
}

// The label's own text is the field's name, so it outranked the field — and a
// label has no value, so a filled textarea verified as "".
func TestVerifyField_ValueIsReadOffTheFieldNotItsLabel(t *testing.T) {
	notes := regEl(2, "textarea", "")
	notes.LabelText = "Notes"
	notes.Value = "line one"
	notes.Placeholder = "anything"
	// As the snapshot reports a wrapping <label>: its text is its own label.
	label := regEl(1, "label", "Notes")
	label.LabelText = "Notes"
	page := &MockPage{Elements: []dom.ElementSnapshot{label, notes}}

	if _, err := runSource(t, page, "VERIFY 'Notes' field has value 'line one'\n"); err != nil {
		t.Errorf("value: %v", err)
	}
	if _, err := runSource(t, page, "VERIFY 'Notes' field has placeholder 'anything'\n"); err != nil {
		t.Errorf("placeholder: %v", err)
	}
}

func TestVerifyField_DisabledFieldStillHasAValue(t *testing.T) {
	field := regEl(1, "input", "")
	field.InputType = "text"
	field.LabelText = "Plan"
	field.Value = "Free"
	field.IsDisabled = true
	page := &MockPage{Elements: []dom.ElementSnapshot{field, regEl(2, "p", "hello")}}

	if _, err := runSource(t, page, "VERIFY 'Plan' field has value 'Free'\n"); err != nil {
		t.Error(err)
	}
}

// ── FOR EACH ─────────────────────────────────────────────────────────────────

// @var: values are substituted at parse time, so the loop was handed the list
// where it expected a variable name, found no such variable, and ran its body
// zero times without a word.
func TestForEach_CollectionDeclaredWithVar(t *testing.T) {
	res, err := runSource(t, &MockPage{}, "@var: {names} = Ada, Grace\nFOR EACH {n} IN {names}:\n    PRINT 'n={n}'\n")
	if err != nil {
		t.Fatal(err)
	}
	var printed []string
	for _, r := range res.Results {
		if r.CommandType == string(dsl.CmdPrint) {
			printed = append(printed, r.ActionValue)
		}
	}
	if strings.Join(printed, ",") != "n=Ada,n=Grace" {
		t.Errorf("printed %v", printed)
	}
}

// ── WAIT FOR ─────────────────────────────────────────────────────────────────

// One shared word was enough to keep a target "present": the scorer ranks by
// word overlap, and 'A checkbox' overlaps any sentence about checkboxes.
func TestWaitFor_GoneWhenOnlyAWordOfItRemains(t *testing.T) {
	page := &MockPage{Elements: []dom.ElementSnapshot{
		regEl(1, "p", "Elements (e.g., checkbox, input field) are changed asynchronously."),
	}}
	if _, err := runSource(t, page, "WAIT FOR 'A checkbox' to disappear\n"); err != nil {
		t.Errorf("still waiting for something that is gone: %v", err)
	}

	page.Elements = append(page.Elements, regEl(2, "div", "A checkbox"))
	if _, err := runSource(t, page, "WAIT FOR 'A checkbox' to be visible\n"); err != nil {
		t.Errorf("present: %v", err)
	}
}

// ── CHECK ────────────────────────────────────────────────────────────────────

// captionedBoxes is a list of rows like TodoMVC's: a checkbox with no name of
// its own, and beside it a <label> that is not bound to it.
func captionedBoxes() *MockPage {
	box := func(id int) dom.ElementSnapshot {
		el := regEl(id, "input", "")
		el.InputType = "checkbox"
		return el
	}
	return &MockPage{Elements: []dom.ElementSnapshot{
		box(1), regEl(2, "label", "call Ada"),
		box(3), regEl(4, "label", "call Grace"),
	}}
}

// The box is reached through its caption but cannot be found by it, so the
// check by name said it had never been ticked — and went on to try others.
// The page is asked about the control that was acted on instead.
func TestCheck_StateIsReadOffTheControlThatWasActedOn(t *testing.T) {
	page := captionedBoxes()
	// The page says the caption's own box is ticked; the snapshot, which can
	// only look boxes up by name, still shows every box clear.
	page.EvalResult = func(expr string) ([]byte, bool) {
		if strings.Contains(expr, "manulCheckable") && strings.Contains(expr, "found: true") {
			return []byte(`{"found":true,"checked":true}`), true
		}
		return nil, false
	}
	rt := New(regConfig(), page, utils.NewLoggerTo(nopWriter{}, nil))

	caption := page.Elements[3]
	if err := rt.ensureCheckboxTargetState(context.Background(), caption, "call Grace", true, nil); err != nil {
		t.Fatal(err)
	}
	for _, el := range page.Elements {
		if el.IsChecked {
			t.Errorf("element %d was ticked by a retry the step had no need of", el.ID)
		}
	}
}

// The retry's plain rankings always return five of something. With the
// checkbox hint that was the page's first five checkboxes, whatever they
// belonged to, and each of them was ticked in turn.
func TestCheck_RetryCandidatesCarryTheTarget(t *testing.T) {
	named := func(id int, label string) dom.ElementSnapshot {
		el := regEl(id, "input", "")
		el.InputType = "checkbox"
		el.LabelText = label
		return el
	}
	page := &MockPage{Elements: []dom.ElementSnapshot{
		named(1, "Newsletter"), named(2, "Terms"), named(3, "Remember me"),
	}}
	rt := New(regConfig(), page, utils.NewLoggerTo(nopWriter{}, nil))

	candidates, err := rt.collectCheckboxRetryCandidates(context.Background(), "call Grace", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range candidates {
		t.Errorf("%q would be ticked on a retry for 'call Grace'", c.Element.LabelText)
	}
}

// ── CLICK ────────────────────────────────────────────────────────────────────

// A click is dispatched at coordinates and goes to whatever is there. Under an
// open date picker that was a day of the month, and the step passed.
func TestClick_CoveredTargetIsNotClicked(t *testing.T) {
	covered := true
	page := &MockPage{Elements: []dom.ElementSnapshot{regEl(1, "button", "Submit")}}
	page.EvalResult = func(expr string) ([]byte, bool) {
		if !strings.Contains(expr, "elementFromPoint") {
			return nil, false
		}
		if covered {
			return []byte(`{"covered":true,"by":"<td.day>"}`), true
		}
		return []byte(`{"covered":false}`), true
	}

	for _, verb := range []string{"CLICK", "DOUBLE CLICK", "RIGHT CLICK"} {
		_, err := runSource(t, page, verb+" the 'Submit' button\n")
		if err == nil || !strings.Contains(err.Error(), "covered by <td.day>") {
			t.Errorf("%s: want a covered-target failure, got %v", verb, err)
		}
	}
	if len(page.Clicks) != 0 {
		t.Errorf("clicked anyway: %v", page.Clicks)
	}

	covered = false
	if _, err := runSource(t, page, "CLICK the 'Submit' button\n"); err != nil {
		t.Fatal(err)
	}
	if len(page.Clicks) != 1 {
		t.Errorf("clicks = %v, want one", page.Clicks)
	}
}

// ── MOCK ─────────────────────────────────────────────────────────────────────

// MOCK was a patch over window.fetch in the current document. It is a rule
// handed to the page, which answers at the network.
func TestMock_HandsTheRuleToThePage(t *testing.T) {
	file := filepath.Join(t.TempDir(), "users.json")
	if err := os.WriteFile(file, []byte(`{"users":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	page := &MockPage{}
	if _, err := runSource(t, page, "MOCK get \"/api/users*\" with '"+file+"'\n"); err != nil {
		t.Fatal(err)
	}
	if len(page.Mocks) != 1 {
		t.Fatalf("rules = %v", page.Mocks)
	}
	rule := page.Mocks[0]
	if rule.Method != "GET" || rule.Pattern != "/api/users*" || string(rule.Body) != `{"users":[]}` || rule.ContentType != "application/json" {
		t.Errorf("rule = %+v", rule)
	}
	for _, expr := range page.EvalCalls {
		if strings.Contains(expr, "fetch") {
			t.Errorf("still patching fetch in the page: %s", expr)
		}
	}
}

// ── NAVIGATE ─────────────────────────────────────────────────────────────────

// stalledPage never finishes loading, and remembers how long it was asked to
// wait for a response.
type stalledPage struct {
	*MockPage
	responseTimeout time.Duration
}

func (p *stalledPage) WaitForLoad(ctx context.Context) error {
	<-ctx.Done()
	return ctx.Err()
}

func (p *stalledPage) WaitForResponse(_ context.Context, _ string, timeout time.Duration) error {
	p.responseTimeout = timeout
	return nil
}

// nav_timeout was declared, documented, and read by nothing: a page with one
// resource that never arrives held NAVIGATE for as long as its server liked.
func TestNavigate_GivesUpAfterNavTimeout(t *testing.T) {
	for _, tc := range []struct {
		readyState string
		wantErr    bool
	}{
		{"loading", true},      // not a page yet
		{"interactive", false}, // parsed and usable; only a straggler is missing
	} {
		page := &stalledPage{MockPage: &MockPage{}}
		page.EvalResult = func(expr string) ([]byte, bool) {
			if expr == "document.readyState" {
				return []byte(tc.readyState), true
			}
			return nil, false
		}
		cfg := regConfig()
		cfg.NavTimeout = 50 * time.Millisecond
		rt := New(cfg, page, utils.NewLoggerTo(nopWriter{}, nil))

		done := make(chan error, 1)
		go func() {
			_, err := rt.RunCommand(context.Background(), dsl.Command{Type: dsl.CmdNavigate, URL: "https://slow.test/"})
			done <- err
		}()
		select {
		case err := <-done:
			if tc.wantErr && (err == nil || !strings.Contains(err.Error(), "navigation timeout")) {
				t.Errorf("%s: want a navigation timeout, got %v", tc.readyState, err)
			}
			if !tc.wantErr && err != nil {
				t.Errorf("%s: a parsed document is a page to carry on with, got %v", tc.readyState, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: NAVIGATE is still waiting long after nav_timeout", tc.readyState)
		}
	}
}

// The config contract gives a response nav_timeout to arrive in; the step
// timeout, a sixth of it by default, was what it actually got.
func TestWaitForResponse_IsGivenNavTimeout(t *testing.T) {
	page := &stalledPage{MockPage: &MockPage{}}
	cfg := regConfig()
	cfg.NavTimeout = 7 * time.Second
	rt := New(cfg, page, utils.NewLoggerTo(nopWriter{}, nil))

	if _, err := rt.RunCommand(context.Background(), dsl.Command{Type: dsl.CmdWaitForResponse, WaitResponseURL: "/api/cart"}); err != nil {
		t.Fatal(err)
	}
	if page.responseTimeout != 7*time.Second {
		t.Errorf("waited %s for the response, want nav_timeout", page.responseTimeout)
	}
}

// ── 0.1.5 ────────────────────────────────────────────────────────────────────

// @var: values are written into the lines at parse time, which froze them:
// `SET {count} = 5` became `SET 0 = 5`, and every later {count} was already 0.
func TestSet_ReassignsADeclaredVar(t *testing.T) {
	src := "@var: {count} = 0\n\nSET {count} = 5\nPRINT 'count={count}'\n"
	res, err := runSource(t, &MockPage{}, src)
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Results[len(res.Results)-1].ActionValue; got != "count=5" {
		t.Errorf("printed %q, want count=5", got)
	}
}

// A column of the data file overrides the @var: default of the same name.
func TestDataRow_OverridesADeclaredVar(t *testing.T) {
	src := "@data: users.csv\n@var: {email} = default@example.com\n\nPRINT 'to {email}'\n"
	hunt, err := dsl.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	rt := New(regConfig(), &MockPage{}, utils.NewLoggerTo(nopWriter{}, nil))
	res, err := rt.RunHunt(context.Background(), hunt, map[string]string{"email": "row@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Results[0].ActionValue; got != "to row@example.com" {
		t.Errorf("printed %q, want the row's value", got)
	}

	// With no such column the declared value still applies.
	rt = New(regConfig(), &MockPage{}, utils.NewLoggerTo(nopWriter{}, nil))
	res, err = rt.RunHunt(context.Background(), hunt, map[string]string{"other": "x"})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Results[0].ActionValue; got != "to default@example.com" {
		t.Errorf("printed %q, want the declared default", got)
	}
}

// A value is data. Text that arrived from the page and happens to contain a
// placeholder must not come out with another variable's value in it.
func TestInterpolate_DoesNotExpandValues(t *testing.T) {
	sv := NewScopedVariables()
	sv.Set("scraped", "see {token} and $token", LevelRow)
	sv.Set("token", "s3cret", LevelRow)
	if got := sv.Interpolate("got: {scraped}"); got != "got: see {token} and $token" {
		t.Errorf("got %q", got)
	}
	if got := sv.Interpolate("{token} ${token} $token $tokens {nope}"); got != "s3cret s3cret s3cret $tokens {nope}" {
		t.Errorf("got %q", got)
	}
}

// `is NOT present` is satisfied by the text being absent, on the first look.
// It used to poll until the timeout before passing.
func TestVerify_NegatedPassesOnTheFirstLook(t *testing.T) {
	page := &MockPage{Elements: []dom.ElementSnapshot{regEl(1, "p", "hello")}}
	if _, err := runSource(t, page, "VERIFY that 'Goodbye' is NOT present\n"); err != nil {
		t.Fatal(err)
	}
	if page.ProbeCalls != 1 {
		t.Errorf("read the page %d times, want once", page.ProbeCalls)
	}

	_, err := runSource(t, page, "VERIFY that 'hello' is NOT present\n")
	if err == nil || !strings.Contains(err.Error(), "expected NOT to be") {
		t.Errorf("present text: want a failure, got %v", err)
	}
}

// A right click opens a menu and a double click an editor. The next step has
// to see them, so neither may leave the earlier snapshot in the cache.
func TestPointerActions_InvalidateTheSnapshot(t *testing.T) {
	for _, verb := range []string{"RIGHT CLICK", "DOUBLE CLICK"} {
		page := &MockPage{Elements: []dom.ElementSnapshot{regEl(1, "button", "Row")}}
		src := verb + " the 'Row' button\nCLICK the 'Row' button\n"
		if _, err := runSource(t, page, src); err != nil {
			t.Fatalf("%s: %v", verb, err)
		}
		if page.ProbeCalls != 2 {
			t.Errorf("%s: %d snapshots for two steps, want 2", verb, page.ProbeCalls)
		}
	}
}

// Waiting is how a hunt lets the page change.
func TestWait_InvalidatesTheSnapshot(t *testing.T) {
	page := &MockPage{Elements: []dom.ElementSnapshot{regEl(1, "button", "Next")}}
	src := "IF button 'Next' exists:\n    WAIT 0\nIF button 'Next' exists:\n    PRINT 'again'\n"
	if _, err := runSource(t, page, src); err != nil {
		t.Fatal(err)
	}
	if page.ProbeCalls != 2 {
		t.Errorf("%d snapshots, want one either side of the WAIT", page.ProbeCalls)
	}
}

// The scorer always ranks something; a container that is not there must fail
// the step rather than scroll whatever came out on top.
func TestScroll_MissingContainerFails(t *testing.T) {
	page := &MockPage{Elements: []dom.ElementSnapshot{regEl(1, "div", "Results"), regEl(2, "button", "Save")}}
	if _, err := runSource(t, page, "SCROLL DOWN inside the 'Results'\n"); err != nil {
		t.Errorf("present container: %v", err)
	}
	_, err := runSource(t, page, "SCROLL DOWN inside the 'Chat history'\n")
	if err == nil || !strings.Contains(err.Error(), "scroll container not found") {
		t.Errorf("missing container: want not found, got %v", err)
	}
}

// What a variable is compared with is free text, not a keyword.
func TestCondition_ComparedValueIsNotAKeyword(t *testing.T) {
	rt := New(regConfig(), &MockPage{}, utils.NewLoggerTo(nopWriter{}, nil))
	ctx := context.Background()
	rt.vars.Set("status", "exists", LevelRow)
	rt.vars.Set("note", "is present", LevelRow)

	for cond, want := range map[string]bool{
		"{status} == 'exists'":      true,
		"{status} != 'exists'":      false,
		"{note} contains 'present'": true,
		"{status} == 'missing'":     false,
	} {
		got, err := rt.evaluateCondition(ctx, cond)
		if err != nil || got != want {
			t.Errorf("%s → %v, %v; want %v", cond, got, err, want)
		}
	}
}

// Keywords are read outside the quotes, the target from either kind of quote.
func TestCondition_LabelWordsAndDoubleQuotes(t *testing.T) {
	page := &MockPage{Elements: []dom.ElementSnapshot{regEl(1, "button", "Item exists already"), regEl(2, "p", "Gift is not present")}}
	rt := New(regConfig(), page, utils.NewLoggerTo(nopWriter{}, nil))
	ctx := context.Background()

	for cond, want := range map[string]bool{
		`button "Item exists already" exists`:       true,
		`button 'Item exists already' not exists`:   false,
		`text 'Gift is not present' is present`:     true,
		`text 'Gift is not present' is NOT present`: false,
		`button 'Nowhere' does not exist`:           true,
	} {
		got, err := rt.evaluateCondition(ctx, cond)
		if err != nil || got != want {
			t.Errorf("%s → %v, %v; want %v", cond, got, err, want)
		}
	}
}

// A count that is not a number is an error, not zero passes of a green loop.
func TestRepeatAndWait_RejectWhatIsNotANumber(t *testing.T) {
	_, err := runSource(t, &MockPage{}, "REPEAT many TIMES:\n    PRINT 'x'\n")
	if err == nil || !strings.Contains(err.Error(), "not a number of times") {
		t.Errorf("REPEAT: got %v", err)
	}
	_, err = runSource(t, &MockPage{}, "WAIT abit\n")
	if err == nil || !strings.Contains(err.Error(), "not a number of seconds") {
		t.Errorf("WAIT: got %v", err)
	}

	// A variable set while the hunt runs is a number by the time it is needed.
	res, err := runSource(t, &MockPage{}, "SET {n} = 3\nREPEAT {n} TIMES:\n    PRINT 'x'\n")
	if err != nil {
		t.Fatal(err)
	}
	printed := 0
	for _, r := range res.Results {
		if r.CommandType == string(dsl.CmdPrint) {
			printed++
		}
	}
	if printed != 3 {
		t.Errorf("looped %d times, want 3", printed)
	}
}

// A state the engine does not know is reported at once, not after 15 seconds.
func TestWaitFor_UnknownStateFailsImmediately(t *testing.T) {
	page := &MockPage{Elements: []dom.ElementSnapshot{regEl(1, "button", "Save")}}
	start := time.Now()
	_, err := runSource(t, page, "WAIT FOR 'Save' to be sparkly\n")
	if err == nil || !strings.Contains(err.Error(), "unknown state") {
		t.Fatalf("got %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("took %s to say so", time.Since(start))
	}
}

// A sort dropdown whose change handler reloads the page: SELECT waited for
// nothing, and the FILL after it typed into the document that was going away.
// It waits now until the page says another document has replaced it.
func TestSelect_WaitsForTheNavigationItStarted(t *testing.T) {
	sel := regEl(1, "select", "Name Price")
	sel.AriaLabel = "Sort By"
	page := &MockPage{Elements: []dom.ElementSnapshot{sel}}
	polls := 0
	page.EvalResult = func(expr string) ([]byte, bool) {
		if expr != pagejs.NavigationState {
			return nil, false
		}
		polls++
		if polls < 4 {
			return []byte("1"), true // still leaving
		}
		return []byte("2"), true // the new document is here
	}

	if _, err := runSource(t, page, "SELECT 'Price' from the 'Sort By' dropdown\n"); err != nil {
		t.Fatal(err)
	}
	if polls != 4 {
		t.Errorf("polled the navigation %d times, want 4: SELECT stopped waiting before the new page", polls)
	}
}

// VERIFY read the page text byte for byte, so a header that shows
// "Shopping cart (1)" on one line failed against its innerText, which breaks
// the two spans apart. Runs of whitespace, no-break spaces included, now
// compare as one space, on both sides.
func TestVerify_TextComparesAsItReads(t *testing.T) {
	page := &MockPage{Elements: []dom.ElementSnapshot{regEl(1, "a", "Shopping cart   (1)")}}

	for _, step := range []string{
		"VERIFY that 'Shopping cart (1)' is present\n",
		"VERIFY that 'shopping  cart (1)' is present\n",
		"VERIFY SOFTLY that 'Shopping cart (1)' is present\n",
	} {
		res, err := runSource(t, page, step)
		if err != nil {
			t.Errorf("%s: %v", strings.TrimSpace(step), err)
		}
		if res != nil && len(res.SoftErrors) > 0 {
			t.Errorf("%s: %v", strings.TrimSpace(step), res.SoftErrors)
		}
	}
}

// Pass 3 ranks the fields beside a caption with an empty query, and an empty
// query "matched" every label: the zip-code field lower down the same form
// beat the unlabelled quantity box under 'Qty.'.
func TestFill_FieldWithItsOwnLabelDoesNotStandInForACaption(t *testing.T) {
	header := regEl(1, "th", "Qty.")
	qty := regEl(2, "input", "")
	qty.InputType = "text"
	zip := regEl(4, "input", "")
	zip.InputType = "text"
	zip.LabelText = "Zip / postal code:"
	zip.Rect = dom.Rect{Top: 400, Left: 10, Width: 100, Height: 30, Bottom: 430, Right: 110} // the shipping estimate, further down
	page := &MockPage{Elements: []dom.ElementSnapshot{header, qty, zip}}

	// The two fields are close enough in score that pass 3 may decline to
	// choose; what it must never do is pick the zip code for its label.
	_, _ = runSource(t, page, "FILL 'Qty.' field with '2'\n")
	if _, wrong := page.Inputs[zip.XPath]; wrong {
		t.Errorf("typed into the zip-code field: %v", page.Inputs)
	}
}

// "<div><input type=checkbox> Agree to the <a>Terms & Conditions</a></div>":
// nothing labels the checkbox, and the text that names it is the div's own.
// The checkbox inside the element that carries the text is the one meant.
func TestCheck_CheckboxInsideTheTextThatNamesIt(t *testing.T) {
	newsletter := regEl(1, "input", "")
	newsletter.InputType = "checkbox"
	newsletter.LabelText = "Newsletter"
	wrapper := regEl(2, "div", "Agree to the Terms & Conditions")
	wrapper.Rect = dom.Rect{Top: 80, Left: 10, Width: 600, Height: 30, Bottom: 110, Right: 610}
	agree := regEl(3, "input", "")
	agree.InputType = "checkbox"
	agree.XPath = wrapper.XPath + "/input[1]"
	agree.Rect = dom.Rect{Top: 85, Left: 12, Width: 16, Height: 16, Bottom: 101, Right: 28}
	terms := regEl(4, "a", "Terms & Conditions")
	terms.XPath = wrapper.XPath + "/a[1]"
	page := &MockPage{Elements: []dom.ElementSnapshot{newsletter, wrapper, agree, terms}}

	if _, err := runSource(t, page, "CHECK the checkbox for 'Agree'\n"); err != nil {
		t.Fatal(err)
	}
	for _, el := range page.Elements {
		if el.IsChecked != (el.XPath == agree.XPath) {
			t.Errorf("%s checked = %v, want only the checkbox inside the Agree text", el.XPath, el.IsChecked)
		}
	}
}

// A form of fields stacked under their captions: the one under 'Name:' and the
// one under 'Country:' score alike but for proximity, which weighs too little
// to clear the score gap. Pass 3 takes the nearer one when it is clearly nearer.
func TestFill_StackedFormTakesTheFieldUnderItsCaption(t *testing.T) {
	caption := regEl(1, "label", "Name:")
	name := regEl(2, "input", "")
	name.InputType = "text"
	name.LabelText = "Total: 790" // a second label[for=name] on the page wins querySelector
	country := regEl(4, "input", "")
	country.InputType = "text"
	country.LabelText = "Country:"
	page := &MockPage{Elements: []dom.ElementSnapshot{caption, name, country}}

	if _, err := runSource(t, page, "FILL 'Name:' field with 'Test User'\n"); err != nil {
		t.Fatal(err)
	}
	if got := page.Inputs[name.XPath]; got != "Test User" {
		t.Errorf("name field = %q; inputs: %v", got, page.Inputs)
	}
}

// A line no verb matches fails as what it is, with its number.
func TestUnknownLineNamesItself(t *testing.T) {
	_, err := runSource(t, &MockPage{}, "PRINT 'ok'\n(1)' is a stray fragment\n")
	if err == nil || !strings.Contains(err.Error(), "line 2 is not a command") {
		t.Fatalf("got %v", err)
	}
}

// A cart row's 'Remove' checkbox is an <input>, and the cell around it was the
// only thing with exactly one "field" inside — so FILL 'Qty.' chose it.
func TestFill_CheckboxIsNotAFieldInsideACell(t *testing.T) {
	cell := regEl(1, "td", "")
	cell.LabelText = "Qty."
	remove := regEl(2, "input", "")
	remove.InputType = "checkbox"
	remove.XPath = cell.XPath + "/input[1]"
	page := &MockPage{Elements: []dom.ElementSnapshot{cell, remove}}

	_, _ = runSource(t, page, "FILL 'Qty.' field with '2'\n")
	if _, wrong := page.Inputs[remove.XPath]; wrong {
		t.Errorf("typed into the Remove checkbox: %v", page.Inputs)
	}
}

// The one checkbox of its kind that carries the target, if only in its class,
// is the answer — a low score with nothing competing is not ambiguity.
func TestCheck_ClassNamedCheckboxIsNotRefusedForItsScore(t *testing.T) {
	agree := regEl(1, "input", "")
	agree.InputType = "checkbox"
	agree.ClassName = "chkAgree"
	page := &MockPage{Elements: []dom.ElementSnapshot{agree, regEl(2, "a", "Terms & Conditions")}}

	if _, err := runSource(t, page, "CHECK the checkbox for 'Agree'\n"); err != nil {
		t.Fatal(err)
	}
	if !page.Elements[0].IsChecked {
		t.Error("the chkAgree checkbox was not checked")
	}
}

// Enter in a search box submits its form; the steps after it ran on a results
// page that was still arriving.
func TestPress_WaitsForTheNavigationItStarted(t *testing.T) {
	page := &MockPage{}
	polls := 0
	page.EvalResult = func(expr string) ([]byte, bool) {
		if expr != pagejs.NavigationState {
			return nil, false
		}
		polls++
		if polls < 3 {
			return []byte("1"), true
		}
		return []byte("2"), true
	}

	if _, err := runSource(t, page, "PRESS Enter\n"); err != nil {
		t.Fatal(err)
	}
	if polls != 3 {
		t.Errorf("polled the navigation %d times, want 3", polls)
	}
}

// ── Found by live runs on public trap sites ──────────────────────────────────

// A field whose middle is under another element was "filled": the value was
// set through JS, the step passed, and the page — which clears a field typed
// into while covered — left it empty.
func TestFill_CoveredFieldIsNotTypedInto(t *testing.T) {
	name := regEl(1, "input", "")
	name.InputType = "text"
	name.Placeholder = "Name"
	page := &MockPage{Elements: []dom.ElementSnapshot{name}}
	page.EvalResult = func(expr string) ([]byte, bool) {
		if strings.Contains(expr, "elementFromPoint") {
			return []byte(`{"covered":true,"by":"<div.overlay>"}`), true
		}
		return nil, false
	}

	_, err := runSource(t, page, "FILL 'Name' field with 'Manul'\n")
	if err == nil || !strings.Contains(err.Error(), "covered by <div.overlay>") {
		t.Fatalf("want a covered-field failure, got %v", err)
	}
	if len(page.Inputs) != 0 {
		t.Errorf("typed anyway: %v", page.Inputs)
	}
}

// A field waiting to be enabled scores nothing, so FILL resolved a sentence
// that mentions it and said the field was a <li>.
func TestFill_DisabledFieldSaysSo(t *testing.T) {
	field := regEl(1, "input", "")
	field.InputType = "text"
	field.Title = "Edit Field"
	field.IsDisabled = true
	page := &MockPage{Elements: []dom.ElementSnapshot{
		regEl(2, "li", "Also record text input into an edit field."), field,
	}}

	_, err := runSource(t, page, "FILL 'Edit Field' field with 'hello'\n")
	if err == nil || !strings.Contains(err.Error(), "is disabled") {
		t.Fatalf("want a disabled-field failure, got %v", err)
	}
	if len(page.Inputs) != 0 {
		t.Errorf("typed anyway: %v", page.Inputs)
	}
}

// VERIFY … has value resolved the caption (<p>Number</p><input>, an <h3>
// over a <select>), which has no value, while FILL had found the field.
func TestVerifyField_CaptionNamesTheFieldBesideIt(t *testing.T) {
	caption := regEl(1, "p", "Number")
	field := regEl(2, "input", "")
	field.InputType = "number"
	field.Value = "42"
	page := &MockPage{Elements: []dom.ElementSnapshot{caption, field}}

	if _, err := runSource(t, page, "VERIFY 'Number' field has value '42'\n"); err != nil {
		t.Error(err)
	}
}

// <input type=checkbox> checkbox 1<br><input type=checkbox> checkbox 2: no
// element holds a caption alone, the step resolved the form, and the first
// box in it was the one acted on — UNCHECK 'checkbox 2' unchecked box 1.
func TestCheck_BoxIsPickedByItsCaptionInsideAForm(t *testing.T) {
	form := regEl(1, "form", "checkbox 1 checkbox 2")
	box1 := regEl(2, "input", "")
	box1.InputType = "checkbox"
	box1.XPath = "/html/body/form[1]/input[1]"
	box2 := regEl(3, "input", "")
	box2.InputType = "checkbox"
	box2.XPath = "/html/body/form[1]/input[2]"
	box2.IsChecked = true
	page := &MockPage{Elements: []dom.ElementSnapshot{form, box1, box2}}
	page.EvalResult = func(expr string) ([]byte, bool) {
		if strings.Contains(expr, "captionOf") {
			if strings.Contains(expr, `"checkbox 2"`) {
				return []byte(`{"count":2,"xpath":"/html/body/form[1]/input[2]"}`), true
			}
			if strings.Contains(expr, `"checkbox 9"`) {
				return []byte(`{"count":2,"xpath":""}`), true
			}
			return []byte(`{"count":2,"xpath":"/html/body/form[1]/input[1]"}`), true
		}
		return nil, false
	}
	rt := New(regConfig(), page, utils.NewLoggerTo(nopWriter{}, nil))

	box, err := rt.captionedBox(context.Background(), form, "checkbox 2", page.Elements)
	if err != nil || box.XPath != box2.XPath {
		t.Fatalf("captionedBox = %q, %v; want %q", box.XPath, err, box2.XPath)
	}
	// A box that ranked first is weighed against its siblings.
	if box, _ = rt.captionedBox(context.Background(), box1, "checkbox 2", page.Elements); box.XPath != box2.XPath {
		t.Errorf("from the first box: %q, want %q", box.XPath, box2.XPath)
	}
	if _, err = rt.captionedBox(context.Background(), form, "checkbox 9", page.Elements); err == nil || !strings.Contains(err.Error(), "none of them") {
		t.Errorf("no box captioned so: want a failure, got %v", err)
	}
}

// ── IFRAMES ──────────────────────────────────────────────────────────────────

// framedPage returns a page whose form lives in an iframe that sits at
// (100, 200) on the page, and one cross-origin iframe.
func framedFormPage() *MockPage {
	email := regEl(1000001, "input", "")
	email.InputType = "text"
	email.LabelText = "Email"
	email.XPath = "/html[1]/body[1]/input[1]"
	email.Rect = dom.Rect{Top: 10, Left: 20, Width: 100, Height: 20, Bottom: 30, Right: 120}
	save := regEl(1000002, "button", "Save form")
	save.XPath = "/html[1]/body[1]/button[1]"
	save.Rect = dom.Rect{Top: 40, Left: 20, Width: 80, Height: 20, Bottom: 60, Right: 100}
	ad := regEl(2000001, "button", "Buy now")
	return &MockPage{
		Elements:     []dom.ElementSnapshot{regEl(1, "h1", "Host page")},
		FrameOffsets: map[int][2]float64{1: {100, 200}},
		FrameDocs: map[int]MockFrame{
			1: {Elements: []dom.ElementSnapshot{email, save}, Text: "Framed form Saved!"},
			2: {Elements: []dom.ElementSnapshot{ad}, Text: "Buy now", CrossOrigin: true},
		},
	}
}

// The snapshot read the main document only, so nothing inside an <iframe>
// could be found, and a text VERIFY never saw a frame's text.
func TestSnapshot_IncludesSameOriginFramesOnThePagesViewport(t *testing.T) {
	page := framedFormPage()
	rt := New(regConfig(), page, utils.NewLoggerTo(nopWriter{}, nil))
	els, err := rt.loadSnapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var save *dom.ElementSnapshot
	for i := range els {
		if els[i].VisibleText == "Buy now" {
			t.Errorf("a cross-origin frame's element is in the snapshot")
		}
		if els[i].VisibleText == "Save form" {
			save = &els[i]
		}
	}
	if save == nil {
		t.Fatalf("the framed button is not in the snapshot: %+v", els)
	}
	if save.FrameIndex != 1 || save.Rect.Top != 240 || save.Rect.Left != 120 {
		t.Errorf("framed button: frame %d at (%v,%v), want frame 1 at (120,240)", save.FrameIndex, save.Rect.Left, save.Rect.Top)
	}
}

// An element in a frame is acted on in that frame — its value set by the
// frame's own JS — and clicked on the page's viewport, frame offset added.
func TestActions_InsideAFrameAreRoutedToIt(t *testing.T) {
	page := framedFormPage()
	if _, err := runSource(t, page, "FILL 'Email' field with 'ada@example.com'\nCLICK the 'Save form' button\nVERIFY that 'Saved!' is present\n"); err != nil {
		t.Fatal(err)
	}
	if len(page.Inputs) != 0 {
		t.Errorf("the value was set through the main document: %v", page.Inputs)
	}
	typed := false
	for _, e := range page.EvalCalls {
		if strings.Contains(e, "nativeSetter") && strings.Contains(e, "ada@example.com") && strings.Contains(e, "__manulReg[1000001]") {
			typed = true
		}
	}
	if !typed {
		t.Error("FILL never set the framed field's value")
	}
	if len(page.Clicks) != 1 || page.Clicks[0] != (Point{160, 250}) {
		t.Errorf("clicks = %v, want the framed button's centre on the page, (160,250)", page.Clicks)
	}
}

// A cross-origin frame that is not displayed — the ad in framedFormPage has
// no size — is not entered: there is nothing in it to act on.
func TestActions_UndisplayedCrossOriginFrameIsNotEntered(t *testing.T) {
	page := framedFormPage()
	_, err := runSource(t, page, "CLICK the 'Buy now' button\n")
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("want not found, got %v", err)
	}
	if len(page.Clicks) != 0 {
		t.Errorf("clicked %v", page.Clicks)
	}
}

// A cross-origin frame cannot say where it is (frameElement is null there),
// so it used to be left out: a payment form in one could not be filled. It
// is measured from outside, and its elements land on the page's viewport.
func TestActions_CrossOriginFrameIsEnteredWhereItIsMeasured(t *testing.T) {
	page := framedFormPage()
	doc := page.FrameDocs[2]
	doc.Size = [2]float64{300, 150}
	page.FrameDocs[2] = doc
	page.FrameOffsets[2] = [2]float64{400, 500}
	if _, err := runSource(t, page, "CLICK the 'Buy now' button\n"); err != nil {
		t.Fatal(err)
	}
	ad := doc.Elements[0].Rect
	want := Point{400 + ad.Left + ad.Width/2, 500 + ad.Top + ad.Height/2}
	if len(page.Clicks) != 1 || page.Clicks[0] != want {
		t.Errorf("clicks = %v, want %v", page.Clicks, want)
	}
}

// ── A caption's text ─────────────────────────────────────────────────────────

// books.toscrape lists a product as rows of <th>Price (incl. tax)</th>
// <td>£45.17</td>. VERIFY 'Price (incl. tax)' field has text '£45.17'
// resolved the header, read its own text and failed with "has text
// "Price (incl. tax)"", while EXTRACT of the same caption read £45.17.
func TestVerifyHasText_ACaptionIsReadAsTheValueBesideIt(t *testing.T) {
	th, td := regEl(1, "th", "Price (incl. tax)"), regEl(2, "td", "£45.17")
	header := regEl(3, "th", "Name") // a column's header: nothing beside it
	page := &MockPage{Elements: []dom.ElementSnapshot{th, td, header}}
	for i := range page.Elements {
		page.Elements[i].Normalize()
	}
	page.EvalResult = func(expr string) ([]byte, bool) {
		switch expr {
		case pagejs.ValueBesideCaption(th.ID, th.XPath):
			return []byte(`{"found":true,"text":"£45.17"}`), true
		case pagejs.ValueBesideCaption(header.ID, header.XPath):
			return []byte(`{"found":false}`), true
		}
		return nil, false
	}
	rt := New(regConfig(), page, utils.NewLoggerTo(nopWriter{}, nil))
	for _, tc := range []struct{ target, want string }{
		{"Price (incl. tax)", "£45.17"},
		{"Name", "Name"},
	} {
		res, err := rt.RunCommand(context.Background(), dsl.Command{
			Type: dsl.CmdVerifyField, Target: tc.target, TypeHint: "field", VerifyFieldKind: "text", Value: tc.want,
		})
		if err != nil {
			t.Errorf("VERIFY '%s' has text '%s': %v", tc.target, tc.want, err)
		} else if res.ActionValue != tc.want {
			t.Errorf("VERIFY '%s': read %q, want %q", tc.target, res.ActionValue, tc.want)
		}
	}
}

// A step in a block is counted once. The block's result came after its body's
// and was counted as a step too, so a step that failed in a REPEAT was two
// failures and a hunt of three steps reported four.
func TestRunHunt_AStepInABlockIsCountedOnce(t *testing.T) {
	res, err := runSource(t, &MockPage{}, "PRINT 'a'\nREPEAT 1 TIMES:\n    PRINT 'b'\n    CLICK the 'Zzyzx' button\n")
	if err == nil {
		t.Fatal("the click on a missing button passed")
	}
	if res.TotalSteps != 3 || res.Passed != 2 || res.Failed != 1 {
		t.Errorf("total %d, passed %d, failed %d; want 3, 2, 1", res.TotalSteps, res.Passed, res.Failed)
	}

	// A block that fails for a reason of its own, before its body runs, is
	// the step that failed.
	res, _ = runSource(t, &MockPage{}, "REPEAT many TIMES:\n    PRINT 'x'\n")
	if res.TotalSteps != 1 || res.Failed != 1 {
		t.Errorf("a REPEAT that could not start: total %d, failed %d; want 1, 1", res.TotalSteps, res.Failed)
	}
}

// unsettledPage cannot take a snapshot the first few times it is asked, as a
// page between two documents cannot.
type unsettledPage struct {
	*MockPage
	fails int
}

func (p *unsettledPage) CallProbe(ctx context.Context, fn string, arg any) ([]byte, error) {
	if fn == heuristics.BuildSnapshotProbe() && p.fails > 0 {
		p.fails--
		return nil, errors.New("Execution context was destroyed")
	}
	return p.MockPage.CallProbe(ctx, fn, arg)
}

// VERIFY on a field waits out a page it cannot read yet, as VERIFY on text
// does. Its loop stopped at the first snapshot that failed, so a check made
// while the page was changing documents failed at once.
func TestVerifyField_WaitsForAPageItCannotReadYet(t *testing.T) {
	notes := regEl(1, "textarea", "")
	notes.LabelText = "Notes"
	notes.Value = "line one"
	box := regEl(2, "input", "")
	box.InputType = "checkbox"
	box.LabelText = "Terms"
	box.IsChecked = true
	for _, step := range []string{"VERIFY 'Notes' field has value 'line one'", "VERIFY that 'Terms' is checked"} {
		page := &unsettledPage{MockPage: &MockPage{Elements: []dom.ElementSnapshot{notes, box}}, fails: 1}
		hunt, err := dsl.Parse(strings.NewReader(step + "\n"))
		if err != nil {
			t.Fatal(err)
		}
		rt := New(regConfig(), page, utils.NewLoggerTo(nopWriter{}, nil))
		if _, err := rt.RunHunt(context.Background(), hunt); err != nil {
			t.Errorf("%s: %v", step, err)
		}
	}
}

// A run that was cancelled did not pass. The summary counts the steps that
// were recorded, and the one the cancellation stopped never was: one step of
// two run, an error returned, and Success true.
func TestRunHunt_ACancelledRunIsNotAPass(t *testing.T) {
	hunt, err := dsl.Parse(strings.NewReader("PRINT 'one'\nPRINT 'two'\n"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt := New(regConfig(), &MockPage{}, utils.NewLoggerTo(nopWriter{}, nil))
	rt.SetOnStep(func(explain.ExecutionResult) { cancel() })
	res, err := rt.RunHunt(ctx, hunt)
	if err == nil {
		t.Fatal("the cancelled run returned no error")
	}
	if res.Success {
		t.Errorf("a run cancelled after %d of 2 steps is a pass", res.TotalSteps)
	}
}

// RunStep runs USE <page>.<block>, as a session's Step does. Its own parse
// left the block unexpanded, so manul run-step --json failed with 'command
// "USE" not yet implemented' on the step the compact output passed.
func TestRunStep_UsesAPageBlock(t *testing.T) {
	pages := filepath.Join(t.TempDir(), "pages")
	if err := os.MkdirAll(pages, 0o755); err != nil {
		t.Fatal(err)
	}
	page := "@page: Alpha\n@var: {where} = alpha\n\nSTEP Visit:\n    PRINT 'visited {where}'\n"
	if err := os.WriteFile(filepath.Join(pages, "alpha.hunt"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	old := dsl.PagesDir
	dsl.PagesDir = pages
	t.Cleanup(func() { dsl.PagesDir = old })

	rt := New(regConfig(), &MockPage{}, utils.NewLoggerTo(nopWriter{}, nil))
	res, err := rt.RunStep(context.Background(), "USE Alpha.Visit")
	if err != nil || !res.Success {
		t.Fatalf("USE Alpha.Visit: %v (%+v)", err, res)
	}
	if res, err := rt.RunStep(context.Background(), "USE Alpha.Missing"); err == nil || res.Success {
		t.Errorf("a block the page does not have passed: %+v", res)
	}
}
