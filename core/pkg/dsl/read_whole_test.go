package dsl

import (
	"strings"
	"testing"
)

// An action took the first text in quotes and left out the rest: CLICK 'Remove'
// in the footer clicked one in the page, and passed.
func TestParse_AnActionIsReadWhole(t *testing.T) {
	const (
		one   = "; it does one thing to what it names in quotes"
		wait  = "; it waits for 'text' to be visible"
		name  = ": a name of more than one word stands in quotes"
		text  = ": the text stands in quotes"
		named = ": a name stands in quotes"
	)
	for line, want := range map[string]string{
		"CLICK 'A' in the footer":                               `"in the footer"` + one,
		"CLICK the 'A' button in the 'B' row":                   `"in the 'B' row"` + one,
		"CLICK the second 'A' button":                           `"second"` + one,
		"CLICK the first 'A'":                                   `"first"` + one,
		"CLICK the button next to 'A'":                          `"next to"` + one,
		"CLICK 'A' twice":                                       `"twice"` + one,
		"CLICK 'A' 3 times":                                     `"3 times"` + one,
		"CLICK 'A' and wait":                                    `"and wait"` + one,
		"CLICK 'A' 'B'":                                         `"'B'"` + one,
		"CLICK 'A' if it exists":                                `"if it exists"` + one,
		"CLICK the {n} 'A' button":                              `"{n}"` + one,
		"CLICK 'A' NEAR 'B' in the footer":                      `"in the footer"` + one,
		"CLICK 'A' NEAR 'B' NEAR 'C'":                           `"NEAR 'C'"` + one,
		"CLICK 'A' INSIDE 'B' row 'C'":                          `"'C'"` + one,
		"CLICK 'A' INSIDE 'B' row with 'C' or 'D'":              `"or 'D'"` + one,
		"CLICK the button ON THE left 'A' panel":                `"left"` + one,
		"CLICK the delete button NEAR 'A'":                      `"delete button"` + named,
		"CLICK Save NEAR 'A'":                                   `"Save"` + named,
		"CLICK Sign in":                                         `"in"` + name,
		"CLICK the Log out button":                              `"out"` + name,
		"CLICK {first} {last}":                                  `"{last}"` + name,
		"DOUBLE CLICK 'A' in the list":                          `"in the list"` + one,
		"RIGHT CLICK the last 'A'":                              `"last"` + one,
		"HOVER over 'A' for 2 seconds":                          `"for 2 seconds"` + one,
		"HIGHLIGHT every 'A'":                                   `"every"` + one,
		"VERIFY VISUAL 'A' in the footer":                       `"in the footer"` + one,
		"FILL 'A' field with 'x' and press Enter":               `"and press Enter"` + one,
		"FILL 'A' field in the footer with 'x'":                 `"in the footer"` + one,
		"FILL 'A' field 'x'":                                    `"'x'"` + one,
		"FILL 'A' in the form with 'x' NEAR 'B'":                `"in the form"` + one,
		"FILL 'A' NEAR 'B' with 'x' NEAR 'C'":                   `"NEAR 'C'"` + one,
		"FILL 'A' field with 'say 'hi''":                        `"'"` + one,
		"FILL Email address with 'x'":                           `"address"` + name,
		"TYPE hello into 'A'":                                   `"hello"` + text,
		"TYPE {who} into the 'A' field":                         `"{who}"` + text,
		"TYPE 'x' in the 'A' field":                             `"in the 'A' field"` + one,
		"TYPE 'x' into the 'A' field and submit":                `"and submit"` + one,
		"SELECT Kyiv from 'A'":                                  `"Kyiv"` + text,
		"CHOOSE 'x' in 'A'":                                     `"in 'A'"` + one,
		"SELECT 'x' and 'y' from the 'A' list":                  `"and 'y'"` + one,
		"SELECT 'x' from the first 'A' dropdown":                `"first"` + one,
		"CHECK 'A' if it is there":                              `"if it is there"` + one,
		"CHECK the second checkbox for 'A'":                     `"second checkbox for"` + one,
		"CHECK the second checkbox for A and B":                 `"second checkbox"` + named,
		"CHECK 'A' for 'B'":                                     `"for 'B'"` + one,
		"UNCHECK all 'A'":                                       `"all"` + one,
		"EXTRACT the price of 'A' into {p}":                     `"price of"` + one,
		"EXTRACT 'A' to {p}":                                    `"to {p}"` + one,
		"EXTRACT 'A' in the cart into {p} NEAR 'B'":             `"in the cart"` + one,
		"EXTRACT 'A' into {p} NEAR 'B' in the cart":             `"in the cart"` + one,
		"UPLOAD 'a.png' to 'A' in the footer":                   `"in the footer"` + one,
		"PRESS Enter ON 'A' in the footer":                      `"in the footer"` + one,
		"PRESS Tab ON the last 'A' field 2 TIMES THEN Enter":    `"last"` + one,
		"WAIT FOR 'A' in the cart":                              `"in the cart"` + wait,
		"WAIT FOR 'A' to be visible NEAR 'B' in the cart":       `"in the cart"` + wait,
		"WAIT UNTIL 'A' is hidden":                              `"is hidden"` + wait,
		"WAIT UNTIL 'A' disappears":                             `"disappears"` + wait,
		"WAIT UNTIL 'A' exists":                                 `"exists"` + wait,
		"WAIT FOR Loading to disappear":                         `"Loading"` + text,
		"WAIT FOR Loading NEAR 'A'":                             `"Loading"` + text,
		"SCROLL DOWN to 'A'":                                    `"to 'A'"; SCROLL DOWN and SCROLL UP move the page by one screen`,
		"SCROLL TO the bottom":                                  `"TO the bottom"; SCROLL DOWN`,
		"SCROLL DOWN 3 times":                                   `"3 times"; SCROLL DOWN`,
		"SCROLL the page up":                                    `"the page up"; SCROLL DOWN`,
		"SCROLL DOWNWARDS":                                      `"DOWNWARDS"; SCROLL DOWN`,
		"SCROLL DOWN inside 'A' to the end":                     `"to the end"`,
		"VERIFY 'A' field in the footer has value 'x'":          `"in the footer"` + one,
		"VERIFY that 'A' field not has value 'x'":               `"not"` + one,
		"VERIFY 'A' field has value 'x' or 'y'":                 `"or 'y'"` + one,
		"VERIFY 'A' field has value 'x' NEAR 'B' in the footer": `"in the footer"` + one,
	} {
		_, err := Parse(strings.NewReader("STEP 1: Go\n    PRINT 'a'\n    " + line + "\n"))
		if err == nil || !strings.HasPrefix(err.Error(), "line 3: the step does not read "+want) {
			t.Errorf("%s: %v, want %s", line, err, want)
		}
	}
	for line, want := range map[string]string{
		"DRAG 'A' to 'B'":                                    "DRAG reads",
		"DRAG 'A' and drop onto 'B'":                         "DRAG reads",
		"DRAG 'A' and drop it into 'B' in the footer":        "DRAG reads",
		"DRAG the card 'A' and drop it into 'B'":             "DRAG reads",
		"DRAG 'A' slowly and drop it into 'B'":               "DRAG reads",
		"VERIFY that 'A' in the cart is present":             `"in the cart"`,
		"VERIFY that 'A' big blue button is enabled":         `"big blue button"`,
		"VERIFY that 'A' is present NEAR 'B' in the cart":    `"in the cart"`,
		"VERIFY that 'A' NEAR 'B' in the cart is present":    `"in the cart"`,
		"VERIFY that 'A' is present INSIDE 'B' row 'C'":      `"'C'"`,
		"VERIFY that 'A' is checked INSIDE 'B' row with C D": "",
		"VERIFY that 'A' is present INSIDE section 'B'":      `"section"`,
		"VERIFY that 'A' is enabled NEAR 'B' NEAR 'C'":       `"NEAR 'C'"`,
	} {
		_, err := Parse(strings.NewReader("STEP 1: Go\n    PRINT 'a'\n    " + line + "\n"))
		if want == "" {
			if err != nil {
				t.Errorf("%s: %v", line, err) // a row's text may stand without quotes
			}
			continue
		}
		if err == nil || !strings.HasPrefix(err.Error(), "line 3: ") || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %s", line, err, want)
		}
	}
}

