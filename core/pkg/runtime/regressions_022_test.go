package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexbeatnik/manul-browser/core/pkg/dom"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/pages"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

// Regressions found testing a guitar app (gryf) on 0.2.1. Each test here
// fails on 0.2.1.

// <label><span>Навушники</span><select>: the span carries the label's name
// too and ranked above the list, and the search for a field beside a
// caption, which tries text fields first, read the only text field on the
// page — 'Нота', "A3".
func TestVerifyField_AFieldTheTargetNamesComesBeforeOneBesideACaption(t *testing.T) {
	label := regEl(1, "label", "Навушники Як у системі M-Track Solo")
	label.LabelText = "Навушники"
	caption := regEl(2, "span", "Навушники")
	caption.LabelText = "Навушники"
	list := regEl(3, "select", "Як у системі M-Track Solo")
	list.LabelText = "Навушники"
	list.Value = "m"
	note := regEl(4, "input", "")
	note.InputType = "text"
	note.AriaLabel = "Нота"
	note.Value = "A3"
	page := &MockPage{Elements: []dom.ElementSnapshot{label, caption, list, note}}

	if _, err := runSource(t, page, "VERIFY 'Навушники' field has value 'm'\n"); err != nil {
		t.Error(err)
	}
}

// Two fields with one name, told apart by NEAR as FILL tells them apart.
// The value took the qualifier — expected "a@b.com' NEAR 'Billing" — and the
// field read was whichever Email ranked first.
func TestVerifyField_NearPicksTheField(t *testing.T) {
	shipping := regEl(1, "h2", "Shipping")
	shipEmail := regEl(2, "input", "")
	shipEmail.InputType = "email"
	shipEmail.LabelText = "Email"
	shipEmail.Value = "ship@b.com"
	billing := regEl(5, "h2", "Billing")
	billEmail := regEl(6, "input", "")
	billEmail.InputType = "email"
	billEmail.LabelText = "Email"
	billEmail.Value = "bill@b.com"
	page := &MockPage{Elements: []dom.ElementSnapshot{shipping, shipEmail, billing, billEmail}}

	if _, err := runSource(t, page, "VERIFY 'Email' field has value 'bill@b.com' NEAR 'Billing'\n"); err != nil {
		t.Error(err)
	}
	if _, err := runSource(t, page, "VERIFY 'Email' field has value 'ship@b.com' NEAR 'Shipping'\n"); err != nil {
		t.Error(err)
	}
	if _, err := runSource(t, page, "VERIFY 'Email' field has value 'bill@b.com' NEAR 'Nowhere'\n"); err == nil || !strings.Contains(err.Error(), "near anchor not found") {
		t.Errorf("a missing anchor: %v", err)
	}
}

// gryf keeps its screens after the '#' of gryf://app. NAVIGATE to a page
// file's {site}/#/sound went nowhere from gryf://, and a page whose @url
// manul cannot read was said to be renamed by a JSON fragment in a pages/
// that had none.
func TestNavigate_ARouteOnASiteOfItsOwnScheme(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "home.hunt"), []byte("@page: Уроки\n@url: {site}/#/\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "sound.hunt"), []byte("@page: Звук\n@url: {site}/#/sound\n@expect: 'Моя гітара'\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "stats.hunt"), []byte("@page: Статистика\n@url: {app}/#/stats\n"), 0o644)
	run := func(page *MockPage, src string) error {
		hunt, err := dsl.Parse(strings.NewReader(src))
		if err != nil {
			t.Fatal(err)
		}
		rt := New(regConfig(), page, utils.NewLoggerTo(nopWriter{}, nil))
		rt.pages = pages.NewRegistry(dir)
		_, err = rt.RunHunt(context.Background(), hunt)
		return err
	}
	home := &MockPage{URL: "gryf://app/#/"}
	if err := run(home, "NAVIGATE to 'Звук'\n"); err != nil || home.LastNavigate != "gryf://app/#/sound" {
		t.Errorf("NAVIGATE to 'Звук': %v, went to %q", err, home.LastNavigate)
	}
	sound := &MockPage{URL: "gryf://app/#/sound", Elements: []dom.ElementSnapshot{regEl(1, "h2", "Моя гітара")}}
	if err := run(sound, "VERIFY that the page is 'Звук'\nVERIFY that the page is NOT 'Уроки'\n"); err != nil {
		t.Errorf("on the sound screen: %v", err)
	}
	err := run(&MockPage{URL: "gryf://app/#/"}, "NAVIGATE to 'Статистика'\n")
	if err == nil || !strings.Contains(err.Error(), `its @url "{app}/#/stats" is not an address`) {
		t.Errorf("NAVIGATE to 'Статистика': %v", err)
	}
}
