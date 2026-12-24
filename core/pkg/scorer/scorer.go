// Package scorer implements Manul Browser's deterministic multi-signal element scoring.
//
// The primary entry points are:
//   - Score(query, typeHint, mode, el, anchor) → explain.ScoreBreakdown
//   - Rank(query, typeHint, mode, elements, topN, anchor) → []RankedCandidate
//
// Scoring is pure, stateless, and deterministic: same inputs always produce the
// same output. No randomness, no LLM calls.
package scorer

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/alexbeatnik/manul-browser/core/pkg/dom"
	"github.com/alexbeatnik/manul-browser/core/pkg/explain"
)

// ── Public types ──────────────────────────────────────────────────────────────

// AnchorContext holds the resolved context for a NEAR qualifier.
// When non-nil, proximity and attribute-affinity signals are activated.
type AnchorContext struct {
	// Rect is the bounding box of the anchor element.
	Rect dom.Rect
	// XPath is the XPath of the anchor element (for DOM ancestry affinity).
	XPath string
	// FrameIndex is the frame the anchor belongs to.
	FrameIndex int
	// Words are the significant words extracted from the anchor's visible text,
	// used to match candidate attributes like id/class/data-qa.
	Words []string
}

// WeightsConfig holds the high-level signal category weights exposed for
// testing and observability. The internal scorer uses finer-grained per-signal
// weights, but these top-level values define the ordering invariant:
//
//	Cache > Semantic > Text > Attributes > Proximity
type WeightsConfig struct {
	// Cache is the weight for semantic cache and blind context reuse signals.
	Cache float64
	// Semantic is the weight for tag-semantics and role alignment signals.
	Semantic float64
	// Text is the combined weight for visible-text, aria-label, and label signals.
	Text float64
	// Attributes is the weight for HTML id, data-qa, data-testid, class-name,
	// and anchor-attribute-affinity signals.
	Attributes float64
	// Proximity is the weight for NEAR-qualifier spatial scoring.
	Proximity float64
}

// Weights is the package-level scoring weight configuration.
// Tests may read this to verify the calibrated ordering invariants hold:
//
//	Weights.Cache (2.00) > Weights.Semantic (0.60) > Weights.Text (0.45) > Weights.Attributes (0.25) > Weights.Proximity (0.10)
var Weights = WeightsConfig{
	Cache:      2.00,
	Semantic:   0.60,
	Text:       0.45,
	Attributes: 0.25,
	Proximity:  0.10,
}

// RankedCandidate is a scored element with its full explain breakdown.
type RankedCandidate struct {
	// Element is the DOM snapshot of this candidate.
	Element dom.ElementSnapshot
	// Explain holds the full scoring breakdown (scores, signals, rank, chosen).
	Explain explain.Candidate
}

// ── Primary API ───────────────────────────────────────────────────────────────