// Words for the kind of thing, and one that names it, go on being read.
func TestParse_WhatAnActionReads(t *testing.T) {
	for _, line := range []string{
		"CLICK 'A'", "CLICK the 'A' button.", "Click on the 'A' link", "CLICK the button 'A'", "CLICK the radio button for 'A'", "CLICK the link called 'A'", "CLICK the button labelled 'A'",
		"CLICK the button with text 'A'", "CLICK the 'Pro' plan", "CLICK the 'A' menu item", "CLICK the 'A' check-box", "CLICK the 'Радіо' перемикач", "CLICK the 'City' picker button", "CLICK 'in the footer'",
		"CLICK login", "CLICK the Submit button", "CLICK {label}", "CLICK the {label} button", "CLICK Save NEAR Bob in Kyiv", "CLICK 'A' NEAR Bob in Kyiv", "CLICK the button ON THE 'Login' panel", "CLICK the button NEAR 'A'",
		"CLICK 'A' ON HEADER", "CLICK 'A' on the page", "CLICK 'A' NEAR 'B' checkbox", "CLICK 'A' NEAR the 'B' price", "CLICK 'A' INSIDE 'B' dialog", "CLICK 'A' INSIDE the 'B' section with 'C'",
		"CLICK 'A' INSIDE 'B' table row with 'C' ON FOOTER", "CLICK 'A' INSIDE Basket", "CLICK 'A' # in the footer", "CLICK 'It's Only the Himalayas' link",
		"DOUBLE CLICK the 'A' cell", "RIGHT CLICK the 'A' element", "HOVER over the 'A' menu", "HOVER 'A'", "HIGHLIGHT the 'A' button", "VERIFY VISUAL the 'A' element", "VERIFY VISUAL 'A' INSIDE 'B'",
		"FILL 'A' field with 'x'", "FILL the 'A' text area with ''", "FILL 'A' with see you on Monday and press Enter", "FILL 'A' NEAR 'B' with 'x'", "FILL 'A' field with 'x' INSIDE 'B' form", "FILL Email with 'x'", "FILL 'A' field with '{x}'",
		"TYPE 'x' into the 'A' field", "TYPE 'x' into A", "TYPE 'x' into 'A' ON HEADER", "TYPE the text 'x' into 'A'", "TYPE 'x' into {field}", "TYPE 'x' into the Email field", "SELECT 'x' from the City dropdown NEAR 'B'", "TYPE 'x' into '{field}' NEAR 'B'", "TYPE '' into 'A'", "TYPE 'go into town' into 'A'",
		"SELECT 'x' from {list}", "SELECT 'x from y' from 'A'", "CHOOSE '' from 'A' INSIDE 'B' row with 'C'",
		"SELECT 'x' from the 'A' dropdown", "SELECT the 'x' option from the 'A' list NEAR 'B'", "CHOOSE 'x' from A", "CHECK 'A'", "CHECK the 'A' checkbox", "CHECK the checkbox for 'A' INSIDE 'B' dialog", "CHECK the checkbox for Terms and conditions",
		"UNCHECK the box for 'A'", "DRAG 'A' and drop it into 'B'", "DRAG the 'A' and drop into 'B'", "Drag the element 'A' and drop it into 'B'.", "DRAG {card} and drop it into {column}", "DRAG Card A and drop it into Column B",
		"EXTRACT the 'A' into {p}", "EXTRACT 'A' value into {p} NEAR 'B'", "EXTRACT the text of 'A' into {p}", "EXTRACT the Total price into {p}", "EXTRACT 'A' INSIDE 'B' row with 'C' into {p}",
		"UPLOAD 'a.png' to 'A'", "UPLOAD 'a.png' to the 'A' file input", "PRESS Enter ON 'A'", "PRESS Tab 2 TIMES ON the 'A' field NEAR 'B' THEN Enter", "PRESS Tab ON Header", "PRESS Enter",
		"WAIT FOR 'A'", "WAIT FOR the 'A' button to be enabled", "WAIT UNTIL 'A' to be visible NEAR 'B'", "WAIT FOR 'A' to disappear ON HEADER.", "WAIT 2 seconds", "WAIT FOR SELECTOR a > b", "WAIT FOR RESPONSE '/a b'",
		"SCROLL DOWN", "SCROLL UP", "SCROLL DOWN the page", "SCROLL UP on the page", "SCROLL DOWN inside the 'A' list", "SCROLL INSIDE 'A'", "SCROLL DOWN inside the list",
		"VERIFY 'A' field has value 'x'", "VERIFY that the 'A' field has value 'x' INSIDE 'B' form", "VERIFY 'A' has text see you on Monday", "VERIFY Email has value 'x'",
		"VERIFY that 'Pro' plan is selected", "VERIFY that 'A' is present INSIDE 'B' widget", "VERIFY that dialog 'A' is present", "VERIFY that the 'A' menu item is NOT present INSIDE 'B' row with 'C' NEAR 'D' price",
	} {
		if _, err := Parse(strings.NewReader("STEP 1: Go\n    " + line + "\n")); err != nil {
			t.Errorf("%s: %v", line, err)
		}
	}
}

