package dsl

import (
	"fmt"
	"reflect"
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
		"CLICK the 'Delete' button NEAR 'Row 1' ON HEADER":                {target: "Delete", near: "Row 1", on: "header"},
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

// ON knows two regions. Any other was taken for the whole page, on an action,
// a state and a value alike: CLICK 'Save' ON main clicked whichever 'Save'
// ranked first.
func TestParse_AnUnknownRegionIsAnError(t *testing.T) {
	for _, line := range []string{
		"CLICK the 'Save' button ON main",
		"CLICK Save ON main",
		"CLICK 'Save' ON 'sidebar'",
		"CLICK 'Save' ON THE HEADER",
		"CLICK the 'Save' button ON THE 'Login' panel",
		"CLICK 'Save' NEAR 'Row 1' ON main",
		"DOUBLE CLICK 'Save' ON main",
		"RIGHT CLICK 'Save' ON main",
		"HOVER over 'Save' ON main",
		"FILL 'Email' field ON main with 'x'",
		"FILL 'Email' field with 'x' ON main",
		"FILL 'main' field with 'x' ON 'main'",
		"TYPE 'x' into the 'Email' field ON main",
		"SELECT 'x' from the 'City' dropdown ON main",
		"CHECK the checkbox for 'Terms' ON main",
		"UNCHECK 'Terms' ON main",
		"EXTRACT the 'Price' ON main into {price}",
		"UPLOAD 'a.png' to the 'Avatar' field ON main",
		"VERIFY that 'Zed' is visible ON main",
		"VERIFY SOFTLY that 'Zed' ON main is NOT checked",
		"VERIFY 'Email' field has value 'x' ON main",
		"WAIT FOR 'Zed' ON main",
		"WAIT FOR 'Zed' to be visible ON main",
		"WAIT FOR 'Zed' ON main to disappear",
		"HIGHLIGHT the 'Zed' button ON main",
		"VERIFY VISUAL 'Zed' ON main",
		"PRESS Tab ON 'Email' ON main",
	} {
		_, err := Parse(strings.NewReader("STEP 1: Do\n    " + line + "\n"))
		if err == nil || !strings.Contains(err.Error(), "line 2: ON HEADER and ON FOOTER are the regions") {
			t.Errorf("%s: %v, want an error naming the line and the regions", line, err)
		}
	}
}

// WAIT FOR, HIGHLIGHT, VERIFY VISUAL and PRESS … ON took qualifiers and
// dropped them, and a wait took one written after its state for the state.
func TestParse_QualifiersOfWaitsHighlightVisualAndPress(t *testing.T) {
	near := func(cmd Command) Command { cmd.NearAnchor = "Bob"; return cmd }
	row := func(cmd Command) Command { cmd.InsideContainer, cmd.InsideRowText = "Orders", "Bob"; return cmd }
	header := func(cmd Command) Command { cmd.OnRegion = "header"; return cmd }
	wait := func(state string) Command { return Command{Target: "Paid", WaitForState: state} }
	press := Command{PressTarget: "Amount"}
	for line, want := range map[string]Command{
		"WAIT FOR 'Paid' NEAR 'Bob'":                                                        near(wait("")),
		"WAIT FOR 'Paid' NEAR 'Bob' to be hidden":                                           near(wait("hidden")),
		"WAIT FOR 'Paid' to be hidden NEAR 'Bob'":                                           near(wait("hidden")),
		"WAIT UNTIL 'Paid' to be enabled INSIDE 'Orders' row with 'Bob'":                    row(wait("enabled")),
		"WAIT FOR 'Paid' to disappear ON HEADER":                                            header(wait("disappear")),
		"WAIT FOR 'Paid' ON HEADER to disappear":                                            header(wait("disappear")),
		"WAIT FOR 'Paid' to be visible on the page":                                         wait("visible"),
		"HIGHLIGHT the 'Paid' button NEAR 'Bob'":                                            near(Command{Target: "Paid", TypeHint: "button"}),
		"HIGHLIGHT 'Paid' NEAR 'Bob' field":                                                 near(Command{Target: "Paid"}),
		"VERIFY VISUAL the 'Paid' element INSIDE 'Orders' row with 'Bob'":                   row(Command{Target: "Paid", TypeHint: "element"}),
		"VERIFY VISUAL 'Paid' ON HEADER":                                                    header(Command{Target: "Paid"}),
		"PRESS Tab ON 'Amount' NEAR 'Bob'":                                                  near(press),
		"PRESS Tab 2 TIMES ON the 'Amount' field INSIDE 'Orders' row with 'Bob' THEN Enter": row(press),
		"PRESS Tab ON 'Amount' NEAR 'Bob' 2 TIMES THEN Enter":                               near(press),
		"PRESS Tab THEN Enter ON 'Amount' ON HEADER":                                        header(press),
		// ON in a PRESS names the target and is no region.
		"PRESS Tab ON 'Amount'":  press,
		"PRESS Tab ON Header":    {PressTarget: "Header"},
		"PRESS Escape ON 'main'": {PressTarget: "main"},
	} {
		got := parseLine(t, line)
		if got.Target != want.Target || got.TypeHint != want.TypeHint || got.PressTarget != want.PressTarget || got.WaitForState != want.WaitForState ||
			got.NearAnchor != want.NearAnchor || got.OnRegion != want.OnRegion ||
			got.InsideContainer != want.InsideContainer || got.InsideRowText != want.InsideRowText {
			t.Errorf("%s: %+v", line, got)
		}
	}
	for line, want := range map[string]string{
		"PRESS Tab 2 TIMES ON the 'Amount' field NEAR 'Bob' THEN Enter": "[{Tab 2} {Enter }]",
		"PRESS Tab ON 'Amount' NEAR 'Bob' 2 TIMES THEN Enter":           "[{Tab 2} {Enter }]",
		"PRESS Tab THEN Enter ON 'Amount' ON HEADER THEN Escape":        "[{Tab } {Enter } {Escape }]",
	} {
		if got := fmt.Sprint(parseLine(t, line).PressKeys); got != want {
			t.Errorf("%s presses %s, want %s", line, got, want)
		}
	}
}

// What stands after ON is not always a region: a target may be named there,
// ON THE PAGE is the whole page, and an unquoted value is all value.
func TestParse_WhatIsNotARegionIsStillRead(t *testing.T) {
	for line, want := range map[string][2]string{
		"CLICK the button ON THE 'Login' panel":       {"Login", ""},
		"CLICK the button ON 'Login'":                 {"Login", ""},
		"CLICK ON the 'Login' button":                 {"Login", ""},
		"CLICK on 'Login'":                            {"Login", ""},
		"HOVER over the icon ON THE 'Login' panel":    {"Login", ""},
		"CHECK the box ON 'Terms'":                    {"Terms", ""},
		"FILL the field ON THE 'Login' form with 'x'": {"Login", ""},
		"CLICK the 'Login' button on the page.":       {"Login", ""},
		"CLICK the 'Login' button ON HEADER.":         {"Login", "header"},
		"CLICK the 'Login' button on 'Footer'":        {"Login", "footer"},
		"CLICK the 'Turn on main' button":             {"Turn on main", ""},
		"FILL 'When' field with see you on Monday":    {"When", ""},
	} {
		hunt, err := Parse(strings.NewReader(line + "\n"))
		if err != nil {
			t.Errorf("%s: %v", line, err)
			continue
		}
		if cmd := hunt.Commands[0]; cmd.Target != want[0] || cmd.OnRegion != want[1] {
			t.Errorf("%s: target %q ON %q, want %q", line, cmd.Target, cmd.OnRegion, want)
		}
	}
}

// A condition's NEAR, ON and INSIDE stand before or after what it asks. They
// were read by nobody.
func TestConditionWhere(t *testing.T) {
	for cond, want := range map[string]Command{
		"'X' is present":                                           {},
		"'X' is present NEAR 'Y'":                                  {NearAnchor: "Y"},
		"'X' is NOT present near \"Y\"":                            {NearAnchor: "Y"},
		"'X' NEAR 'Y' is not present":                              {NearAnchor: "Y"},
		"button 'X' exists INSIDE 'Orders' row with 'Bob'":         {InsideContainer: "Orders", InsideRowText: "Bob"},
		"button 'X' INSIDE 'Orders' row with 'Bob' exists":         {InsideContainer: "Orders", InsideRowText: "Bob"},
		"button 'X' INSIDE 'Orders' row with 'Bob' not exists":     {InsideContainer: "Orders", InsideRowText: "Bob"},
		"button 'X' INSIDE 'Orders' dialog does not exist":         {InsideContainer: "Orders", InsideKind: "dialog"},
		"button 'X' NEAR 'Y' doesn't exist":                        {NearAnchor: "Y"},
		"text 'X' ON HEADER is present":                            {OnRegion: "header"},
		"text 'X' exists ON FOOTER NEAR 'Y'":                       {OnRegion: "footer", NearAnchor: "Y"},
		"'X' exists on the page":                                   {},
		"'Sale is on now NEAR you' is present":                     {},
		"the button ON THE 'Login' panel exists":                   {},
		"'X' is present INSIDE 'Who exists' row with 'is present'": {InsideContainer: "Who exists", InsideRowText: "is present"},
	} {
		if got := ConditionWhere(cond); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", cond, got, want)
		}
	}
}

