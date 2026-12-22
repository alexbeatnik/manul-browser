package scan

import (
	"strings"
	"testing"
)

func TestIsUseful(t *testing.T) {
	if isUseful("", "button") {
		t.Fatal("empty identifier should be skipped")
	}
	if isUseful("click", "button") {
		t.Fatal("'click' should be skipped")
	}
	if isUseful("https://example.com", "link") {
		t.Fatal("URL identifier should be skipped")
	}
	if !isUseful("Login", "button") {
		t.Fatal("'Login' should be useful")
	}
	if isUseful("×", "button") {
		t.Fatal("'×' should be skipped")
	}
	if isUseful("menu", "button") {
		t.Fatal("'menu' should be skipped")
	}
	if isUseful("go", "link") {
		t.Fatal("'go' should be skipped")
	}
	if isUseful("   ", "button") {
		t.Fatal("whitespace-only should be skipped")
	}
	if !isUseful("Add to Cart", "button") {
		t.Fatal("'Add to Cart' should be useful")
	}
}

func TestMapToStep(t *testing.T) {
	if !strings.Contains(mapToStep("input", "Email"), "Fill") {
		t.Fatal("input should map to Fill")
	}
	if !strings.Contains(mapToStep("select", "Country"), "Select") {
		t.Fatal("select should map to Select")
	}
	if !strings.Contains(mapToStep("link", "Home"), "link") {
		t.Fatal("link should map to Click link")
	}
	if !strings.Contains(mapToStep("button", "Submit"), "button") {
		t.Fatal("button should map to Click button")
	}
	if !strings.Contains(mapToStep("checkbox", "Agree"), "Check") {
		t.Fatal("checkbox should map to Check")
	}
	if !strings.Contains(mapToStep("radio", "Option A"), "radio button") {
		t.Fatal("radio should map to radio button")
	}
}

func TestBuildHunt(t *testing.T) {
	url := "https://example.com"
	els := []Element{
		{Type: "button", Identifier: "Login"},
		{Type: "input", Identifier: "Email"},
		{Type: "button", Identifier: "Login"}, // duplicate
	}
	hunt := BuildHunt(url, els)
	if !strings.Contains(hunt, "NAVIGATE to https://example.com") {
		t.Fatal("missing NAVIGATE step")
	}
	c := strings.Count(hunt, "STEP")
	if c != 4 { // 1 navigate + 1 wait + 2 actions
		t.Fatalf("expected 4 STEP lines, got %d", c)
	}
}

func TestBuildHunt_NoElements(t *testing.T) {
	hunt := BuildHunt("https://empty.com", nil)
	if !strings.Contains(hunt, "NAVIGATE to https://empty.com") {
		t.Fatal("missing NAVIGATE")
	}
	if !strings.Contains(hunt, "WAIT 2") {
		t.Fatal("missing WAIT step")
	}
	if !strings.Contains(hunt, "DONE.") {
		t.Fatal("missing DONE")
	}
	// navigate + wait + done = 2 STEP mentions (STEP 1 and STEP 2)
	c := strings.Count(hunt, "STEP")
	if c != 2 {
		t.Fatalf("expected 2 STEP lines for empty elements, got %d", c)
	}
}

func TestBuildHunt_SkipsUseless(t *testing.T) {
	els := []Element{
		{Type: "button", Identifier: "Login"},
		{Type: "button", Identifier: "click"}, // skipped
		{Type: "button", Identifier: ""},      // skipped
	}
	hunt := BuildHunt("https://example.com", els)
	// Only Login should appear as an action
	actionCount := strings.Count(hunt, "Click the 'Login' button")
	if actionCount != 1 {
		t.Fatalf("expected 1 Login action, got %d", actionCount)
	}
}

func TestBuildHunt_SkipsUrlIdentifiers(t *testing.T) {
	els := []Element{
		{Type: "link", Identifier: "https://evil.com"}, // skipped
		{Type: "link", Identifier: "Home"},             // kept
	}
	hunt := BuildHunt("https://example.com", els)
	if strings.Contains(hunt, "evil.com") {
		t.Fatal("should skip URL identifiers")
	}
	if !strings.Contains(hunt, "Click the 'Home' link") {
		t.Fatal("should include non-URL identifiers")
	}
}