// Score computes the full scoring breakdown for a single element.
// query is the normalized lowercased target text from the DSL.
// typeHint is the element type keyword from the DSL (button, link, field, …).
// mode is the interaction mode: "clickable", "input", "checkbox", "select", "none".
// anchor is optional; when non-nil, proximity and attribute-affinity are scored.
func Score(query, typeHint, mode string, el *dom.ElementSnapshot, anchor *AnchorContext) explain.ScoreBreakdown {
	if el.IsDisabled {
		return explain.ScoreBreakdown{Total: 0.0, InteractabilityScore: 0.0}
	}

	q := norm(query)

	// ── Text signals ──────────────────────────────────────────────────────────
	exactText := scoreExactText(q, el)
	normText := scoreNormText(q, el)
	labelMatch := scoreLabel(q, el)
	placeholder := scorePlaceholder(q, el)
	aria := scoreAria(q, el)
	dataQA := scoreDataQA(q, el)
	htmlID := scoreID(q, el)

	// ── Structural signals ────────────────────────────────────────────────────
	tagSem := scoreTagSemantics(mode, el)
	typeHintScore := scoreTypeHint(typeHint, el)
	className := scoreClassName(q, el)

	// ── Visibility / interactability ─────────────────────────────────────────
	vis := 1.0
	if !el.IsVisible || el.IsHidden {
		vis = 0.1
	}
	interact := 1.0
	if el.IsDisabled {
		interact = 0.0
	}

	// ── Proximity (NEAR qualifier) ────────────────────────────────────────────
	proximity := 0.0
	anchorAttr := 0.0
	if anchor != nil {
		proximity = scoreNear(el, anchor)
		anchorAttr = scoreAnchorAttrAffinity(anchor, el)
	}

	// ── Category scores ──────────────────────────────────────────────────────
	// Text category: exactText, normText, label, placeholder, aria, dataQA
	textCat := exactText + normText + labelMatch + placeholder + aria + dataQA

	// Attributes category: htmlID, className, anchorAttr
	attrCat := htmlID + className + anchorAttr

	// Semantics category: tagSem, typeHint, modeSynergy, crossModePenalty
	semCat := tagSem + typeHintScore

	isPerfect := namedExactly(exactText, aria, dataQA, labelMatch, placeholder)
	tag := strings.ToLower(el.Tag)
	role := strings.ToLower(el.Role)
	isRealButton := tag == "button" || (tag == "input" && (el.InputType == "submit" || el.InputType == "button" || el.InputType == "image" || el.InputType == "reset")) || role == "button"
	isRealLink := tag == "a" || role == "link"
	isRealInput := (tag == "input" || tag == "textarea") && el.InputType != "submit" && el.InputType != "button" && el.InputType != "image" && el.InputType != "reset" && el.InputType != "radio" && el.InputType != "checkbox" || role == "textbox" || role == "searchbox" || role == "spinbutton" || role == "slider" || el.IsEditable
	isRealCheckbox := (tag == "input" && el.InputType == "checkbox") || role == "checkbox"
	isRealRadio := (tag == "input" && el.InputType == "radio") || role == "radio"

	if isPerfect {
		switch mode {
		case "clickable", "hover":
			if isRealButton || isRealLink || role == "menuitem" || role == "tab" || role == "switch" {
				semCat += 0.5
			}
		case "input":
			if isRealInput {
				semCat += 0.5
			}
		case "select":
			if tag == "select" || tag == "option" || role == "option" || role == "menuitem" || role == "combobox" || role == "button" || tag == "li" {
				semCat += 0.5
			}
		}
	}

	switch mode {
	case "select":
		if isRealCheckbox {
			semCat -= 1.0
		}
		if isRealRadio {
			semCat -= 1.0
		}
	case "input":
		if isRealCheckbox || isRealRadio {
			semCat -= 1.0
		}
	case "clickable":
		if isRealInput && !isRealButton && typeHint == "button" {
			semCat -= 1.0
		}
	}

	// Proximity category
	proxCat := proximity

	// Cache category (not yet implemented in Go; placeholder for parity)
	cacheCat := 0.0

	// ── Weighted total ────────────────────────────────────────────────────────
	penalty := vis * interact
	weightedSum := textCat*Weights.Text +
		attrCat*Weights.Attributes +
		semCat*Weights.Semantic +
		proxCat*Weights.Proximity +
		cacheCat*Weights.Cache

	rawPenalized := weightedSum * penalty
	total := clamp(rawPenalized, 0, 1)

	bd := explain.ScoreBreakdown{
		ExactTextMatch:       exactText,
		NormalizedTextMatch:  normText,
		LabelMatch:           labelMatch,
		PlaceholderMatch:     placeholder,
		AriaMatch:            aria,
		DataQAMatch:          dataQA,
		IDMatch:              htmlID,
		TagSemantics:         tagSem,
		TypeHintAlignment:    typeHintScore,
		VisibilityScore:      vis,
		InteractabilityScore: interact,
		ProximityScore:       proximity,
		RawScore:             rawPenalized,
		Total:                total,
	}
	return bd
}

// Rank scores all elements and returns up to topN candidates sorted by total
// score descending. The first element in the returned slice has Chosen=true.
// anchor is optional; pass nil when no NEAR qualifier is active.
func Rank(query, typeHint, mode string, elements []dom.ElementSnapshot, topN int, anchor *AnchorContext) []RankedCandidate {
	q := norm(query)

	type scored struct {
		elem dom.ElementSnapshot
		bd   explain.ScoreBreakdown
		idx  int // original DOM position for stable tie-breaking
	}

	all := make([]scored, 0, len(elements))
	for i := range elements {
		el := &elements[i]
		bd := Score(q, typeHint, mode, el, anchor)
		all = append(all, scored{elem: *el, bd: bd, idx: i})
	}

	// Sort: highest raw score first; DOM order as deterministic tie-breaker.
	// RawScore is unclamped so that small differences in proximity/semantics
	// are preserved even when Total confidence hits 1.0.
	//
	// On a tie what is in a link or a button comes first (controlRank), and
	// then a descendant beats its ancestor. A wrapper whose only content
	// is the target scores exactly what the target does, and DOM order alone
	// put the wrapper first: DRAG 'Card' took the column holding the card and
	// pressed the mouse on empty column. Descendants first, otherwise
	// document order, is post-order — a total order, so the sort stays sound.
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].bd.RawScore != all[j].bd.RawScore {
			return all[i].bd.RawScore > all[j].bd.RawScore
		}
		if a, b := controlRank(typeHint, mode, &all[i].elem), controlRank(typeHint, mode, &all[j].elem); a != b {
			return a > b
		}
		// Paths only nest within one document: every frame has an /html[1].
		if all[i].elem.FrameIndex == all[j].elem.FrameIndex {
			if IsXPathAncestor(all[j].elem.XPath, all[i].elem.XPath) {
				return true
			}
			if IsXPathAncestor(all[i].elem.XPath, all[j].elem.XPath) {
				return false
			}
		}
		return all[i].idx < all[j].idx // earlier in DOM wins on tie
	})

	if topN > 0 && len(all) > topN {
		all = all[:topN]
	}

	result := make([]RankedCandidate, 0, len(all))
	for rank, s := range all {
		sigs := buildSignals(s.bd)
		c := explain.Candidate{
			Rank:        rank + 1,
			XPath:       s.elem.XPath,
			Tag:         s.elem.Tag,
			Role:        s.elem.Role,
			VisibleText: s.elem.VisibleText,
			AriaLabel:   s.elem.AriaLabel,
			Placeholder: s.elem.Placeholder,
			DataQA:      s.elem.DataQA,
			ID:          s.elem.HTMLId,
			IsVisible:   s.elem.IsVisible,
			IsEnabled:   !s.elem.IsDisabled,
			IsEditable:  s.elem.IsEditable,
			Score:       s.bd,
			Signals:     sigs,
			Chosen:      rank == 0,
		}
		result = append(result, RankedCandidate{Element: s.elem, Explain: c})
	}
	return result
}

