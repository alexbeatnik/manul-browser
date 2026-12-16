//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alexbeatnik/manul-browser/core/pkg/browser"
)

// manul read-text is the MCP tool read_text under the CLI: the visible text of
// the page an agent drives, or of one CSS region of it. The CLI had it only as
// read --selector, which needed a selector, and someone who knew read_text
// looked for it there and did not find it (found testing Freetter).
func TestCLI_ReadTextIsTheMCPToolsReadText(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	names, required := browsers()
	if !slices.Contains(names, "chromium") {
		t.Skip("the agent commands attach over CDP")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	chrome, err := browser.LaunchChrome(ctx, browser.LaunchOptions{Headless: true})
	if err != nil {
		if !required && strings.Contains(err.Error(), "not found") {
			t.Skipf("chrome is not installed: %v", err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = chrome.Close() })

	manul := func(args ...string) []byte {
		t.Helper()
		out, err := exec.CommandContext(ctx, binary, append(args, "--cdp", chrome.Endpoint())...).Output()
		if err != nil {
			t.Fatalf("manul %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return out
	}
	manul("run-step", "NAVIGATE to "+o.site+"/extract.html")

	var page, region struct {
		Text     string `json:"text"`
		Selector string `json:"selector"`
	}
	if err := json.Unmarshal(manul("read-text"), &page); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page.Text, "Order summary") || !strings.Contains(page.Text, "Shipped") || page.Selector != "" {
		t.Errorf("read-text: %+v", page)
	}
	if err := json.Unmarshal(manul("read-text", "h1", "--max-chars", "5"), &region); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(region.Text, "Order") || !strings.Contains(region.Text, "chars truncated") || region.Selector != "h1" {
		t.Errorf("read-text h1: %+v", region)
	}

	// Text nobody sees is not read, as VERIFY does not see it: a faded "in"
	// was taken out of "login" wherever it stood first, and text at
	// font-size 0 was read.
	manul("run-step", "NAVIGATE to "+o.site+"/hidden_words.html")
	var hidden struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(manul("read-text"), &hidden); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(hidden.Text, "Please login to continue") || !strings.Contains(hidden.Text, "The checkout is open") ||
		strings.Contains(strings.ReplaceAll(hidden.Text, "checkout", ""), "out") {
		t.Errorf("read-text of hidden words: %q", hidden.Text)
	}
}
