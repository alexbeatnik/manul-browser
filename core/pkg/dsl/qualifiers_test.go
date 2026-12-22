package dsl

import (
	"strings"
	"testing"
)

// NEAR, ON and INSIDE are the same on every action that looks for an element,
// and each one's argument ends where the next qualifier begins. They were read
// only after CLICK, so FILL 'Email' with 'a@b.com' NEAR 'Billing' typed
// "a@b.com' NEAR 'Billing" into whichever Email field scored best; and NEAR
// took the rest of the line, ON and a type hint included.
func TestQualifiers_OnEveryActionAndEachBounded(t *testing.T) {
	type want struct{ target, value, near, on, inside, kind, row string }
	for line, w := range map[string]want{
		"CLICK the 'Delete' button NEAR 'Row 1' ON main":                  {target: "Delete", near: "Row 1", on: "main"},
		"CLICK 'Delete' NEAR 'Cancel' button":                             {target: "Delete", near: "Cancel"},
		"CLICK the 'Edit' button INSIDE 'Team' row with 'Ada' NEAR 'Ada'": {target: "Edit", inside: "Team", row: "Ada", near: "Ada"},
		"FILL 'Email' field with 'a@b.com' NEAR 'Billing'":                {target: "Email", value: "a@b.com", near: "Billing"},
		"FILL 'Email' field with 'a@b.com' INSIDE 'Billing' section":      {target: "Email", value: "a@b.com", inside: "Billing", kind: "section"},
		"FILL 'Comment' field with see you on Monday":                     {target: "Comment", value: "see you on Monday"},
		// An empty value is a quoted value too: it typed "' NEAR 'Billing".
		"FILL 'Email' field with '' NEAR 'Billing'":                     {target: "Email", value: "", near: "Billing"},
		"FILL 'Email' field with \"\" INSIDE 'Billing' form":            {target: "Email", value: "", inside: "Billing", kind: "form"},
		"TYPE 'hello' into the 'Search' field ON HEADER":                {target: "Search", value: "hello", on: "header"},
		"SELECT 'Blue' from the 'Colour' dropdown NEAR 'Billing'":       {target: "Colour", value: "Blue", near: "Billing"},
		"CHECK the checkbox for 'Remember me' NEAR 'Sign in'":           {target: "Remember me", near: "Sign in"},
		"UNCHECK the checkbox for 'News' INSIDE 'Settings' dialog":      {target: "News", inside: "Settings", kind: "dialog"},
		"HOVER over the 'Menu' button ON HEADER":                        {target: "Menu", on: "header"},
		"EXTRACT the 'Price' NEAR 'Manul Plush' into {price}":           {target: "Price", near: "Manul Plush"},
		"UPLOAD 'a.png' to the 'Avatar' field INSIDE 'Profile' section": {target: "Avatar", inside: "Profile", kind: "section"},
		"DOUBLE CLICK the 'Cell' NEAR 'Total'":                          {target: "Cell", near: "Total"},
		"CLICK the 'Logo' link ON HEADER":                               {target: "Logo", on: "header"},
		"CLICK the 'Turn on the light' button":                          {target: "Turn on the light"},
		// VERIFY … has value took the rest of the line as the value.
		"VERIFY 'Навушники' field has value 'M-Track Solo' NEAR 'Точність такту'": {target: "Навушники", value: "M-Track Solo", near: "Точність такту"},
		"VERIFY 'Email' field NEAR 'Billing' has value 'a@b.com'":                 {target: "Email", value: "a@b.com", near: "Billing"},
		"VERIFY Email has value \"a@b.com\" INSIDE 'Billing' form":                {target: "Email", value: "a@b.com", inside: "Billing", kind: "form"},
		"VERIFY 'Notes' field has text see you on Monday":                         {target: "Notes", value: "see you on Monday"},
	} {
		cmd := mustParseLine(t, line)
		got := want{cmd.Target, cmd.Value, cmd.NearAnchor, cmd.OnRegion, cmd.InsideContainer, cmd.InsideKind, cmd.InsideRowText}
		if cmd.Type == CmdExtract {
			got.value = ""
			if cmd.ExtractVar != "price" {
				t.Errorf("%s: into {%s}", line, cmd.ExtractVar)
			}
		}
		if got != w {
			t.Errorf("%s:\n got %+v\nwant %+v", line, got, w)
		}
	}
}