// MatchesQuery reports whether el carries any trace of the query itself — in
// its text, label, placeholder, aria-label, data-qa, id or class names.
//
// A score cannot answer this. Rank orders whatever it is given, and tag
// semantics plus a type hint are worth more than the confidence bar on their
// own: "the 'Delete account' button" scores as a strong match against every
// button on a page that has no such button. Callers that are about to act on a
// winner ask this first, so a target that is not there fails as not found
// instead of landing on a bystander.
//
// An empty query matches everything: it is what a proximity search ranks with.
func MatchesQuery(query string, el *dom.ElementSnapshot) bool {
	q := norm(query)
	if q == "" {
		return true
	}
	// A number is what tells 'Under 4 minutes' from 'Under 3 minutes', and
	// word overlap drops it as a one-letter word. Some signal of the element
	// has to carry every number the query names.
	if !numbersAgreeAny(q, el) {
		return false
	}
	// A word that only names what kind of control it is says nothing about
	// which one: 'Cross button' shares "button" with 'Host button', the word
	// overlap was 1/2, and the host page's button was clicked for one inside a
	// frame the engine cannot enter. The query is matched without those words
	// at its end, unless they are all it has.
	if rest := withoutRoleWords(q); rest != "" {
		q = rest
	}
	return matchesText(q, el)
}

// roleWords name a kind of control rather than a particular one.
var roleWords = map[string]bool{
	"button": true, "link": true, "field": true, "checkbox": true,
	"dropdown": true, "tab": true, "icon": true,
}

// withoutRoleWords drops the role words that end q: 'Cross button' names the
// kind last. One that begins a name is part of it — 'Link account' lost its
// "link", matched the 'Account' button, and CLICK clicked that while the
// real one had not appeared yet.
func withoutRoleWords(q string) string {
	words := strings.Fields(q)
	for len(words) > 0 && roleWords[words[len(words)-1]] {
		words = words[:len(words)-1]
	}
	return strings.Join(words, " ")
}

func matchesText(q string, el *dom.ElementSnapshot) bool {
	return scoreExactText(q, el) > 0 ||
		textCarries(q, el) ||
		scoreLabel(q, el) > 0 ||
		scorePlaceholder(q, el) > 0 ||
		scoreAria(q, el) > 0 ||
		scoreDataQA(q, el) > 0 ||
		scoreID(q, el) > 0 ||
		scoreClassName(q, el) > 0
}

// textCarries reports whether one of el's text signals carries the query:
// the whole phrase, or more than half of its significant words — the bar
// scoreLabel already set for a label. Half was enough before, and 'Add to
// cart' matched the paragraph "Cart: 0" by the one word they share; with the
// products not loaded yet, CLICK clicked the paragraph and passed.
func textCarries(q string, el *dom.ElementSnapshot) bool {
	for _, s := range el.AllTextSignals() {
		if s == "" || !numbersAgree(q, s) {
			continue
		}
		if containsWord(s, q) || wordOverlap(q, s) > 0.5 {
			return true
		}
	}
	return false
}

// ContainsQuery reports whether el carries the query whole: as a phrase inside
// one of its text signals, or as its id.
//
// MatchesQuery is looser on purpose — it accepts word overlap, which is how
// "CPU of Chrome" finds a table cell. That is the wrong test for whether
// something is still on the page: 'A checkbox' overlaps every sentence that
// has the word "checkbox" in it, so a wait for it to disappear never ended.
func ContainsQuery(query string, el *dom.ElementSnapshot) bool {
	q := norm(query)
	if q == "" {
		return true
	}
	for _, s := range el.AllTextSignals() {
		if containsWord(s, q) {
			return true
		}
	}
	return scoreID(q, el) > 0
}

// Reordered reports whether el carries the words of the query only in another
// order: 'вісімки Нерівні' of "Ритм Нерівні вісімки". Such an element is
// matched — 'CPU of Chrome' is meant to find "Chrome CPU" — and a run says so,
// since a name mistyped that way looks the same.
func Reordered(query string, el *dom.ElementSnapshot) bool {
	q := norm(query)
	if rest := withoutRoleWords(q); rest != "" {
		q = rest
	}
	if ContainsQuery(q, el) {
		return false
	}
	reordered := false
	for _, s := range el.AllTextSignals() {
		if !numbersAgree(q, s) || wordOverlap(q, s) <= 0.5 {
			continue
		}
		if !outOfOrder(q, s) {
			return false
		}
		reordered = true
	}
	return reordered
}

// namedExactly reports whether the query names the element as it is
// written: the whole of its text, aria-label or test id, its label or its
// placeholder.
func namedExactly(exactText, aria, dataQA, label, placeholder float64) bool {
	return exactText == 1.0 || aria == 1.0 || dataQA == 1.0 || label >= 0.8 || placeholder >= 0.7
}

