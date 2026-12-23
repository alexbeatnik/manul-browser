package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/alexbeatnik/manul-browser/core/pkg/browser"
	"github.com/alexbeatnik/manul-browser/core/pkg/dom"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/heuristics"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

// wherePage answers the scoped text probe, and keeps what it was asked.
type wherePage struct {
	*MockPage
	answer func(scope textScope) string
	asked  []textScope
}

func (p *wherePage) CallProbe(ctx context.Context, fn string, arg any) ([]byte, error) {
	if fn != heuristics.BuildScopedTextProbe() {
		return p.MockPage.CallProbe(ctx, fn, arg)
	}
	raw, _ := json.Marshal(arg)
	var scope textScope
	if err := json.Unmarshal(raw, &scope); err != nil {
		return nil, err
	}
	p.asked = append(p.asked, scope)
	return []byte(p.answer(scope)), nil
}

// ordersPage is a table of two rows in a section, as the snapshot gives it.
func ordersPage(answer func(textScope) string) *wherePage {
	at := func(id int, tag, text, xpath string) dom.ElementSnapshot {
		el := regEl(id, tag, text)
		el.XPath = xpath
		return el
	}
	orders := at(1, "section", "Orders Alice Paid Bob Due", "/html/body/section[1]")
	orders.AriaLabel = "Orders"
	row := "/html/body/section[1]/table[1]/tbody[1]/tr[%d]/td[%d]"
	return &wherePage{answer: answer, MockPage: &MockPage{Elements: []dom.ElementSnapshot{
		orders,
		at(2, "td", "Alice", fmt.Sprintf(row, 1, 1)), at(3, "td", "Paid", fmt.Sprintf(row, 1, 2)),
		at(4, "td", "Bob", fmt.Sprintf(row, 2, 1)), at(5, "td", "Due", fmt.Sprintf(row, 2, 2)),
	}}}
}

// runWhere runs one step on the page and gives its error, or what VERIFY
// SOFTLY recorded.
func runWhere(t *testing.T, page *wherePage, step string) string {
	t.Helper()
	res, err := runSourceOn(t, page, step+"\n")
	if err != nil {
		return err.Error()
	}
	return strings.Join(res.SoftErrors, "; ")
}

// VERIFY that a text is present took NEAR, ON and INSIDE and looked for it on
// the whole page.
func TestVerifyPresent_LooksWhereItsQualifiersPoint(t *testing.T) {
	bob := func(textScope) string { return `{"text": " bob due "}` }
	for _, c := range []struct {
		step, fails string
		asked       textScope
	}{
		{"VERIFY that 'Due' is present INSIDE 'Orders' row with 'Bob'", "", textScope{Inside: 1, Row: 4, RowText: "Bob"}},
		{"VERIFY that 'Paid' is present INSIDE 'Orders' row with 'Bob'",
			`'Paid' is not present INSIDE "Orders" in the row with "Bob"; the text there: "bob due"`, textScope{Inside: 1, Row: 4, RowText: "Bob"}},
		{"VERIFY that 'Paid' is NOT present NEAR 'Bob'", "", textScope{Near: 4, NearText: "Bob"}},
		{"VERIFY that 'Due' is NOT present NEAR 'Bob'", `'Due' is present NEAR "Bob", but expected NOT to be`, textScope{Near: 4, NearText: "Bob"}},
		{"VERIFY that 'Due' is present INSIDE 'Orders' ON HEADER", "", textScope{Inside: 1, Region: "header"}},
		{"VERIFY that 'Due' ON FOOTER is present", "", textScope{Region: "footer"}},
		{"VERIFY SOFTLY that 'Due' is present NEAR 'Bob'", "", textScope{Near: 4, NearText: "Bob"}},
		{"VERIFY SOFTLY that 'Paid' is present NEAR 'Bob'", `'Paid' expected present NEAR "Bob"`, textScope{Near: 4, NearText: "Bob"}},
		{"SET {who} = Bob\nVERIFY that 'Paid' is NOT present NEAR '{who}'", "", textScope{Near: 4, NearText: "Bob"}},
	} {
		page := ordersPage(bob)
		got := runWhere(t, page, c.step)
		if (got == "") != (c.fails == "") || !strings.Contains(got, c.fails) {
			t.Errorf("%s: %q, want %q", c.step, got, c.fails)
		}
		if len(page.asked) == 0 || page.asked[0] != c.asked {
			t.Errorf("%s asked for %+v, want %+v", c.step, page.asked, c.asked)
		}
	}
}