// Which page is open is asked of one name. What came after it was not read, and
// the page is 'Basket' NEAR 'Nobody', or and 'Zed' is present, held on Basket.
func TestParse_ThePageIsEndsAtTheName(t *testing.T) {
	sources := func(is string) []string {
		return []string{
			"PRINT 'a'\nVERIFY that " + is + "\n",
			"PRINT 'a'\nIF " + is + ":\n    PRINT 'b'\n",
			"PRINT 'a'\nWHILE " + is + ":\n    PRINT 'b'\n",
			"IF {x}:\n    PRINT 'a'\nELIF " + is + ":\n    PRINT 'b'\n",
		}
	}
	for is, after := range map[string]string{
		"the page is 'Basket' NEAR 'Nobody'":                      "NEAR 'Nobody'",
		"the page is NOT 'Basket' INSIDE 'Orders' row with 'Bob'": "INSIDE 'Orders' row with 'Bob'",
		"page is \"Basket\" on header":                            "on header",
		"the page is '{name}' ON main":                            "ON main",
		"the page is 'Basket' NEAR ''":                            "NEAR ''",
		"the page is 'Basket' or 'Home'":                          "or 'Home'",
		"the page is 'Basket', 'Home'":                            "'Home'",
		"the page is 'Basket' and 'Zed' is present":               "and 'Zed' is present",
		"the page is 'Basket' and button 'Pay' exists":            "and button 'Pay' exists",
		"the page is 'Basket' and {x} != 'y'":                     "and {x} != 'y'",
		"the page is NOT 'Basket' and {x} == 'y'":                 "and {x} == 'y'",
		"the page is 'Basket' now":                                "now",
	} {
		for _, src := range sources(is) {
			_, err := Parse(strings.NewReader(src))
			if want := fmt.Sprintf("ends at the name and does not read %q", after); err == nil || !strings.Contains(err.Error(), "line ") || !strings.Contains(err.Error(), want) {
				t.Errorf("%q: %v, want %s", src, err, want)
			}
		}
	}
	// A name may hold any of it, and a sentence may end with its full stop.
	for _, is := range []string{"the page is 'Basket'", "the page is 'Basket'.", "the page is 'Basket' # or 'Home'", "the page is 'Salt and pepper or not'", "the page is 'a == b'", "the page is 'Комп'ютер'", "the page is 'Shops near you'", "the page is NOT 'Log on'", "the page is 'What's on today'", "page is 'Inside NEAR 5'"} {
		for _, src := range sources(is) {
			if _, err := Parse(strings.NewReader(src)); err != nil {
				t.Errorf("%q: %v", src, err)
			}
		}
	}
	if _, err := Parse(strings.NewReader("IF {title} == the page is 'x' near you:\n    PRINT 'b'\n")); err != nil {
		t.Errorf("a compared value is free text: %v", err)
	}
}