// ExactMatch reports whether a score came from the query naming the element
// as it is written, rather than from part of its text: 'Заявки' is exact on
// "Заявки" and partial on "Заявки 1". A partial match can score as high as
// 0.75, and the run's log called that a high-confidence one.
func ExactMatch(s explain.ScoreBreakdown) bool {
	return namedExactly(s.ExactTextMatch, s.AriaMatch, s.DataQAMatch, s.LabelMatch, s.PlaceholderMatch)
}

// ── Scoring signal functions ──────────────────────────────────────────────────

// scoreExactText returns 1.0 for an exact normalized text match, 0 otherwise.
func scoreExactText(q string, el *dom.ElementSnapshot) float64 {
	if q == "" {
		return 0.0
	}
	for _, s := range el.AllTextSignals() {
		if s == q {
			return 1.0
		}
	}
	return 0.0
}

// scoreNormText returns a partial score for substring or word-overlap matches
// across all text signals of the element.
func scoreNormText(q string, el *dom.ElementSnapshot) float64 {
	if q == "" {
		return 0.0
	}
	best := 0.0
	for _, s := range el.AllTextSignals() {
		if s == "" {
			continue
		}
		sc := partialMatch(q, s)
		if sc > best {
			best = sc
		}
	}
	return best
}

// scoreLabel returns how well the element's associated <label> text matches.
//
// This and the attribute scorers below score nothing for an empty query. Pass 3
// ranks the controls beside a caption with one, and strings.Contains(x, "") is
// true: every field with a label of its own got +0.5 for it, so the zip-code
// field across the form beat the unlabelled quantity box under 'Qty.'.
func scoreLabel(q string, el *dom.ElementSnapshot) float64 {
	if el.NormLabelText == "" || q == "" {
		return 0.0
	}
	if el.NormLabelText == q {
		return 0.8
	}
	// Word-overlap for multi-word queries like "CPU of Chrome". A phrase has
	// all its words too, and goes by the same measure: it scored 0.5 where its
	// words anywhere in the label scored 0.6, so 'First name' took the field
	// "First and last name" over "First name (as in the passport)".
	if sigWords := SignificantWords(q); len(sigWords) >= 2 && numbersAgree(q, el.NormLabelText) {
		hits := 0
		for _, w := range sigWords {
			if containsWord(el.NormLabelText, w) {
				hits++
			}
		}
		coverage := float64(hits) / float64(len(sigWords))
		if coverage >= 1.0 {
			return 0.6 * orderFactor(q, el.NormLabelText)
		}
		if coverage > 0.5 {
			return 0.3
		}
	}
	if containsWord(el.NormLabelText, q) {
		return 0.5
	}
	return 0.0
}

// scorePlaceholder returns how well the element's placeholder attribute
// matches: the placeholder it shows now, or any it has shown a probe before.
// A field is the same field when its page animates the hint in it, and the
// label the map gave it came from the hint shown then.
func scorePlaceholder(q string, el *dom.ElementSnapshot) float64 {
	best := placeholderMatch(q, el.NormPlaceholder)
	for _, p := range el.NormPlaceholdersSeen {
		if s := placeholderMatch(q, p); s > best {
			best = s
		}
	}
	return best
}

func placeholderMatch(q, placeholder string) float64 {
	if placeholder == "" || q == "" {
		return 0.0
	}
	if placeholder == q {
		return 0.7
	}
	if containsWord(placeholder, q) {
		return 0.4
	}
	return 0.0
}

// scoreAria returns how well the element's aria-label matches.
func scoreAria(q string, el *dom.ElementSnapshot) float64 {
	if el.NormAriaLabel == "" || q == "" {
		return 0.0
	}
	if el.NormAriaLabel == q {
		return 1.0
	}
	if containsWord(el.NormAriaLabel, q) {
		return 0.55
	}
	return 0.0
}

// scoreDataQA returns how well the element's data-qa / data-testid matches.
func scoreDataQA(q string, el *dom.ElementSnapshot) float64 {
	if el.NormDataQA == "" || q == "" {
		return 0.0
	}
	if el.NormDataQA == q {
		return 1.0
	}
	if strings.Contains(el.NormDataQA, q) {
		return 0.5
	}
	return 0.0
}

// scoreID returns how well the element's html id attribute matches.
func scoreID(q string, el *dom.ElementSnapshot) float64 {
	if el.NormHTMLId == "" || q == "" {
		return 0.0
	}
	normalized := el.NormHTMLId
	variants := []string{
		q,
		strings.ReplaceAll(q, " ", "-"),
		strings.ReplaceAll(q, " ", "_"),
		strings.ReplaceAll(q, " ", ""),
	}
	for _, v := range variants {
		if normalized == v {
			return 0.7
		}
	}
	if strings.Contains(normalized, strings.ReplaceAll(q, " ", "")) {
		return 0.3
	}
	return 0.0
}

