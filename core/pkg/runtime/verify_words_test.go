package runtime

import (
	"testing"

	"github.com/alexbeatnik/manul-browser/core/pkg/dom"
)

// VERIFY that 'Cart: 1' is present passed on a page that said "Cart: 10":
// the page text was searched as a string, numbers and all. A number in the
// target now stands alone.
func TestVerify_ANumberStandsAlone(t *testing.T) {
	page := &MockPage{Elements: []dom.ElementSnapshot{
		regEl(1, "span", "Cart: 10"),
		regEl(2, "p", "21 items"),
	}}
	for _, c := range []struct {
		step string
		pass bool
	}{
		{"VERIFY that 'Cart: 1' is present", false},
		{"VERIFY that 'Cart: 1' is NOT present", true},
		{"VERIFY that 'Cart: 10' is present", true},
		{"VERIFY that '1 items' is NOT present", true},
		{"VERIFY that '21 items' is present", true},
	} {
		_, err := runSource(t, page, c.step+"\n")
		if (err == nil) != c.pass {
			t.Errorf("%s: err = %v, want pass=%v", c.step, err, c.pass)
		}
	}
}

// VERIFY finds text where a word begins. It was a substring search, and on
// gryf's lesson list 'Рок' was present in «Уроки», so VERIFY that 'Рок' is
// NOT present failed. Where innerText glued two elements' text the probe
// marks the second one's start, and that is a word start too.
func TestPageShows(t *testing.T) {
	page := foldSpace(" deep button" + glueMark + "inner clicked · cart: 10 · 21 items · ціна: 1 299 ₴ · workshop · уроки гри · 我的购物车 · (beta)release ")
	for target, want := range map[string]bool{
		"inner clicked":     true, // two elements, nothing between them in innerText
		"buttoninner":       true, // the glue is not a space
		"deep button inner": false,
		"cart: 1":           false,
		"cart: 10":          true,
		"1 items":           false,
		"21 items":          true,
		"1 299 ₴":           true,
		"shop":              false, // inside a word
		"work":              true,  // a match may end inside one
		"рок":               false,
		"уроки":             true,
		"Уроки гри":         true,
		"роки":              false,
		"购物车":               true, // Han has no word starts: any character begins one
		"release":           true, // after ')'
		"":                  true,
	} {
		if got := pageShows(page, target); got != want {
			t.Errorf("pageShows(%q) = %v, want %v", target, got, want)
		}
	}
}

// '0:00 / 35:00' was not on a page that showed it beside a '+10': the glued
// page text reads "+100:00 / 35:00", and only a word looked at the mark.
func TestPageShows_GluedNumbers(t *testing.T) {
	page := foldSpace(" +10" + glueMark + "0:00 / 35:00 +30" + glueMark + "8 cats · cart: 100 ")
	for target, want := range map[string]bool{
		"0:00 / 35:00": true,
		"+10":          true,
		"+30":          true,
		"8 cats":       true,
		"5:00":         false,
		"cart: 10":     false,
	} {
		if got := pageShows(page, target); got != want {
			t.Errorf("pageShows(%q) = %v, want %v", target, got, want)
		}
	}
}