// 'A' is present and 'B' is present held with no B on the page: a condition
// read its first text and what was asked, and left out the rest. {x} == 'a' and
// {y} == 'b' took the rest for the value, and never held.
func TestParse_AConditionAsksOneThing(t *testing.T) {
	sources := func(cond string) []string {
		return []string{
			"PRINT 'a'\nIF " + cond + ":\n    PRINT 'b'\n",
			"PRINT 'a'\nWHILE " + cond + ":\n    PRINT 'b'\n",
			"IF {x}:\n    PRINT 'a'\nELIF " + cond + ":\n    PRINT 'b'\n",
			"IF {x}:\n    PRINT 'a'\nELSE IF " + cond + ":\n    PRINT 'b'\n",
		}
	}
	for cond, second := range map[string]string{
		"'A' is present and 'B' is present":                    "and 'B' is present",
		"button 'A' exists OR button 'B' exists":               "OR button 'B' exists",
		"'A' is NOT present but 'B' is present":                "but 'B' is present",
		"'A' and 'B' are present":                              "and 'B' are present",
		"'A', 'B' exist":                                       "'B' exist",
		"'A' is present, 'B' is present":                       "'B' is present",
		"'A' is present 'B' is present":                        "'B' is present",
		"'A' is present && 'B' is present":                     "&& 'B' is present",
		"'A' is present NEAR 'C' and 'B' is present":           "and 'B' is present",
		"'A' exists INSIDE 'C' row with 'D' or 'B' exists":     "or 'B' exists",
		"'A' NEAR 'C' is present and visible":                  "and visible",
		"'A' is present and {x} != 'y'":                        "and {x} != 'y'",
		"'A' is present and {x}":                               "and {x}",
		"'A' is present or not":                                "or not",
		"\"A\" does not exist and the page is 'B'":             "and the page is 'B'",
		"'Salt and pepper' is present and 'Not or' is present": "and 'Not or' is present",
		"{x} == 'a' and {y} == 'b'":                            "and {y} == 'b'",
		"{x} != 'a' or {y} CONTAINS \"b\"":                     "or {y} CONTAINS \"b\"",
		"{x} == a and {y} == b":                                "and {y} == b",
		"$x != 'a' and 'B' is present":                         "and 'B' is present",
		"{x} != {y} and button 'B' not exists":                 "and button 'B' not exists",
		"{x} == a and the page is 'B'":                         "and the page is 'B'",
		"{x} CONTAINS 'A' and it exists":                       "and it exists",
		"{x} == 'a' and {y}":                                   "and {y}",
		"{x} == 'a', 'b'":                                      "'b'",
		"'{x}' == 'a or b' or {y} == 'c'":                      "or {y} == 'c'",
	} {
		for _, src := range sources(cond) {
			_, err := Parse(strings.NewReader(src))
			if want := fmt.Sprintf("asks one thing and does not read %q", second); err == nil || !strings.Contains(err.Error(), "line ") || !strings.Contains(err.Error(), want) {
				t.Errorf("%q: %v, want %s", src, err, want)
			}
		}
	}
	// In quotes the words are text, and so is what a variable is compared with.
	for _, cond := range []string{
		"'Salt and pepper' is present", "button 'Save or exit' exists", `"A, 'B' or C" is present`, "'It exists and is present' exists",
		"'A' is present NEAR 'This or that'", "'A' exists INSIDE 'Terms and conditions' row with 'Yes, but'", "'A' ON HEADER is not present.",
		"the button ON THE 'Login' panel exists", "'A' is present # and 'B' is present",
		"{x} == salt and pepper exists", "{x} == salt and pepper", "{x} == {y} and {z}", "{x} and {y} == 'a and b'", "'{x}' != 'A or B'", "{x} == 'the page is \"A\" and 'B' exists'", "'salt' and 'pepper' == {x}", "{x}",
	} {
		for _, src := range sources(cond) {
			if _, err := Parse(strings.NewReader(src)); err != nil {
				t.Errorf("%q: %v", src, err)
			}
		}
	}
}