// scoreTagSemantics returns a score for how well the element's tag/role aligns
// with the expected interaction mode.
//
// Values are calibrated so that the weighted contribution (score*Weights.Semantic)
// matches the effective contribution under the old signal-level weighting.
func scoreTagSemantics(mode string, el *dom.ElementSnapshot) float64 {
	tag := el.Tag
	role := strings.ToLower(el.Role)

	switch mode {
	case "none", "locate":
		if tag == "td" || tag == "th" || tag == "li" || tag == "span" ||
			tag == "p" || tag == "dd" || tag == "dt" || tag == "figcaption" || tag == "caption" {
			return 0.025
		}
		if len(tag) == 2 && tag[0] == 'h' && tag[1] >= '1' && tag[1] <= '6' {
			return 0.03
		}
		if tag == "div" || tag == "section" || tag == "article" {
			return 0.02
		}
		if tag == "option" {
			return 0.02
		}
		if tag == "button" || tag == "a" || tag == "input" || tag == "select" {
			return 0.015
		}
		return 0.01

	case "input":
		if tag == "input" || tag == "textarea" {
			if el.InputType == "password" {
				return 0.07
			}
			return 0.065
		}
		if role == "textbox" || role == "spinbutton" || role == "combobox" {
			return 0.05
		}
		if el.IsEditable {
			return 0.04
		}
		// Strict penalty for non-inputs in input mode
		return -1.0

	case "checkbox":
		if tag == "input" && (el.InputType == "checkbox" || el.InputType == "radio") {
			return 0.06
		}
		if role == "checkbox" || role == "radio" || role == "switch" {
			return 0.05
		}
		// Strict penalty for non-checkbox elements in checkbox mode.
		return -1.0

	case "select":
		if tag == "select" {
			return 0.06
		}
		if role == "listbox" || role == "combobox" {
			return 0.05
		}
		// Strict penalty for non-selects in select mode
		return -1.0

	default: // clickable
		if tag == "button" || tag == "a" || tag == "summary" {
			return 0.055
		}
		if tag == "input" && (el.InputType == "checkbox" || el.InputType == "radio") {
			return 0.04
		}
		if role == "button" || role == "link" || role == "menuitem" || role == "tab" {
			return 0.045
		}
		if role == "checkbox" || role == "radio" || role == "switch" {
			return 0.04
		}
		if tag == "input" && (el.InputType == "submit" || el.InputType == "button") {
			return 0.045
		}
		if tag == "label" {
			return 0.025
		}
		return 0.01
	}
}

// plainTextHintPenalty is the type hint's score for a heading or a paragraph
// that is asked for as a link or a button and is in neither. It puts the one
// that is named exactly below a control that carries the whole name among
// other words, and still above nothing at all: asked for 'Sign in' button, a
// form titled "Sign in" with the button "Sign in →" had its title clicked,
// and the step passed.
const plainTextHintPenalty = -0.5

// controlRank orders elements a click step scored the same: first what is in
// a control of the kind the step names, then what is in any control, then the
// rest. The <h3> of a card that is a link and the page's <h1> carry the same
// words, and document order clicked the <h1> (found testing Krok).
func controlRank(typeHint, mode string, el *dom.ElementSnapshot) int {
	if el.Within == "" || (mode != "clickable" && mode != "hover") {
		return 0
	}
	if el.Within == typeHint {
		return 2
	}
	return 1
}

// scoreTypeHint returns a score for how well the element matches the explicit
// type hint extracted from the DSL command ("button", "link", "field", …).
func scoreTypeHint(hint string, el *dom.ElementSnapshot) float64 {
	if hint == "" {
		return 0.0
	}
	tag := el.Tag
	role := strings.ToLower(el.Role)
	switch hint {
	case "button":
		if el.IsPlainText {
			return plainTextHintPenalty
		}
		if tag == "button" || (tag == "input" && (el.InputType == "submit" || el.InputType == "button")) {
			return 0.45
		}
		if role == "button" {
			return 0.4
		}
	case "link":
		if el.IsPlainText {
			return plainTextHintPenalty
		}
		if tag == "a" || role == "link" {
			return 0.4
		}
	case "field", "input", "textarea":
		if tag == "input" || tag == "textarea" || el.IsEditable {
			return 0.4
		}
	case "checkbox":
		if tag == "input" && el.InputType == "checkbox" {
			return 0.7
		}
		if role == "checkbox" {
			return 0.7
		}
		return -0.6
	case "radio":
		if tag == "input" && el.InputType == "radio" {
			return 0.7
		}
		if role == "radio" {
			return 0.7
		}
		return -0.6
	case "dropdown", "select":
		if tag == "select" || role == "listbox" || role == "combobox" {
			return 0.4
		}
	case "element":
		return 0.05 // generic hint — minimal signal
	}
	return 0.0
}

