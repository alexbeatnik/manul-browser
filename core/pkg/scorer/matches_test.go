package scorer

import (
	"testing"

	"github.com/alexbeatnik/manul-browser/core/pkg/dom"
)

// Word overlap drops one-letter words, digits among them, so 'Under 4
// minutes' matched "Under 3 minutes" completely and YouTube's filter for a
// different duration was clicked.
func TestMatchesQuery_NumbersMustAgree(t *testing.T) {
	el := func(text string) *dom.ElementSnapshot {
		e := &dom.ElementSnapshot{Tag: "a", VisibleText: text, IsVisible: true}
		e.Normalize()
		return e
	}
	cases := []struct {
		query, text string
		want        bool
	}{
		{"Under 4 minutes", "Under 3 minutes", false},
		{"Under 3 minutes", "Under 3 minutes", true},
		{"Page 1", "Page 10", false},
		{"Page 1", "Page 1 of 10", true},
		{"$24.50", "Total: $24.50", true},
		{"Add to cart", "Add to cart (2)", true},
		{"Under 4 minutes", "Under 3 minutes 3 - 20 minutes Over 20 minutes 4K 360° VR180", false},
		{"button2", "button2", true},
	}
	for _, c := range cases {
		if got := MatchesQuery(c.query, el(c.text)); got != c.want {
			t.Errorf("MatchesQuery(%q, %q) = %v, want %v", c.query, c.text, got, c.want)
		}
	}
}

func TestRank_NumberDecidesBetweenNearTwins(t *testing.T) {
	three := dom.ElementSnapshot{ID: 1, Tag: "a", VisibleText: "Under 3 minutes", IsVisible: true, XPath: "/a[1]"}
	four := dom.ElementSnapshot{ID: 2, Tag: "a", VisibleText: "Under 4 minutes", IsVisible: true, XPath: "/a[2]"}
	three.Normalize()
	four.Normalize()
	ranked := Rank("Under 4 minutes", "link", "clickable", []dom.ElementSnapshot{three, four}, 2, nil)
	if len(ranked) == 0 || ranked[0].Element.ID != 2 {
		t.Fatalf("winner = %+v, want 'Under 4 minutes'", ranked)
	}
}

// "button" names a kind of control, not a particular one. 'Cross button'
// overlapped 'Host button' by exactly that word, and the host's button was
// clicked for one in a frame the engine does not enter.
func TestMatchesQuery_RoleWordAloneIsNotAMatch(t *testing.T) {
	el := func(tag, text string) *dom.ElementSnapshot {
		e := &dom.ElementSnapshot{Tag: tag, VisibleText: text, IsVisible: true}
		e.Normalize()
		return e
	}
	cases := []struct {
		query, tag, text string
		want             bool
	}{
		{"Cross button", "button", "Host button", false},
		{"Cross button", "button", "Cross button", true},
		{"Cross button", "button", "Cross", true},
		{"Help link", "a", "Privacy link", false},
		{"Help link", "a", "Help", true},
		{"button", "button", "Host button", true},
		{"CPU of Chrome", "td", "Chrome CPU", true},
	}
	for _, c := range cases {
		if got := MatchesQuery(c.query, el(c.tag, c.text)); got != c.want {
			t.Errorf("MatchesQuery(%q, %q) = %v, want %v", c.query, c.text, got, c.want)
		}
	}
}

// A caption in a <p> spans the viewport. Measured from its middle, the field
// right under it was 600px away and scored no proximity at all.
func TestScoreNear_WideAnchorIsMeasuredFromItsNearestPoint(t *testing.T) {
	caption := &AnchorContext{
		Rect:  dom.Rect{Left: 8, Top: 16, Width: 1350, Height: 18},
		XPath: "/html[1]/body[1]/p[1]",
	}
	field := &dom.ElementSnapshot{Tag: "input", XPath: "/html[1]/body[1]/input[1]",
		Rect: dom.Rect{Left: 8, Top: 50, Width: 153, Height: 21}}
	far := &dom.ElementSnapshot{Tag: "input", XPath: "/html[1]/body[1]/input[2]",
		Rect: dom.Rect{Left: 8, Top: 450, Width: 153, Height: 21}}
	near, away := scoreNear(field, caption), scoreNear(far, caption)
	if near < 0.5 {
		t.Errorf("field under the caption: proximity %.2f, want >= 0.5", near)
	}
	if away >= near {
		t.Errorf("field 400px further down scored %.2f, not below %.2f", away, near)
	}
}

// Half the words was a match: 'Add to cart' shares only "cart" with the
// paragraph "Cart: 0", and with the products not loaded yet CLICK clicked the
// paragraph and passed. More than half is the bar, as it was for labels.
func TestMatchesQuery_HalfTheWordsIsNotAMatch(t *testing.T) {
	el := func(text string) *dom.ElementSnapshot {
		e := &dom.ElementSnapshot{Tag: "p", VisibleText: text, IsVisible: true}
		e.Normalize()
		return e
	}
	cases := []struct {
		query, text string
		want        bool
	}{
		{"Add to cart", "Cart: 0", false},
		{"Add to cart", "Add to cart", true},
		{"Submit your application today", "Submit your application", true},
		{"Submit your application today", "Submit", false},
		{"CPU of Chrome", "Chrome CPU 7.4%", true},
	}
	for _, c := range cases {
		if got := MatchesQuery(c.query, el(c.text)); got != c.want {
			t.Errorf("MatchesQuery(%q, %q) = %v, want %v", c.query, c.text, got, c.want)
		}
	}
}