// ELIF and ELSE IF keep their condition as IF does: as written, for the
// runtime to give @var: values when it asks.
func TestParse_ConditionsAreKeptAsWritten(t *testing.T) {
	h, err := Parse(strings.NewReader("@var: {mode} = dark\nSTEP 1: x\n    IF '{mode}' == 'light':\n        PRINT \"l\"\n    ELIF '{mode}' == 'dark':\n        PRINT \"d\"\n    ELSE IF '{mode}' == 'dim':\n        PRINT \"m\"\nDONE.\n"))
	if err != nil {
		t.Fatal(err)
	}
	var conds []string
	var walk func([]Command)
	walk = func(cmds []Command) {
		for _, c := range cmds {
			if c.Type == CmdIf {
				conds = append(conds, c.Condition)
				for _, b := range c.Branches {
					conds = append(conds, b.Condition)
				}
			}
			walk(c.Body)
		}
	}
	walk(h.Commands)
	// Every branch as written, IF's included: the runtime gives {mode} its
	// value when it asks. Expanded at parse time, IF {mode} == 'dark' became
	// dark == 'dark', which no condition form reads.
	want := []string{"'{mode}' == 'light'", "'{mode}' == 'light'", "'{mode}' == 'dark'", "'{mode}' == 'dim'"}
	if strings.Join(conds, " | ") != strings.Join(want, " | ") {
		t.Errorf("conditions: %q, want %q", conds, want)
	}
}

// VERIFY FIELD's target is what comes before HAS, quoted or not; it took the
// first quoted text of the line, which without quotes on the target was the
// expected value. SCROLL INSIDE without a direction scrolls the container; the
// first word was dropped as a direction, and with it INSIDE.
func TestParse_VerifyFieldTargetAndScrollInside(t *testing.T) {
	for line, target := range map[string]string{
		`VERIFY Email has value "a@b.com"`:               "Email",
		`VERIFY the 'Email' field has value 'a@b.com'`:   "Email",
		`VERIFY that the Email field has text 'a@b.com'`: "Email",
	} {
		if cmd := mustParseLine(t, line); cmd.Target != target || cmd.Value != "a@b.com" {
			t.Errorf("%s: target %q value %q", line, cmd.Target, cmd.Value)
		}
	}
	for line, want := range map[string][2]string{
		"SCROLL INSIDE 'Sidebar'":      {"down", "Sidebar"},
		"SCROLL DOWN INSIDE 'Sidebar'": {"down", "Sidebar"},
		"SCROLL UP INSIDE the Sidebar": {"up", "Sidebar"},
		"SCROLL DOWN":                  {"down", ""},
	} {
		if cmd := mustParseLine(t, line); cmd.ScrollDirection != want[0] || cmd.ScrollContainer != want[1] {
			t.Errorf("%s: %q %q", line, cmd.ScrollDirection, cmd.ScrollContainer)
		}
	}
}

// The type word after a qualifier's label is that label's, not the target's.
func TestParse_ATypeWordAfterAQualifierIsNotTheTargets(t *testing.T) {
	for line, want := range map[string]string{
		"CLICK 'Edit' NEAR 'Newsletter' checkbox":        "",
		"CLICK the 'Edit' button NEAR 'Newsletter' link": "button",
		"HOVER over 'Edit' INSIDE 'Team' dropdown":       "",
	} {
		hunt, err := Parse(strings.NewReader(line + "\n"))
		if err != nil {
			t.Fatal(err)
		}
		if cmd := hunt.Commands[0]; cmd.Target != "Edit" || cmd.TypeHint != want {
			t.Errorf("%s: target %q, type %q; want Edit, %q", line, cmd.Target, cmd.TypeHint, want)
		}
	}
}

// A state VERIFY keeps where it was told to look.
func TestParse_AStateVerifyHasQualifiers(t *testing.T) {
	for _, verb := range []string{"VERIFY", "VERIFY SOFTLY"} {
		hunt, err := Parse(strings.NewReader(verb + " that 'Save it' is NOT checked NEAR 'Billing'\n"))
		if err != nil {
			t.Fatal(err)
		}
		cmd := hunt.Commands[0]
		if cmd.VerifyText != "Save it" || cmd.VerifyState != "checked" || !cmd.VerifyNegated || cmd.NearAnchor != "Billing" {
			t.Errorf("%s: %+v", verb, cmd)
		}
	}
}

// A byte order mark is not part of the first line.
func TestParse_AByteOrderMarkIsNotText(t *testing.T) {
	hunt, err := Parse(strings.NewReader("\uFEFF@title: First\nCLICK 'Go'\n"))
	if err != nil {
		t.Fatal(err)
	}
	if hunt.Title != "First" || len(hunt.Commands) != 1 {
		t.Errorf("title %q, %d commands", hunt.Title, len(hunt.Commands))
	}
}