// A condition read its text and what was asked, and left out the rest: not 'A'
// exists held when A was there.
func TestParse_AConditionIsReadWhole(t *testing.T) {
	sources := func(cond string) []string {
		return []string{
			"PRINT 'a'\nIF " + cond + ":\n    PRINT 'b'\n",
			"PRINT 'a'\nWHILE " + cond + ":\n    PRINT 'b'\n",
			"IF {x}:\n    PRINT 'a'\nELIF " + cond + ":\n    PRINT 'b'\n",
			"IF {x}:\n    PRINT 'a'\nELSE IF " + cond + ":\n    PRINT 'b'\n",
		}
	}
	const forms = "; it asks 'text' is [NOT] present or button 'name' [not] exists"
	for cond, want := range map[string]string{
		"not 'A' exists":                              `"not"; for the opposite write 'A' not exists`,
		"NOT the button 'A' exists":                   `"NOT the button"; for the opposite write the button 'A' not exists`,
		"no 'A' is present":                           `"no"; for the opposite write 'A' is NOT present`,
		"no button \"A\" exists NEAR 'C'":             `"no button"; for the opposite write button "A" not exists`,
		"'A' never exists":                            `"never"; for the opposite write 'A' not exists`,
		"text 'A' no longer exists":                   `"no longer"; for the opposite write text 'A' not exists`,
		"'A' cannot exist":                            `"cannot"; for the opposite write 'A' not exists`,
		"not 'A' is NOT present":                      `"not"` + forms,
		"'A' is present in the cart":                  `"in the cart"` + forms,
		"'A' in the cart is present":                  `"in the cart"` + forms,
		"'A' is present in the cart NEAR 'C'":         `"in the cart"` + forms,
		"'A' exists 3 times":                          `"3 times"` + forms,
		"'A' is present 'B'":                          `"'B'"` + forms,
		"'A' still exists.":                           `"still"` + forms,
		"there exists 'A'":                            `"there"` + forms,
		"'A' is nonexistent":                          `"is nonexistent"` + forms,
		"'A' is presently shown":                      `"is presently shown"` + forms,
		"'A' is visible":                              `"is visible"` + forms,
		"'A' is present NEAR 'C' in the cart":         `"in the cart"` + forms,
		"'A' is present NEAR 'C' NEAR 'D'":            `"NEAR 'D'"` + forms,
		"'A' is present NEAR the total of 'C'":        `"total of"` + forms,
		"'A' NEAR 'C' never exists":                   `"never"; for the opposite write 'A' not exists`,
		"'A' exists INSIDE 'C' in the cart":           `"in the cart"` + forms,
		"'A' exists INSIDE 'C' row 'D'":               `"'D'"` + forms,
		"'A' exists INSIDE 'C' row with 'D' or later": `"or later"`,
		"'A' exists INSIDE 'C' row with 'D' in it":    `"in it"` + forms,
		"'A' exists INSIDE 'C' row with only 'D'":     `"only"` + forms,
		"'A' exists INSIDE 'C' row with 'D' cell":     `"cell"` + forms,
		"'A' exists INSIDE section 'C'":               `"section"` + forms,
		"'A' is present == true":                      `"== true": 'A' is present is asked by itself`,
		"button 'A' not exists != 'false'":            `"!= 'false'": button 'A' not exists is asked by itself`,
		"not {x} == 'a'":                              `"not"; for the opposite write {x} != 'a'`,
		"{x} is not == a":                             `"is not"; for the opposite write {x} != a`,
		"$x == not 'a'.":                              `"not"; for the opposite write $x != 'a'`,
		"not '{x}' != 'a'":                            `"not"; for the opposite write '{x}' == 'a'`,
		"{x} does not contains 'a'":                   `"does not"; put what is for the opposite under ELSE`,
		"{x} doesn’t CONTAINS 'a'":                    `"doesn’t"; put what is for the opposite under ELSE`,
	} {
		for _, src := range sources(cond) {
			if _, err := Parse(strings.NewReader(src)); err == nil || !strings.Contains(err.Error(), "line ") || !strings.Contains(err.Error(), "does not read "+want) {
				t.Errorf("%q: %v, want %s", src, err, want)
			}
		}
	}
	for _, cond := range []string{
		"'A' is present", "'A' is NOT present.", "'A' are present", "text 'A' is present", "button 'A' exists", "the 'A' button exists", "the search field 'A' does not exist",
		"checkbox 'A' doesn't exist", "'A' doesn’t exist", "'A' does exist", "exists 'A'", "dialog 'A' is present", "'A' menu item not exists", "{kind} 'A' exists", "'{x}' exists", `text "A" exists`,
		"'A' is present NEAR 'C'", "'A' NEAR 'C' is not present", "'A' is present NEAR the 'C' checkbox", "'A' is present NEAR 'C' price", "'A' is present near Bob in Kyiv", "'A' exists on the page", "'A' ON HEADER exists",
		"'A' is present ON FOOTER NEAR 'C'", "the button ON THE 'Login' panel exists", "'A' exists INSIDE 'C' dialog", "'A' exists INSIDE the 'C' section", "'A' exists INSIDE 'C' widget", "'A' exists INSIDE Basket",
		"'A' exists INSIDE 'C' row with 'D'", "'A' INSIDE 'C' table row with 'D' exists", "'A' exists INSIDE 'C' with 'D'", "'A' is present INSIDE 'C' row with 'D' NEAR 'E'", "'not in the cart' is present",
		"'A' exists # not there", "the page is 'A'", "page is not 'A'", "true", "{x}", "$x", "{x} == ''", "{x} == not found", "{x} != no", "{x} CONTAINS not here", "not a {x} == 'not a b'", "{x} and not {y} == 'a and not b'", "'A' == {x}",
		`{title} == "Dune" by Frank Herbert`, "{x} == exists", "{state} == 'x' on hold",
	} {
		for _, src := range sources(cond) {
			if _, err := Parse(strings.NewReader(src)); err != nil {
				t.Errorf("%q: %v", src, err)
			}
		}
	}
}