// Krok's page: the heading, and a card that is one big link whose own heading
// says the same. Both are exact matches and neither is an <a>; the page's
// heading came first in the document and got the click.
func TestRank_WhatIsInAControlComesBeforeAHeadingWithTheSameWords(t *testing.T) {
	el := func(id int, tag, within, xpath, text string) dom.ElementSnapshot {
		e := dom.ElementSnapshot{ID: id, Tag: tag, Within: within, XPath: xpath, VisibleText: text, IsVisible: true,
			IsPlainText: within == "" && tag == "h1"}
		e.Normalize()
		return e
	}
	page := []dom.ElementSnapshot{
		el(1, "h1", "", "/html[1]/body[1]/h1[1]", "Перший тест"),
		el(2, "div", "", "/html[1]/body[1]/div[1]", "Перший тест"),
		el(3, "b", "button", "/html[1]/body[1]/button[1]/b[1]", "Перший тест"),
		el(4, "h3", "link", "/html[1]/body[1]/a[1]/h3[1]", "Перший тест"),
	}
	for _, c := range []struct {
		hint, mode string
		want       int
	}{
		{"link", "clickable", 4},
		{"button", "clickable", 3},
		{"", "clickable", 3},
		{"", "hover", 3},
		// A step that only reads takes the first, as it did.
		{"", "none", 1},
	} {
		if got := Rank("Перший тест", c.hint, c.mode, page, 5, nil)[0].Element.ID; got != c.want {
			t.Errorf("hint %q, mode %q: element %d came first, want %d", c.hint, c.mode, got, c.want)
		}
	}

	// A button that says more than the form's title, and the title alone.
	form := []dom.ElementSnapshot{
		el(1, "h1", "", "/html[1]/body[1]/h1[1]", "Sign in"),
		el(2, "button", "button", "/html[1]/body[1]/button[1]", "Sign in →"),
	}
	if got := Rank("Sign in", "button", "clickable", form, 5, nil)[0].Element.ID; got != 2 {
		t.Errorf("the form's title came before its button")
	}
	if got := Rank("Sign in", "button", "clickable", form[:1], 5, nil)[0].Explain.Score.Total; got < 0.15 {
		t.Errorf("a title alone scored %.3f; it is still the only match there is", got)
	}
}

// Gryf's report: 'вісімки Нерівні' scored on "Ритм Нерівні вісімки" exactly
// what 'Нерівні вісімки', a part of the name as written, scored. The three
// ways to carry the words rank in this order, in a text and in a label.
func TestRank_APhraseComesBeforeItsWordsElsewhere(t *testing.T) {
	texts := []string{"Order change log", "Change the whole order", "Change order now"}
	for _, signal := range []string{"text", "label"} {
		var page []dom.ElementSnapshot
		for i, s := range texts {
			e := dom.ElementSnapshot{ID: i, Tag: "button", IsVisible: true}
			if signal == "text" {
				e.VisibleText = s
			} else {
				e.Tag, e.InputType, e.LabelText = "input", "text", s
			}
			e.Normalize()
			page = append(page, e)
		}
		ranked := Rank("Change order", "", "none", page, 3, nil)
		for i, want := range []int{2, 1, 0} {
			if ranked[i].Element.ID != want {
				t.Errorf("%s: place %d is %q, want %q", signal, i+1, texts[ranked[i].Element.ID], texts[want])
			}
			if i > 0 && ranked[i].Explain.Score.RawScore >= ranked[i-1].Explain.Score.RawScore {
				t.Errorf("%s: %q scores no less than the one above it", signal, texts[ranked[i].Element.ID])
			}
		}
	}
}

func TestReordered(t *testing.T) {
	for _, c := range []struct {
		query, text string
		want        bool
	}{
		{"вісімки Нерівні", "Ритм Нерівні вісімки", true},
		{"CPU of Chrome", "Chrome CPU 7.4%", true},
		{"Нерівні вісімки", "Ритм Нерівні вісімки", false},
		{"На півтону", "Підтяжка На півтону", false},
		// Words left out or put between are not another order.
		{"Save changes", "Save all changes", false},
		{"Submit your application today", "Submit your application", false},
		// A word said twice in the query and once on the page.
		{"Мелодія з трьох нот Мелодія", "Мелодія з трьох нот", false},
		// Kinds of control are not part of the name.
		{"Help link", "Help", false},
		{"Delete", "Save", false},
	} {
		e := &dom.ElementSnapshot{Tag: "a", VisibleText: c.text, IsVisible: true}
		e.Normalize()
		if got := Reordered(c.query, e); got != c.want {
			t.Errorf("Reordered(%q, %q) = %v, want %v", c.query, c.text, got, c.want)
		}
	}
	// One signal that has the words as asked is enough.
	e := &dom.ElementSnapshot{Tag: "a", VisibleText: "Chrome CPU", AriaLabel: "CPU of Chrome", IsVisible: true}
	e.Normalize()
	if Reordered("CPU of Chrome", e) {
		t.Error("the aria-label has the words in the order asked for")
	}
}