// What the qualifiers point to has to be on the page for a text to be there,
// and for it not to be there. A label is taken whole: Bob is not who
// NEAR 'Bob Marley' asks for.
func TestVerifyPresent_WhereToLookHasToBeThere(t *testing.T) {
	for step, want := range map[string]string{
		"NEAR 'Nobody'":                    `near anchor not found: "Nobody"`,
		"NEAR 'Bob Marley'":                `near anchor not found: "Bob Marley"`,
		"NEAR '{who}'":                     `near anchor not found: "{who}"`,
		"INSIDE 'Invoices'":                `inside container not found: "Invoices"`,
		"INSIDE 'Orders' row with 'Carol'": `inside row anchor not found: "Carol"`,
		"INSIDE 'Orders' NEAR 'Nobody'":    `near anchor not found: "Nobody"`,
	} {
		for _, verify := range []string{"VERIFY that 'Paid' is present ", "VERIFY that 'Paid' is NOT present ", "VERIFY SOFTLY that 'Paid' is NOT present "} {
			page := ordersPage(func(textScope) string { return `{"text": " paid "}` })
			if got := runWhere(t, page, "SET {who} = ''\n"+verify+step); !strings.Contains(got, want) {
				t.Errorf("%s%s: %q, want %q", verify, step, got, want)
			}
		}
	}
	// What the page itself says is missing.
	for missing, want := range map[string]string{
		"region": "no footer found", "tr": `no table row holds "Bob"`, "row": "inside row anchor not found", "inside": "inside container not found",
	} {
		page := ordersPage(func(textScope) string { return `{"missing": "` + missing + `"}` })
		if got := runWhere(t, page, "VERIFY that 'Paid' is NOT present INSIDE 'Orders' row with 'Bob' ON FOOTER"); !strings.Contains(got, want) {
			t.Errorf("missing %s: %q, want %q", missing, got, want)
		}
	}
}

// The place is looked for again on each look, as the text is.
func TestVerifyPresent_WaitsForThePlace(t *testing.T) {
	looks := 0
	page := ordersPage(func(textScope) string {
		if looks++; looks < 2 {
			return `{"missing": "row"}`
		}
		return `{"text": " bob due "}`
	})
	if got := runWhere(t, page, "VERIFY that 'Paid' is NOT present INSIDE 'Orders' row with 'Bob'"); got != "" || looks != 2 {
		t.Errorf("%q after %d looks, want it to pass on the second", got, looks)
	}
}

// An iframe standing in the place is part of it, and no other iframe is.
func TestVerifyPresent_ReadsTheFramesInThePlace(t *testing.T) {
	page := ordersPage(func(scope textScope) string {
		return `{"text": " orders ", "frames": [{"x": 40, "y": 300}]}`
	})
	page.FrameDocs = map[int]MockFrame{1: {Size: [2]float64{200, 100}, CrossOrigin: true}, 2: {Size: [2]float64{200, 100}, CrossOrigin: true}}
	page.FrameOffsets = map[int][2]float64{1: {40, 300}, 2: {40, 700}}
	inFrames := &framesWherePage{wherePage: page, texts: map[int]string{1: "card accepted", 2: "advertisement"}}
	for step, pass := range map[string]bool{
		"VERIFY that 'Card accepted' is present INSIDE 'Orders'": true,
		"VERIFY that 'Advertisement' is present INSIDE 'Orders'": false,
	} {
		if _, err := runSourceOn(t, inFrames, step+"\n"); (err == nil) != pass {
			t.Errorf("%s: %v, want pass=%v", step, err, pass)
		}
	}
}

// framesWherePage answers the scoped text probe in its iframes.
type framesWherePage struct {
	*wherePage
	texts map[int]string
	held  map[int]string
}

func (p *framesWherePage) CallProbeInFrame(ctx context.Context, frame int, fn string, arg any) ([]byte, error) {
	if text, ok := p.texts[frame]; ok && fn == heuristics.BuildScopedTextProbe() {
		return []byte(`{"text": " ` + text + ` ", "held": [` + p.held[frame] + `]}`), nil
	}
	return p.wherePage.CallProbeInFrame(ctx, frame, fn, arg)
}

