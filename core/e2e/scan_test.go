//go:build e2e

package e2e

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// manul scan drafts steps for what a person can reach and read. The draft
// scan, unlike --full, kept the page under an open window, which is inert,
// and text drawn at font-size 0: a colour swatch became "Click the 'hex'
// link".
func TestCLI_ScanDraftsOnlyWhatAPersonCanReach(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	names, _ := browsers()
	if !slices.Contains(names, "chromium") {
		t.Skip("the scan launches Chrome")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	draft := filepath.Join(t.TempDir(), "draft.hunt")
	out, err := exec.CommandContext(ctx, binary, "scan", o.site+"/scan.html", "--headless", "--output", draft).CombinedOutput()
	if err != nil {
		t.Fatalf("manul scan: %v\n%s", err, out)
	}
	raw, err := os.ReadFile(draft)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "'Accept cookies'") || !strings.Contains(text, "'Silver'") {
		t.Errorf("the window's own controls are not in the draft:\n%s", text)
	}
	for _, unseen := range []string{"Behind the window", "Open cart", "hex"} {
		if strings.Contains(text, unseen) {
			t.Errorf("%q is in the draft:\n%s", unseen, text)
		}
	}
}

// What a web component draws is drafted too: only a control's own shadow root
// was looked into, and an <order-form>'s fields were missing.
func TestCLI_ScanDraftsAComponentsControls(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	names, _ := browsers()
	if !slices.Contains(names, "chromium") {
		t.Skip("the scan launches Chrome")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "scan", o.site+"/shadow_form.html", "--headless",
		"--output", filepath.Join(t.TempDir(), "draft.hunt")).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "'Colour'") {
		t.Errorf("no 'Colour' dropdown in the draft: %v\n%s", err, out)
	}
}