func TestConditionAsks(t *testing.T) {
	for cond, want := range map[string]struct {
		what    string
		negated bool
	}{
		"'A' exists": {"exists", false}, "'A' does exist": {"exists", false}, "'A' NOT EXISTS": {"exists", true}, "'A' not  exists": {"exists", true},
		"'A' does not exist": {"exists", true}, "'A' doesn't exist": {"exists", true}, "'A' doesn’t exist": {"exists", true},
		"'A' is present": {"present", false}, "'A' are present": {"present", false}, "'A' is NOT present": {"present", true}, "'A' is  not present NEAR 'C'": {"present", true},
		"'not exists' is present": {"present", false}, "'A' is nonexistent": {}, "'A' is presently here": {}, "{x}": {},
	} {
		if what, negated := ConditionAsks(cond); what != want.what || negated != want.negated {
			t.Errorf("%s: %q, %v, want %+v", cond, what, negated, want)
		}
	}
}

func TestParse_AConditionThatNamesNoPlaceIsAnError(t *testing.T) {
	for cond, want := range map[string]string{
		"'X' is present ON main":                 "not ON main",
		"'X' is NOT present ON THE HEADER":       "not ON the header",
		"button 'X' exists ON 'sidebar'":         "not ON sidebar",
		"'X' is present NEAR ''":                 "names nothing to look by",
		"'X' exists INSIDE 'Orders' row with ''": "names nothing to look by",
		"button NEAR 'Bob' exists":               "in quotes before NEAR, ON or INSIDE",
	} {
		for _, src := range []string{
			"PRINT 'a'\nIF " + cond + ":\n    PRINT 'b'\n",
			"PRINT 'a'\nWHILE " + cond + ":\n    PRINT 'b'\n",
			"IF {x}:\n    PRINT 'a'\nELIF " + cond + ":\n    PRINT 'b'\n",
			"IF {x}:\n    PRINT 'a'\nELSE IF " + cond + ":\n    PRINT 'b'\n",
		} {
			_, err := Parse(strings.NewReader(src))
			if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "line ") {
				t.Errorf("%q: %v, want %q", src, err, want)
			}
		}
	}
	// What a variable is compared with is free text.
	for _, cond := range []string{"{state} == it exists on hold", "{state} != 'x' on hold", "{note} CONTAINS is present on main", "{state}", "the page is 'Login'"} {
		if _, err := Parse(strings.NewReader("IF " + cond + ":\n    PRINT 'b'\n")); err != nil {
			t.Errorf("%s: %v", cond, err)
		}
	}
}

