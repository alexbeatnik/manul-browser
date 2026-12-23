package dsl

import (
	"reflect"
	"strings"
	"testing"
)

// VERIFY that 'Save' is highlighted passed whatever was: a state the parser
// does not know was left out, and the step asked whether "Save" is on the page.
func TestVerify_AnUnknownStateIsAnErrorWhenRead(t *testing.T) {
	for line, state := range map[string]string{
		"VERIFY that 'First' is banana":            `"banana"`,
		"VERIFY that 'First' is NOT Highlighted":   `"Highlighted"`,
		"VERIFY that 'First' is banana NEAR 'Two'": `"banana"`,
		"VERIFY SOFTLY that 'First' is banana":     `"banana"`,
		"VERIFY that 'Both' are banana":            `"banana"`,
		"VERIFY that 'Total' is '5 items'":         `"'5 items'"`,
		"VERIFY that 'First' is":                   `""`,
		"VERIFY that 'First' is NOT":               `""`,
	} {
		_, err := Parse(strings.NewReader("STEP 1: Look\n    " + line + "\n"))
		if err == nil {
			t.Errorf("%s: no error", line)
			continue
		}
		for _, want := range []string{"line 2", state, "present, checked, unchecked, visible, hidden, enabled, disabled, selected, focused"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: error %q does not contain %q", line, err, want)
			}
		}
	}
}

func TestVerify_KnownStatesAreRead(t *testing.T) {
	for _, c := range []struct {
		line    string
		typ     CommandType
		state   string
		negated bool
	}{
		{"VERIFY that 'X' is present", CmdVerify, "", false},
		{"VERIFY that 'X' is NOT present.", CmdVerify, "", true},
		{"VERIFY that 'X' are present", CmdVerify, "", false},
		{"VERIFY that 'X'", CmdVerify, "", false},
		{"VERIFY that 'This is banana' is present", CmdVerify, "", false},
		{"VERIFY that 'X' is ENABLED", CmdVerifyField, "enabled", false},
		{"VERIFY that 'X' is unchecked.", CmdVerifyField, "unchecked", false},
		{"VERIFY that 'X' is focused", CmdVerifyField, "focused", false},
		{"VERIFY that 'X' button is NOT Focused NEAR 'Y'", CmdVerifyField, "focused", true},
		{"VERIFY SOFTLY that 'X' is focused", CmdVerifySoft, "focused", false},
		// Two spaces were a state of no known form, and so no state at all.
		{"VERIFY that 'X' is  disabled", CmdVerifyField, "disabled", false},
		{"VERIFY that 'X' is  NOT  checked NEAR 'Y'", CmdVerifyField, "checked", true},
	} {
		cmd := parseOne(t, c.line)
		if cmd.Type != c.typ || cmd.VerifyState != c.state || cmd.VerifyNegated != c.negated || cmd.VerifyText == "" {
			t.Errorf("%s: type=%s state=%q negated=%v text=%q", c.line, cmd.Type, cmd.VerifyState, cmd.VerifyNegated, cmd.VerifyText)
		}
	}
}

// VERIFY that 'Error' does not exist passed on a page that showed "Error", and
// VERIFY that Nonsense is present passed on every page: what the parser did not
// understand of the line it left out.
func TestVerify_ALineNotUnderstoodIsAnErrorWhenRead(t *testing.T) {
	for line, want := range map[string]string{
		"VERIFY that 'Error' does not exist":                   `"does not exist"`,
		"VERIFY that 'Error' isn't present":                    `"isn't present"`,
		"VERIFY that 'Error' isn’t present":                    `"isn’t present"`,
		"VERIFY that 'Error' exists":                           `"exists"`,
		"VERIFY that 'Error' not present":                      `"not present"`,
		"VERIFY that 'Error' disappears":                       `"disappears"`,
		"VERIFY that 'Error' to be visible":                    `"to be visible"`,
		"VERIFY that 'Error' no longer is present":             `"no longer"`,
		"VERIFY that 'Error' message never is visible":         `"never"`,
		"VERIFY no 'Error' is present":                         `"no"`,
		"VERIFY that the page does not contain 'Error'":        `"page does not contain"`,
		"VERIFY SOFTLY that 'Error' does not exist":            `"does not exist"`,
		"VERIFY that 'Email' field does not have value 'x'":    `"does not have value 'x'"`,
		"VERIFY that 'One' and 'Two' are present":              `"and 'Two'"`,
		"VERIFY that 'One' is present and 'Two' is present":    `"and 'Two' is present"`,
		"VERIFY that 'One' is checked and enabled":             `"and enabled"`,
		"VERIFY that 'One' is present in the cart":             `"in the cart"`,
		"VERIFY that 'One' is checked NEAR 'Two' and is ready": `"and is ready"`,
		"VERIFY that Nonsense is present":                      "in quotes",
		"VERIFY that {title} is present":                       "in quotes",
		"VERIFY SOFTLY that Nonsense is present":               "in quotes",
		"VERIFY that '' is present":                            "in quotes",
		"VERIFY that the page is Login":                        "in quotes",
		"VERIFY Nonsense":                                      "in quotes",
	} {
		_, err := Parse(strings.NewReader("STEP 1: Look\n    " + line + "\n"))
		if err == nil {
			t.Errorf("%s: no error", line)
			continue
		}
		for _, w := range []string{"line 2", want} {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: error %q does not contain %q", line, err, w)
			}
		}
	}
}