func TestBuildHunt_SkipsDuplicates(t *testing.T) {
	els := []Element{
		{Type: "button", Identifier: "Buy Now"},
		{Type: "button", Identifier: "Buy Now"},
		{Type: "button", Identifier: "Buy Now"},
	}
	hunt := BuildHunt("https://example.com", els)
	c := strings.Count(hunt, "Buy Now")
	if c != 1 {
		t.Fatalf("expected 1 'Buy Now' after dedup, got %d", c)
	}
}

func TestBuildHunt_AllTypes(t *testing.T) {
	els := []Element{
		{Type: "input", Identifier: "Username"},
		{Type: "select", Identifier: "Country"},
		{Type: "checkbox", Identifier: "Agree"},
		{Type: "radio", Identifier: "Male"},
		{Type: "link", Identifier: "Home"},
		{Type: "button", Identifier: "Next"},
	}
	hunt := BuildHunt("https://example.com", els)
	checks := []string{
		"Fill 'Username'",
		"Select 'Option' from the 'Country' dropdown",
		"Check the checkbox for 'Agree'",
		"Click the radio button for 'Male'",
		"Click the 'Home' link",
		"Click the 'Next' button",
	}
	for _, check := range checks {
		if !strings.Contains(hunt, check) {
			t.Fatalf("missing action: %s", check)
		}
	}
}

func TestBuildHunt_LongLabelsSkipped(t *testing.T) {
	longLabel := strings.Repeat("a", 100)
	els := []Element{
		{Type: "button", Identifier: longLabel},
	}
	hunt := BuildHunt("https://example.com", els)
	if strings.Contains(hunt, longLabel) {
		t.Fatal("labels > 80 chars should be skipped")
	}
}

// ── Full-page scan tests ──────────────────────────────────────────────────────

func TestBuildHuntFull_Basic(t *testing.T) {
	groups := map[string][]FullElement{
		"Form: Login": {
			{Role: "textbox", Label: "Email", Locator: "#email", Tag: "input", Editable: true},
			{Role: "button", Label: "Sign In", Locator: "text=Sign In", Tag: "button", Editable: false},
		},
		"Page": {
			{Role: "link", Label: "Forgot password", Locator: "text=Forgot password", Tag: "a"},
		},
	}
	hunt := BuildHuntFull("https://example.com", groups)
	if !strings.Contains(hunt, "NAVIGATE to https://example.com") {
		t.Fatal("missing NAVIGATE step")
	}
	if !strings.Contains(hunt, "WAIT 2") {
		t.Fatal("missing WAIT step")
	}
	if !strings.Contains(hunt, "DONE.") {
		t.Fatal("missing DONE")
	}
	if !strings.Contains(hunt, "Fill 'Email'") {
		t.Fatal("missing Email fill step")
	}
	if !strings.Contains(hunt, "Click the 'Sign In' button") {
		t.Fatal("missing Sign In button step")
	}
	if !strings.Contains(hunt, "Click the 'Forgot password' link") {
		t.Fatal("missing Forgot password link step")
	}
	if !strings.Contains(hunt, "# ── Form: Login ──") {
		t.Fatal("missing group comment for Form: Login")
	}
}

func TestBuildHuntFull_PageGroupFirst(t *testing.T) {
	groups := map[string][]FullElement{
		"Nav": {
			{Role: "link", Label: "Home", Locator: "text=Home", Tag: "a"},
		},
		"Page": {
			{Role: "button", Label: "Subscribe", Locator: "text=Subscribe", Tag: "button"},
		},
	}
	hunt := BuildHuntFull("https://example.com", groups)
	pageIdx := strings.Index(hunt, "# ── Page ──")
	navIdx := strings.Index(hunt, "# ── Nav ──")
	if pageIdx == -1 || navIdx == -1 {
		t.Fatal("missing group headers")
	}
	if pageIdx > navIdx {
		t.Fatal("Page group should come before Nav group")
	}
}