// What stood after INTO {name} went into the variable's name: the step passed,
// and {total} was never set.
func TestExtract_QualifiersAfterInto(t *testing.T) {
	for line, want := range map[string]Command{
		"EXTRACT 'Total' into {total} NEAR 'Refunds'":                    {NearAnchor: "Refunds"},
		"EXTRACT the 'Total' into {total} ON FOOTER":                     {OnRegion: "footer"},
		"EXTRACT 'Total' into {total} INSIDE 'Orders' row with 'Bob'":    {InsideContainer: "Orders", InsideRowText: "Bob"},
		"EXTRACT 'Total' NEAR 'Bob' into {total} INSIDE 'Orders'":        {NearAnchor: "Bob", InsideContainer: "Orders"},
		"EXTRACT 'Total' INSIDE 'Orders' row with 'Bob' into {total}":    {InsideContainer: "Orders", InsideRowText: "Bob"},
		"EXTRACT 'Total' into total NEAR 'Refunds'":                      {NearAnchor: "Refunds"},
		"EXTRACT 'Total' into {total}.":                                  {},
		"EXTRACT 'Moved into the house NEAR us' into {total} NEAR 'Bob'": {NearAnchor: "Bob"},
	} {
		hunt, err := Parse(strings.NewReader("STEP 1: t\n    " + line + "\n"))
		if err != nil {
			t.Errorf("%s: %v", line, err)
			continue
		}
		got := hunt.Commands[0]
		if got.ExtractVar != "total" || got.NearAnchor != want.NearAnchor || got.OnRegion != want.OnRegion ||
			got.InsideContainer != want.InsideContainer || got.InsideRowText != want.InsideRowText {
			t.Errorf("%s: var %q near %q on %q inside %q row %q", line, got.ExtractVar, got.NearAnchor, got.OnRegion, got.InsideContainer, got.InsideRowText)
		}
	}
	for _, line := range []string{"EXTRACT 'Total' into {total} BESIDE 'Bob'", "EXTRACT 'Total' into {total} ON main"} {
		if _, err := Parse(strings.NewReader("STEP 1: t\n    " + line + "\n")); err == nil || !strings.Contains(err.Error(), "line 2") {
			t.Errorf("%s: err = %v, want an error naming the line", line, err)
		}
	}
}