// scoreNear returns a [0.0, 1.0] proximity score for a NEAR qualifier.
// Uses linear spatial decay blended with DOM ancestry affinity:
//
//	score = spatial*0.45 + domAffinity*0.55
//
// This helps card/list layouts prefer the button in the same product card
// over a slightly closer button in an adjacent card.
func scoreNear(el *dom.ElementSnapshot, anchor *AnchorContext) float64 {
	if el.FrameIndex != anchor.FrameIndex {
		return 0.0
	}
	const threshold = 500.0
	cx := el.Rect.Left + el.Rect.Width/2
	cy := el.Rect.Top + el.Rect.Height/2
	// Measured to the nearest point of the anchor, not to its middle. A
	// caption in a <p> spans the page, so its middle was 600px from the field
	// right under it, past the threshold, and "<p>Number</p><input>" could
	// not be filled at all. For an anchor no wider than a button the two
	// barely differ.
	ax := clamp(cx, anchor.Rect.Left, anchor.Rect.Left+anchor.Rect.Width)
	ay := clamp(cy, anchor.Rect.Top, anchor.Rect.Top+anchor.Rect.Height)
	dist := math.Sqrt((cx-ax)*(cx-ax) + (cy-ay)*(cy-ay))
	if dist > threshold {
		return 0.0
	}
	spatialScore := 1.0 - dist/threshold

	if anchor.XPath == "" || el.XPath == "" {
		return spatialScore
	}

	anchorParts := xpathParts(anchor.XPath)
	candidateParts := xpathParts(el.XPath)
	commonDepth := 0
	for i := 0; i < len(anchorParts) && i < len(candidateParts); i++ {
		if anchorParts[i] == candidateParts[i] {
			commonDepth++
		} else {
			break
		}
	}
	maxLen := len(anchorParts)
	if len(candidateParts) > maxLen {
		maxLen = len(candidateParts)
	}
	if maxLen == 0 {
		return spatialScore
	}
	domAffinity := float64(commonDepth) / float64(maxLen)
	return math.Min(1.0, spatialScore*0.45+domAffinity*0.55)
}

// scoreAnchorAttrAffinity rewards candidates whose dev-facing attributes
// (id, class, data-qa) contain words from the NEAR anchor text.
// Product cards encode the item label in button IDs
// like add-to-cart-sauce-labs-fleece-jacket.
func scoreAnchorAttrAffinity(anchor *AnchorContext, el *dom.ElementSnapshot) float64 {
	if len(anchor.Words) == 0 {
		return 0.0
	}
	replacer := strings.NewReplacer("-", " ", "_", " ")
	devText := replacer.Replace(strings.ToLower(
		el.NormHTMLId + " " + el.ClassName + " " + el.NormDataQA + " " + el.DataTestID,
	))
	hits := 0
	for _, w := range anchor.Words {
		if strings.Contains(devText, w) {
			hits++
		}
	}
	if hits == 0 {
		return 0.0
	}
	coverage := float64(hits) / float64(len(anchor.Words))
	switch {
	case coverage >= 1.0:
		return 0.6
	case coverage >= 0.75:
		return 0.35
	case coverage >= 0.5:
		return 0.12
	default:
		return 0.0
	}
}

// scoreClassName computes a word-overlap score between the query and the
// element's CSS class names.
func scoreClassName(q string, el *dom.ElementSnapshot) float64 {
	if el.ClassName == "" || q == "" {
		return 0.0
	}
	replacer := strings.NewReplacer("-", " ", "_", " ")
	clsNorm := replacer.Replace(strings.ToLower(el.ClassName))
	hits := 0
	for _, w := range strings.Fields(q) {
		if len(w) >= 3 && strings.Contains(clsNorm, w) {
			hits++
		}
	}
	if hits == 0 {
		return 0.0
	}
	return math.Min(float64(hits)*0.08, 0.4)
}

// ── Utilities ─────────────────────────────────────────────────────────────────

// partialMatch returns a [0, 1] score for a substring or word-overlap match
// between query q and candidate text s (both pre-normalized).
//
// It does NOT do reverse-containment: only s.contains(q), not q.contains(s).
// Reverse-containment was removed because it caused short elements (e.g. "Update")
// to score the same as longer ones (e.g. "Update Profile") for query "Update Profile".
func partialMatch(q, s string) float64 {
	if q == "" || s == "" {
		return 0.0
	}
	if s == q {
		return 1.0
	}
	if !numbersAgree(q, s) {
		return 0.0
	}
	score := 0.0
	// Forward containment only: element text contains the query.
	if containsWord(s, q) {
		// Use rune count instead of byte len to handle emojis properly
		qLen := float64(len([]rune(q)))
		sLen := float64(len([]rune(s)))
		score = clamp(qLen/sLen, 0.4, 0.95)
	}
	// Word-overlap with stop-word filtering and minimum word length.
	overlap := wordOverlap(q, s) * orderFactor(q, s)
	if overlap > score {
		return overlap
	}
	return score
}

// orderFactor is what the words of q are worth in s by how they stand there:
// all of it as the phrase q is, less with something between them or left out,
// less again in another order. They were worth the same, and with "Order
// change log" before "Change order now" on the page CLICK 'Change order'
// clicked the first (found testing Gryf).
func orderFactor(q, s string) float64 {
	switch {
	case containsWord(s, q):
		return 1.0
	case outOfOrder(q, s):
		return 0.8
	}
	return 0.9
}

// outOfOrder reports whether the significant words of q that s carries stand
// in s in another order. A word q repeats is looked for once.
func outOfOrder(q, s string) bool {
	from := 0
	seen := map[string]bool{}
	for _, w := range SignificantWords(q) {
		if seen[w] || !containsWord(s, w) {
			continue
		}
		seen[w] = true
		at := indexWord(s, w, from)
		if at < 0 {
			return true
		}
		from = at + len(w)
	}
	return false
}