// Every wording the docs and the suites use goes on being read.
func TestVerify_WhatIsUnderstoodIsRead(t *testing.T) {
	for _, line := range []string{
		"VERIFY that 'X' is present",
		"VERIFY 'X' is present",
		"VERIFY that 'X'",
		"VERIFY 'X' button",
		"VERIFY that \"X\" is NOT present.",
		"VERIFY that 'X' is present # a comment",
		"verify that 'X' is present!",
		"VERIFY that 'It's Only the Himalayas' is present",
		"VERIFY that '{title}' is present",
		"VERIFY that 'does not exist' is present",
		"VERIFY that the 'Save' button is enabled",
		"VERIFY that the button 'Save' is enabled",
		"VERIFY that text 'X' is present",
		"VERIFY that 'Pro' plan is selected",
		"VERIFY that 'Express' radio is checked",
		"VERIFY that 'Радіо' перемикач is checked",
		"VERIFY that 'Terms' check-box is NOT checked",
		"VERIFY that 'X' is present on the page",
		"VERIFY that 'X' is present NEAR 'Y'",
		"VERIFY that 'X' is present INSIDE 'Y'",
		"VERIFY that 'X' is checked NEAR 'Y' ON HEADER",
		"VERIFY that 'X' is checked INSIDE 'Orders' section",
		"VERIFY that 'X' is checked INSIDE 'Orders' row with 'Y'",
		"VERIFY that 'X' NEAR 'Y' is checked",
		"VERIFY SOFTLY 'X' is hidden",
		"VERIFY SOFTLY that 'X' is NOT present",
		"VERIFY that the page is 'Login'",
		"VERIFY that the page is NOT 'Login'",
		"VERIFY that the Email field has text 'x'",
		"VERIFY Email has value \"a@b.com\"",
		"VERIFY 'Email' field has value 'x' NEAR 'Billing'",
		"VERIFY VISUAL the 'Logo' element",
	} {
		if _, err := Parse(strings.NewReader("STEP 1: Look\n    " + line + "\n")); err != nil {
			t.Errorf("%s: %v", line, err)
		}
	}
}

// NEAR, ON and INSIDE are read after 'present' as after a state, and before
// IS too. They were read for a state alone, and 'X' is present INSIDE 'Orders'
// was looked for on the whole page.
func TestVerify_PresentTakesQualifiers(t *testing.T) {
	for line, want := range map[string]Command{
		"VERIFY that 'X' is present NEAR 'Y'":                          {NearAnchor: "Y"},
		"VERIFY that 'X' is NOT present NEAR 'Y'.":                     {NearAnchor: "Y"},
		"VERIFY that 'X' NEAR 'Y' is present":                          {NearAnchor: "Y"},
		"VERIFY that 'X' is present ON HEADER":                         {OnRegion: "header"},
		"VERIFY that 'X' ON HEADER is present":                         {OnRegion: "header"},
		"VERIFY that 'X' is present ON 'footer'":                       {OnRegion: "footer"},
		"VERIFY SOFTLY that 'X' is present INSIDE 'Y' dialog":          {InsideContainer: "Y", InsideKind: "dialog"},
		"VERIFY that 'X' is present INSIDE 'Y' row with 'Z'.":          {InsideContainer: "Y", InsideRowText: "Z"},
		"VERIFY that 'X' INSIDE 'Y' row with 'Z' is present":           {InsideContainer: "Y", InsideRowText: "Z"},
		"VERIFY that 'X' is present INSIDE 'Y' NEAR 'Z' ON FOOTER":     {InsideContainer: "Y", NearAnchor: "Z", OnRegion: "footer"},
		"VERIFY that 'X is present NEAR me' is present on the page":    {},
		"VERIFY that 'X' is present on the page INSIDE 'Y'":            {InsideContainer: "Y"},
		"VERIFY that 'Sale is on now' is checked INSIDE 'Y' ON HEADER": {InsideContainer: "Y", OnRegion: "header"},
	} {
		h, err := Parse(strings.NewReader(line + "\n"))
		if err != nil {
			t.Errorf("%s: %v", line, err)
			continue
		}
		c := h.Commands[0]
		got := Command{NearAnchor: c.NearAnchor, OnRegion: c.OnRegion, InsideContainer: c.InsideContainer, InsideKind: c.InsideKind, InsideRowText: c.InsideRowText}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", line, got, want)
		}
	}
	for _, line := range []string{
		"VERIFY that 'X' is present ON 'sidebar'",
		"VERIFY that 'X' is NOT present on the header",
		"VERIFY SOFTLY that 'X' is present ON main NEAR 'Y'",
	} {
		if _, err := Parse(strings.NewReader(line + "\n")); err == nil || !strings.Contains(err.Error(), "ON HEADER and ON FOOTER") {
			t.Errorf("%s: %v, want an error naming the regions", line, err)
		}
	}
	for _, line := range []string{
		"VERIFY that 'X' is present NEAR ''",
		"VERIFY that 'X' is NOT present INSIDE \"\"",
		"VERIFY that 'X' is present INSIDE 'Y' row with ''",
	} {
		if _, err := Parse(strings.NewReader(line + "\n")); err == nil || !strings.Contains(err.Error(), "names nothing to look by") {
			t.Errorf("%s: %v, want an error for the empty label", line, err)
		}
	}
}