// SCROLL moves the window or a box. NEAR, ON and a row were dropped, and the
// window scrolled.
func TestScroll_RefusesAPlaceItDoesNotRead(t *testing.T) {
	for _, line := range []string{
		"SCROLL DOWN NEAR 'Orders'",
		"SCROLL DOWN ON FOOTER",
		"SCROLL DOWN inside 'List' NEAR 'Orders'",
		"SCROLL DOWN inside 'Orders' row with 'Bob'",
		"SCROLL NEAR 'Orders'",
	} {
		if _, err := Parse(strings.NewReader("STEP 1: t\n    " + line + "\n")); err == nil || !strings.Contains(err.Error(), "line 2: SCROLL") {
			t.Errorf("%s: err = %v, want an error naming the line", line, err)
		}
	}
	for line, container := range map[string]string{
		"SCROLL DOWN":                            "",
		"SCROLL UP on the page":                  "",
		"SCROLL DOWN inside the 'Goods ON sale'": "Goods ON sale",
		"SCROLL INSIDE '{box}'":                  "{box}",
		"SCROLL DOWN inside the list":            "list",
	} {
		hunt, err := Parse(strings.NewReader("STEP 1: t\n    " + line + "\n"))
		if err != nil {
			t.Errorf("%s: %v", line, err)
		} else if got := hunt.Commands[0].ScrollContainer; got != container {
			t.Errorf("%s: container %q, want %q", line, got, container)
		}
	}
}