// TYPE and SELECT that named no field took one themselves, and passed.
func TestParse_TypeAndSelectNameTheirField(t *testing.T) {
	const field, list = "TYPE names no field: write TYPE 'x' into 'Email'", "SELECT names no list: write SELECT 'x' from 'Country'"
	for line, want := range map[string]string{
		"TYPE 'x'": field, "TYPE 'x'.": field, "Type \"x\" into": field, "TYPE 'x' into ''": field, "TYPE 'x' into \"\"": field, "TYPE 'x' into ' '": field, "TYPE 'x' into the ''": field,
		"TYPE 'x' NEAR 'A'": field, "TYPE 'x' into NEAR 'A'": field, "TYPE 'x' ON HEADER": field, "TYPE 'x' # into 'A'": field,
		"SELECT 'x'": list, "CHOOSE 'x' from": list, "SELECT 'x' from ''": list, "SELECT the 'x' option": list, "SELECT 'x' INSIDE 'A' row with 'B'": list, "SELECT 'x' from '' NEAR 'A'": list, "SELECT 'x' from NEAR 'A'": list,
	} {
		_, err := Parse(strings.NewReader("STEP 1: Go\n    PRINT 'a'\n    " + line + "\n"))
		if err == nil || err.Error() != "line 3: "+want {
			t.Errorf("%s: %v, want %s", line, err, want)
		}
	}
}
