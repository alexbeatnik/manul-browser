package scorer

import (
	"testing"

	"github.com/alexbeatnik/manul-browser/core/pkg/dom"
)

// A query compares as the page's text does: runs of whitespace as one space.
// The snapshot folds them (dom.norm) and the scorer only trimmed, so a label
// written with two spaces, or a {var} that brought a tab, matched no label,
// aria-label, placeholder or test id exactly.
func TestScore_AQueryFoldsWhitespaceAsThePageDoes(t *testing.T) {
	fields := []dom.ElementSnapshot{
		{ID: 1, Tag: "input", InputType: "text", IsVisible: true, IsEditable: true, XPath: "/input[1]", LabelText: "First Name"},
		{ID: 2, Tag: "button", IsVisible: true, XPath: "/button[1]", AriaLabel: "Save draft"},
		{ID: 3, Tag: "input", InputType: "text", IsVisible: true, IsEditable: true, XPath: "/input[2]", Placeholder: "Search products"},
		{ID: 4, Tag: "button", IsVisible: true, XPath: "/button[2]", DataTestID: "checkout now"},
	}
	for i := range fields {
		fields[i].Normalize()
	}
	for i, pair := range [][2]string{
		{"First Name", "First  Name"},
		{"Save draft", "Save\tdraft"},
		{"Search products", "Search   products"},
		{"checkout now", "checkout \n now"},
	} {
		el := &fields[i]
		one := Score(pair[0], "", "", el, nil).Total
		spaced := Score(pair[1], "", "", el, nil).Total
		if spaced < one {
			t.Errorf("%q scores %.3f against %q's %.3f", pair[1], spaced, pair[0], one)
		}
	}
}