// A condition that says where to look was asked of the whole page: IF 'Late'
// is present NEAR 'Nobody' ran its body wherever the page said Late.
func TestCondition_LooksWhereItsQualifiersPoint(t *testing.T) {
	bob := func(scope textScope) string {
		if scope.Inside == 1 && scope.Row == 0 {
			return `{"text": " orders alice paid bob due ", "held": [2, 3, 4, 5]}`
		}
		return `{"text": " bob due ", "held": [4, 5]}`
	}
	for cond, want := range map[string]bool{
		"'Due' is present INSIDE 'Orders' row with 'Bob'":      true,
		"'Paid' is present INSIDE 'Orders' row with 'Bob'":     false,
		"'Paid' is NOT present INSIDE 'Orders' row with 'Bob'": true,
		"'Paid' is present INSIDE 'Orders'":                    true,
		"'Paid' NEAR 'Bob' is present":                         false,
		"'Paid' is present NEAR '{who}'":                       false,
		"'Due' is present ON HEADER":                           true,
		"element 'Due' exists NEAR 'Bob'":                      true,
		"element 'Paid' exists NEAR 'Bob'":                     false,
		"element 'Paid' does not exist NEAR 'Bob'":             true,
		"element 'Paid' exists ON FOOTER":                      false,
		"element 'Paid' exists INSIDE 'Orders'":                true,
		// The whole page, as before.
		"'Paid' is present":             true,
		"element 'Paid' exists":         true,
		"'Paid' is present on the page": true,
	} {
		if got, err := askWhere(ordersPage(bob), cond, nil); err != nil || got != want {
			t.Errorf("%s: %v, %v; want %v", cond, got, err, want)
		}
	}
}

// Of a place that is not on the page a condition knows nothing: it is false
// whichever way it asks, and the log says why.
func TestCondition_IsFalseWhereThereIsNoPlace(t *testing.T) {
	for where, why := range map[string]string{
		"NEAR 'Nobody'":                    `near anchor not found: "Nobody"`,
		"INSIDE 'Invoices'":                `inside container not found: "Invoices"`,
		"INSIDE 'Orders' row with 'Carol'": `inside row anchor not found: "Carol"`,
		"ON FOOTER":                        "no footer found",
		"NEAR '{nobody}'":                  `near anchor not found: "{nobody}"`,
	} {
		for _, asks := range []string{"'Paid' is present ", "'Paid' is NOT present ", "element 'Paid' exists ", "element 'Paid' not exists "} {
			page := ordersPage(func(scope textScope) string {
				if scope.Region != "" {
					return `{"missing": "region"}`
				}
				return `{"text": " paid ", "held": [3]}`
			})
			var log strings.Builder
			got, err := askWhere(page, asks+where, &log)
			if err != nil || got || !strings.Contains(log.String(), why) {
				t.Errorf("%s%s: %v, %v; want false, and the log to say %s:\n%s", asks, where, got, err, why, log.String())
			}
		}
	}
}

// An element in an iframe standing in the place is in the place, and one with
// the same registry id in another iframe is not.
func TestCondition_ExistsInTheFramesInThePlace(t *testing.T) {
	page := ordersPage(func(textScope) string {
		return `{"text": " orders ", "held": [], "frames": [{"x": 40, "y": 300}]}`
	})
	framed := func(text string, frame int) dom.ElementSnapshot {
		el := regEl(9, "button", text)
		el.FrameIndex = frame
		return el
	}
	page.FrameDocs = map[int]MockFrame{
		1: {Size: [2]float64{200, 100}, CrossOrigin: true, Elements: []dom.ElementSnapshot{framed("Pay", 1)}},
		2: {Size: [2]float64{200, 100}, CrossOrigin: true, Elements: []dom.ElementSnapshot{framed("Skip ad", 2)}},
	}
	page.FrameOffsets = map[int][2]float64{1: {40, 300}, 2: {40, 700}}
	inFrames := &framesWherePage{wherePage: page, texts: map[int]string{1: "pay", 2: "skip ad"}, held: map[int]string{1: "9", 2: "9"}}
	for cond, want := range map[string]bool{
		"button 'Pay' exists INSIDE 'Orders'":     true,
		"button 'Skip ad' exists INSIDE 'Orders'": false,
		"button 'Skip ad' exists":                 true,
	} {
		if got, err := askWhere(inFrames, cond, nil); err != nil || got != want {
			t.Errorf("%s: %v, %v; want %v", cond, got, err, want)
		}
	}
}

