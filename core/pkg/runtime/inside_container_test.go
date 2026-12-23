package runtime

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/alexbeatnik/manul-browser/core/pkg/dom"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

// insideEl is an element of the snapshot at xpath.
func insideEl(id int, tag, text, xpath string) dom.ElementSnapshot {
	el := regEl(id, tag, text)
	el.XPath = xpath
	return el
}

// insideBox is a <nav>, <form> or the like as the snapshot gives it.
func insideBox(id int, tag, ariaLabel, label, xpath string) dom.ElementSnapshot {
	return dom.ElementSnapshot{ID: id, Tag: tag, XPath: xpath, AriaLabel: ariaLabel, LabelText: label, IsVisible: true, IsContainer: true}
}

// INSIDE looked for its container among the elements the snapshot keeps, and a
// <nav>, <form> or <table> is not one of them.
func TestPickContainer_NamedLandmarks(t *testing.T) {
	named := func(el dom.ElementSnapshot, ariaLabel string) dom.ElementSnapshot {
		el.AriaLabel = ariaLabel
		return el
	}
	elements := []dom.ElementSnapshot{
		insideEl(1, "div", "Path of the day Video", "/html/body/div[1]"),
		insideEl(2, "button", "Video", "/html/body/div[1]/button[1]"),
		named(insideEl(3, "button", "", "/html/body/button[1]"), "Path"),
		insideEl(4, "span", "☰", "/html/body/button[1]/span[1]"),
		insideBox(5, "nav", "Path", "", "/html/body/nav[1]"),
		insideEl(6, "button", "Video", "/html/body/nav[1]/button[1]"),
		// Two containers of one name, the first with nothing in it.
		insideBox(7, "form", "Login", "", "/html/body/form[1]"),
		insideBox(8, "form", "Login", "", "/html/body/form[2]"),
		insideEl(9, "button", "Send", "/html/body/form[2]/button[1]"),
		insideBox(10, "form", "Newsletter form", "", "/html/body/form[3]"),
		insideEl(11, "button", "Send", "/html/body/form[3]/button[1]"),
		insideEl(12, "div", "Newsletter archive July", "/html/body/div[2]"),
		insideEl(13, "a", "July", "/html/body/div[2]/a[1]"),
		// A list and a table of one name.
		insideBox(14, "ul", "", "Orders", "/html/body/ul[1]"),
		insideEl(15, "li", "Alice", "/html/body/ul[1]/li[1]"),
		insideBox(16, "table", "", "Orders", "/html/body/table[1]"),
		insideEl(17, "td", "Bob", "/html/body/table[1]/tbody[1]/tr[1]/td[1]"),
		// A section and the list in it have one name.
		named(insideEl(18, "section", "Trash Empty old.mp4", "/html/body/section[1]"), "Trash"),
		insideEl(19, "button", "Empty", "/html/body/section[1]/button[1]"),
		insideBox(20, "ul", "Trash", "", "/html/body/section[1]/ul[1]"),
		insideEl(21, "li", "old.mp4", "/html/body/section[1]/ul[1]/li[1]"),
		// Text alone, which is no element of the snapshot.
		insideBox(22, "aside", "Hints", "", "/html/body/aside[1]"),
	}
	rt := New(regConfig(), &MockPage{Elements: elements}, utils.NewLogger(io.Discard))
	snapshot, err := rt.loadSnapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, el := range snapshot {
		if el.IsContainer {
			t.Errorf("<%s> %q is among the elements every command ranks", el.Tag, el.AriaLabel+el.LabelText)
		}
	}

	for _, c := range []struct {
		label, kind string
		want        int
		fails       string
	}{
		{label: "Path", want: 5},
		{label: " path ", want: 5},
		{label: "Path", kind: "nav", want: 5},
		{label: "Login", want: 8},
		{label: "Newsletter", kind: "form", want: 10},
		{label: "Newsletter", want: 12}, // a part of its name: the box is as good
		{label: "Orders", want: 14},
		{label: "Orders", kind: "table", want: 16},
		{label: "Trash", want: 18},
		{label: "Trash", kind: "ul", want: 20},
		{label: "Hints", want: 22, fails: "no candidates found inside container"},
		{label: "Hint", want: 22, fails: "no candidates found inside container"},
		{label: "Basket", fails: "inside container not found"},
		{label: "{nobody}", fails: "inside container not found"},
	} {
		if c.label == "{nobody}" {
			rt.vars.Set("nobody", "", LevelRow)
		}
		got, inside, err := rt.pickContainer(c.label, c.kind, snapshot)
		if c.fails == "" && err != nil || c.fails != "" && (err == nil || !strings.Contains(err.Error(), c.fails)) {
			t.Errorf("INSIDE %q %s: error %v, want %q", c.label, c.kind, err, c.fails)
		}
		if got.ID != c.want {
			t.Errorf("INSIDE %q %s took %d <%s>, want %d", c.label, c.kind, got.ID, got.Tag, c.want)
		}
		if err == nil && len(inside) == 0 {
			t.Errorf("INSIDE %q %s: nothing inside", c.label, c.kind)
		}
	}
}

// What INSIDE alone may name is no target, no anchor and nothing to verify.
func TestNamedLandmark_IsNoCandidateForAnythingElse(t *testing.T) {
	page := func() *MockPage {
		return &MockPage{Elements: []dom.ElementSnapshot{
			insideBox(1, "form", "Login", "", "/html/body/form[1]"),
			insideEl(2, "button", "Send", "/html/body/form[1]/button[1]"),
			insideEl(3, "button", "Send", "/html/body/button[1]"),
		}}
	}
	for _, step := range []string{
		"CLICK 'Login'",
		"CLICK 'Send' NEAR 'Login'",
		"VERIFY that 'Login' is visible",
	} {
		if _, err := runSource(t, page(), step+"\n"); err == nil {
			t.Errorf("%s passed; the form is not to be seen by it", step)
		}
	}

	p := page()
	if _, err := runSource(t, p, "CLICK 'Send' INSIDE 'Login'\n"); err != nil {
		t.Fatalf("INSIDE: %v", err)
	}
	if len(p.Clicks) != 1 || p.Clicks[0].Y != float64(2*40+15) {
		t.Errorf("clicked at %v, want the form's button", p.Clicks)
	}
}