func TestBuildHuntFull_SkipsUseless(t *testing.T) {
	groups := map[string][]FullElement{
		"Page": {
			{Role: "button", Label: "click", Tag: "button"},
			{Role: "button", Label: "Submit Form", Tag: "button"},
			{Role: "link", Label: "", Tag: "a"},
		},
	}
	hunt := BuildHuntFull("https://example.com", groups)
	if strings.Contains(hunt, "'click'") {
		t.Fatal("'click' label should be skipped")
	}
	if !strings.Contains(hunt, "Submit Form") {
		t.Fatal("'Submit Form' should appear")
	}
}

func TestBuildHuntFull_SkipsDuplicates(t *testing.T) {
	groups := map[string][]FullElement{
		"Page": {
			{Role: "button", Label: "Buy Now", Tag: "button"},
			{Role: "button", Label: "Buy Now", Tag: "button"},
		},
		"Form: Cart": {
			{Role: "button", Label: "Buy Now", Tag: "button"},
		},
	}
	hunt := BuildHuntFull("https://example.com", groups)
	c := strings.Count(hunt, "Buy Now")
	if c != 1 {
		t.Fatalf("expected 1 'Buy Now' after cross-group dedup, got %d", c)
	}
}

func TestBuildHuntFull_ShadowGroupAnnotated(t *testing.T) {
	groups := map[string][]FullElement{
		"Page [shadow]": {
			{Role: "button", Label: "Dark Mode", Tag: "button"},
		},
	}
	hunt := BuildHuntFull("https://example.com", groups)
	if !strings.Contains(hunt, "# ── Page [shadow] ──") {
		t.Fatal("shadow group should appear with [shadow] annotation")
	}
	if !strings.Contains(hunt, "Dark Mode") {
		t.Fatal("shadow DOM element should be included in hunt")
	}
}

func TestBuildHuntFull_NoElements(t *testing.T) {
	hunt := BuildHuntFull("https://empty.com", nil)
	if !strings.Contains(hunt, "NAVIGATE to https://empty.com") {
		t.Fatal("missing NAVIGATE")
	}
	if !strings.Contains(hunt, "DONE.") {
		t.Fatal("missing DONE")
	}
}

// A scan whose answer does not decode is an error. Both scans dropped the
// decoding error and returned nothing found, with no error, as if the page had
// no controls.
func TestDecodeScan_AnAnswerThatDoesNotDecodeIsAnError(t *testing.T) {
	var groups map[string][]FullElement
	if err := decodeScan([]byte(`{"Page": [{"label": "Buy", "role": "button"}]}`), &groups); err != nil || len(groups["Page"]) != 1 {
		t.Errorf("JSON: %v %v", groups, err)
	}
	groups = nil
	if err := decodeScan([]byte(`"{\"Page\": [{\"label\": \"Buy\"}]}"`), &groups); err != nil || len(groups["Page"]) != 1 {
		t.Errorf("JSON in a string: %v %v", groups, err)
	}
	for _, bad := range []string{`{"Page": [`, `"{\"Page\": [}"`, `[1, 2]`} {
		var g map[string][]FullElement
		if err := decodeScan([]byte(bad), &g); err == nil {
			t.Errorf("%s decoded to %v with no error", bad, g)
		}
	}
}

// A draft's label is read back as it is on the page, and is measured in
// characters: 45 Cyrillic ones are 90 bytes, and the control was left out.
func TestBuildHunt_LabelsAreQuotedAndMeasuredInCharacters(t *testing.T) {
	long := strings.Repeat("п", 45)
	out := BuildHunt("http://localhost/", []Element{{Type: "button", Identifier: "The users' list"}, {Type: "link", Identifier: long}})
	for _, want := range []string{`Click the "The users' list" button`, "Click the '" + long + "' link"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is not in:\n%s", want, out)
		}
	}
}
