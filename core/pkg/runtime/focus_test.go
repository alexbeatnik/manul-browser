package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/alexbeatnik/manul-browser/core/pkg/dom"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

// VERIFY that 'X' is focused asks the page what has the focus, and of the
// elements that carry the name takes the one that has it.
func TestVerify_Focused(t *testing.T) {
	dialog := regEl(1, "div", "Remove the post? Remove")
	inDialog := regEl(2, "button", "Remove")
	inDialog.XPath = dialog.XPath + "/button[1]"
	elements := []dom.ElementSnapshot{
		dialog, inDialog,
		regEl(3, "button", "Edit"), regEl(4, "button", "Edit"),
		regEl(5, "div", "Dune 2 h 35 min"), regEl(6, "div", "Dune: Part Two 2 h 46 min"),
	}
	for i := range elements {
		elements[i].Name = elements[i].VisibleText
	}
	for _, c := range []struct {
		name, focus, step, wantErr string
	}{
		{"it has it", `{"on":[3],"ids":[3]}`, "VERIFY that 'Edit' is focused", ""},
		{"the second of the name", `{"on":[4],"ids":[4]}`, "VERIFY that 'Edit' is focused", ""},
		{"another has it", `{"on":[3],"ids":[3]}`, "VERIFY that 'Remove' is focused",
			"target 'Remove' expected state focused, actual state not focused: the focus is on 'Edit'"},
		{"another has it, negated", `{"on":[3],"ids":[3]}`, "VERIFY that 'Remove' is NOT focused", ""},
		{"it has it, negated", `{"on":[3],"ids":[3]}`, "VERIFY that 'Edit' is NOT focused", "actual state focused"},
		{"nothing has it", `{"on":[],"ids":[]}`, "VERIFY that 'Edit' is focused", "nothing has the focus"},
		{"not on the page", `{"on":[3],"ids":[3]}`, "VERIFY that 'Save' is focused",
			"not found for state \"focused\": the focus is on 'Edit'"},
		{"a dialog is not its button", `{"on":[1],"ids":[1]}`, "VERIFY that 'Remove' is NOT focused", ""},
		{"the dialog itself", `{"on":[1],"ids":[1]}`, "VERIFY that 'Remove the post?' is focused", ""},
		{"a title beside a longer one", `{"on":[6],"ids":[6],"named":[5]}`, "VERIFY that 'Dune' is NOT focused", ""},
		{"the longer one", `{"on":[6],"ids":[6],"named":[6]}`, "VERIFY that 'Dune: Part Two' is focused", ""},
		{"a wrong selector", `{"error":"no selector"}`, "VERIFY that 'Edit' is focused", "no selector"},
	} {
		page := &MockPage{Elements: elements, EvalResult: func(expr string) ([]byte, bool) {
			return []byte(c.focus), strings.Contains(expr, "aria-activedescendant")
		}}
		hunt, err := dsl.Parse(strings.NewReader(c.step + "\n"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = New(regConfig(), page, utils.NewLoggerTo(nopWriter{}, nil)).RunHunt(context.Background(), hunt)
		if c.wantErr == "" && err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.wantErr)
		}
	}
}