// wordOverlap returns the fraction of significant query words found in s.
// Minimum word length ≥ 2 and stop-word filtering prevent single-char false positives.
func wordOverlap(q, s string) float64 {
	qWords := SignificantWords(q)
	if len(qWords) == 0 {
		return 0.0
	}
	hits := 0
	for _, w := range qWords {
		if containsWord(s, w) {
			hits++
		}
	}
	return clamp(float64(hits)/float64(len(qWords)), 0, 1)
}

// containsWord reports whether q occurs in s where a word of s begins: at the
// start, or after anything that is not a letter or a digit. "Product" is in
// "products" and "товар" in "товари", as a word and its longer forms are;
// "all" is not in "small".
//
// Everywhere a query was compared with text, the comparison was a substring
// one, so on YouTube CLICK the 'All' tab, on a page with no such tab, clicked
// the search box, which held "… in a small town", and passed.
//
// Scripts written without spaces between words — Chinese, Japanese, Thai and
// their neighbours — have no word starts to find, so there a match may begin
// at any character. Developer-facing attributes (id, data-qa, class) are not
// compared this way: their words are joined by conventions of their own.
func containsWord(s, q string) bool {
	return q == "" || indexWord(s, q, 0) >= 0
}

// indexWord is the byte offset of the first occurrence of q in s, at or
// after from, that begins where a word of s begins — the rule containsWord
// states — and ends where one ends, unless q's last word is long enough to
// be the stem of a longer one; or -1 when there is none.
//
// The end matters as much as the start. 'All' scored 0.21 against "Allow
// cookies" and as much against "Allergy info", above the bar at which a tie
// is refused, so CLICK the 'All' tab clicked the cookie banner. A word of
// minStemRunes letters or more may be the start of a longer form of itself —
// 'Product' of "Products", 'товар' of "товари", 'Work' of "Workshop" — a
// shorter one may not, and a number is never the start of a longer number:
// 'Cart: 1' is not in "Cart: 10".
func indexWord(s, q string, from int) int {
	if q == "" {
		return from
	}
	first, _ := utf8.DecodeRuneInString(q)
	last, _ := utf8.DecodeLastRuneInString(q)
	stem := lastWordRunes(q) >= minStemRunes
	for i := from; i >= 0 && i <= len(s)-len(q); {
		j := strings.Index(s[i:], q)
		if j < 0 {
			return -1
		}
		at := i + j
		_, size := utf8.DecodeRuneInString(s[at:])
		i = at + size
		if at > 0 && joinsWord(first) {
			if prev, _ := utf8.DecodeLastRuneInString(s[:at]); joinsWord(prev) {
				continue
			}
		}
		if end := at + len(q); end < len(s) && joinsWord(last) {
			next, _ := utf8.DecodeRuneInString(s[end:])
			if joinsWord(next) && (!stem || unicode.IsDigit(last) && unicode.IsDigit(next)) {
				continue
			}
		}
		return at
	}
	return -1
}

// minStemRunes is how long a word must be to match the start of a longer one.
const minStemRunes = 4

// lastWordRunes counts the letters and digits at the end of q.
func lastWordRunes(q string) int {
	n := 0
	for len(q) > 0 {
		r, size := utf8.DecodeLastRuneInString(q)
		if !joinsWord(r) {
			break
		}
		n++
		q = q[:len(q)-size]
	}
	return n
}

// joinsWord reports whether r continues a word written before it: a letter or
// a digit of a script that separates its words with spaces.
// JoinsWord is joinsWord for VERIFY's text search, which finds text where a
// word begins as the scorer does.
func JoinsWord(r rune) bool { return joinsWord(r) }

func joinsWord(r rune) bool {
	if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
		return false
	}
	return !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
}

// numbersAgree reports whether s carries every number q names, each as a
// number of its own: "page 1" does not agree with "page 10", nor "under 4
// minutes" with "under 3 minutes". A query with no number agrees with
// anything.
func numbersAgree(q, s string) bool {
	want := standaloneNumbers(q)
	if len(want) == 0 {
		return true
	}
	have := map[string]bool{}
	for _, n := range standaloneNumbers(s) {
		have[n] = true
	}
	for _, n := range want {
		if !have[n] {
			return false
		}
	}
	return true
}

// numbersAgreeAny is numbersAgree against any one of el's text signals or
// its id.
func numbersAgreeAny(q string, el *dom.ElementSnapshot) bool {
	if len(standaloneNumbers(q)) == 0 {
		return true
	}
	for _, s := range append(el.AllTextSignals(), el.NormHTMLId) {
		if numbersAgree(q, s) {
			return true
		}
	}
	return false
}