// WAIT FOR 'Paid' NEAR 'Bob' was over at once: Alice has paid. An element that
// is in no place has not disappeared from it either.
func TestWaitFor_LooksWhereItsQualifiersPoint(t *testing.T) {
	for _, c := range []struct {
		step string
		want bool
		err  string
	}{
		{"WAIT FOR 'Paid' to be visible NEAR 'Bob'", false, ""},
		{"WAIT FOR 'Paid' NEAR '{who}'", false, ""},
		{"WAIT FOR 'Due' INSIDE 'Orders' row with 'Bob'", true, ""},
		{"WAIT FOR 'Paid' to disappear INSIDE 'Orders' row with 'Bob'", true, ""},
		{"WAIT FOR 'Due' to disappear NEAR 'Bob'", false, ""},
		{"WAIT FOR 'Due' to be enabled ON HEADER", true, ""},
		{"WAIT FOR 'Refunded' to disappear NEAR 'Nobody'", false, `near anchor not found: "Nobody"`},
		{"WAIT FOR 'Paid' to be hidden INSIDE 'Invoices'", false, `inside container not found: "Invoices"`},
		{"WAIT FOR 'Paid'", true, ""},
	} {
		hunt, err := dsl.Parse(strings.NewReader(c.step + "\n"))
		if err != nil {
			t.Fatal(err)
		}
		rt := New(regConfig(), ordersPage(func(textScope) string { return `{"text": " bob due ", "held": [4, 5]}` }), utils.NewLoggerTo(nopWriter{}, nil))
		rt.vars.Set("who", "Bob", LevelRow)
		cmd := rt.resolveQualifiers(hunt.Commands[0])
		state := cmd.WaitForState
		if state == "" {
			state = "visible"
		}
		got, err := rt.elementStateSatisfied(context.Background(), cmd, cmd.Target, state)
		if got != c.want || (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %v, %v; want %v, %q", c.step, got, err, c.want, c.err)
		}
	}
}

// touchedPage keeps which elements were focused and outlined.
type touchedPage struct {
	*wherePage
	touched []int
}

func (p *touchedPage) Focus(_ context.Context, id int, _ string) error {
	p.touched = append(p.touched, id)
	return nil
}

func (p *touchedPage) HighlightElement(_ context.Context, id int, _ string, _ int) error {
	p.touched = append(p.touched, id)
	return nil
}

// PRESS … ON, HIGHLIGHT and VERIFY VISUAL took the first element with the
// label, whatever their qualifiers said.
func TestTarget_IsTheOneItsQualifiersPointTo(t *testing.T) {
	page := func() *touchedPage {
		orders := ordersPage(nil)
		for i, row := range []int{1, 2} {
			amount := regEl(6+i, "input", "")
			amount.AriaLabel, amount.IsEditable = "Amount", true
			amount.XPath = fmt.Sprintf("/html/body/section[1]/table[1]/tbody[1]/tr[%d]/td[3]/input[1]", row)
			amount.Rect = orders.Elements[2*row].Rect
			orders.Elements = append(orders.Elements, amount)
		}
		return &touchedPage{wherePage: orders}
	}
	for _, step := range []string{"PRESS a ON 'Amount'", "HIGHLIGHT the 'Amount' field", "VERIFY VISUAL 'Amount'"} {
		for where, want := range map[string]int{
			"": 6, " INSIDE 'Orders' row with 'Bob'": 7, " NEAR 'Bob'": 7, " NEAR '{who}'": 7,
		} {
			p := page()
			res, err := runSourceOn(t, p, "SET {who} = Bob\n"+step+where+"\n")
			if strings.HasPrefix(step, "VERIFY VISUAL") {
				// The page takes no picture, but the element is chosen by then.
				if got := res.Results[1].WinnerXPath; got != p.Elements[want-1].XPath {
					t.Errorf("%s%s looked at %s, want element %d", step, where, got, want)
				}
			} else if err != nil || len(p.touched) != 1 || p.touched[0] != want {
				t.Errorf("%s%s took %v, %v; want element %d", step, where, p.touched, err, want)
			}
		}
		for where, want := range map[string]string{
			" NEAR 'Nobody'":                   `near anchor not found: "Nobody"`,
			" INSIDE 'Invoices'":               `inside container not found: "Invoices"`,
			" INSIDE 'Orders' row with 'Zoya'": `inside row anchor not found: "Zoya"`,
		} {
			p := page()
			if _, err := runSourceOn(t, p, step+where+"\n"); err == nil || !strings.Contains(err.Error(), want) || len(p.touched) > 0 {
				t.Errorf("%s%s: %v with %v touched, want %s and nothing", step, where, err, p.touched, want)
			}
		}
	}
}

// askWhere asks a condition of the page, with {who} set to Bob.
func askWhere(page browser.Page, cond string, log *strings.Builder) (bool, error) {
	if log == nil {
		log = &strings.Builder{}
	}
	rt := New(regConfig(), page, utils.NewLoggerTo(log, nil))
	rt.vars.Set("who", "Bob", LevelRow)
	return rt.evaluateCondition(context.Background(), cond)
}