// standaloneNumbers returns the numbers in s that stand as words of their
// own: "24.50" and "1,299" are one number each, while the 4 of "4K", the 180
// of "VR180" and the 2 of "button2" are part of a word and not numbers at all.
// YouTube's filter dialog says "4K", and with it counted as a 4 the whole
// dialog matched 'Under 4 minutes' and was clicked in the middle.
func standaloneNumbers(s string) []string {
	var out []string
	for _, loc := range numberPattern.FindAllStringIndex(s, -1) {
		before, _ := utf8.DecodeLastRuneInString(s[:loc[0]])
		after, _ := utf8.DecodeRuneInString(s[loc[1]:])
		if loc[0] > 0 && isWordRune(before) || loc[1] < len(s) && isWordRune(after) {
			continue
		}
		out = append(out, s[loc[0]:loc[1]])
	}
	return out
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// numberPattern is a run of digits with any decimal or thousands separators
// inside it.
var numberPattern = regexp.MustCompile(`\d+(?:[.,]\d+)*`)

// IsXPathAncestor reports whether the element at xpath anc contains the one at
// xpath desc, judged by the snapshot's absolute paths.
func IsXPathAncestor(anc, desc string) bool {
	return anc != "" && len(desc) > len(anc)+1 && strings.HasPrefix(desc, anc) && desc[len(anc)] == '/'
}

// xpathParts splits an XPath string into its non-empty path components.
func xpathParts(xpath string) []string {
	var parts []string
	for _, p := range strings.Split(xpath, "/") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return parts
}

// stopWords are common English function words excluded from word-overlap matching.
var stopWords = map[string]bool{
	"a": true, "an": true, "the": true, "of": true, "in": true,
	"for": true, "to": true, "is": true, "on": true, "at": true,
	"by": true, "or": true, "and": true, "with": true, "from": true,
	"that": true, "this": true, "it": true, "its": true, "be": true,
	"as": true, "are": true, "was": true, "were": true, "not": true,
	"all": true,
}

// SignificantWords returns query words with length ≥ 2 and not a stop word.
// Length is counted in runes, not bytes: a single Cyrillic letter is 2 bytes,
// so a byte-length check let one-letter Ukrainian/Russian function words
// («і», «в», «з», «у») through as "significant" and diluted word-overlap
// scores on non-Latin queries.
func SignificantWords(s string) []string {
	var words []string
	for _, w := range strings.Fields(s) {
		if len([]rune(w)) >= 2 && !stopWords[w] {
			words = append(words, w)
		}
	}
	return words
}

// norm lowercases and trims a string and folds runs of whitespace, as
// dom.ElementSnapshot.Normalize does.
func norm(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	// Runs of whitespace are one space, as the snapshot folds the page's text
	// (dom.norm): only trimmed, a query with two spaces or a tab a {var}
	// brought matched no text exactly. Most strings have none, and are
	// returned as they are.
	if !strings.Contains(s, "  ") && !strings.ContainsAny(s, "\t\n\r\f\v") {
		return s
	}
	return strings.Join(strings.Fields(s), " ")
}

// clamp constrains v to [min, max].
func clamp(v, min, max float64) float64 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

// buildSignals converts a ScoreBreakdown into the human-readable signal list
// used by --explain mode and the JSON output.
func buildSignals(bd explain.ScoreBreakdown) []explain.CandidateSignal {
	var signals []explain.CandidateSignal
	add := func(name string, score float64) {
		if score > 0 {
			signals = append(signals, explain.CandidateSignal{Signal: name, Score: score})
		}
	}
	add("exact_text", bd.ExactTextMatch)
	add("normalized_text", bd.NormalizedTextMatch)
	add("label", bd.LabelMatch)
	add("placeholder", bd.PlaceholderMatch)
	add("aria_label", bd.AriaMatch)
	add("data_qa", bd.DataQAMatch)
	add("html_id", bd.IDMatch)
	add("tag_semantics", bd.TagSemantics)
	add("type_hint", bd.TypeHintAlignment)
	add("proximity", bd.ProximityScore)
	return signals
}

// ── Legacy compatibility shims ────────────────────────────────────────────────
// These keep any callers of the old API compiling.

// ScoreCandidate is the legacy scoring entry point kept for backward compatibility.
// New code should call Score() directly.
func ScoreCandidate(elem dom.ElementSnapshot, intent Intent, _ LegacyWeights, _ map[string]dom.ElementSnapshot) explain.CandidateResult {
	bd := Score(intent.Text, intent.Role, "clickable", &elem, nil)
	return explain.CandidateResult{
		NodeID:      elem.HTMLId,
		TagName:     elem.Tag,
		TextContent: elem.VisibleText,
		RawScore:    bd.RawScore,
		Score:       bd.Total,
		Signals:     nil,
	}
}

// RankCandidates is the legacy ranking entry point kept for backward compatibility.
func RankCandidates(elements []dom.ElementSnapshot, intent Intent, _ LegacyWeights) []explain.CandidateResult {
	ranked := Rank(intent.Text, intent.Role, "clickable", elements, 0, nil)
	out := make([]explain.CandidateResult, 0, len(ranked))
	for _, r := range ranked {
		out = append(out, explain.CandidateResult{
			NodeID:      r.Element.HTMLId,
			TagName:     r.Element.Tag,
			TextContent: r.Element.VisibleText,
			RawScore:    r.Explain.Score.RawScore,
			Score:       r.Explain.Score.Total,
			Signals:     nil,
		})
	}
	return out
}

// Intent is the legacy targeting intent type.
type Intent struct {
	Text             string
	Role             string
	NearAnchorNodeID string
}

// LegacyWeights is the legacy signal-weight map type.
// New code should use WeightsConfig / the Weights package variable instead.
type LegacyWeights map[Signal]float64

// Signal is a named scoring channel.
type Signal string

// DefaultWeights returns the default signal weights (legacy API).
func DefaultWeights() LegacyWeights { return LegacyWeights{} }
