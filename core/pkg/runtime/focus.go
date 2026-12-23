package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/alexbeatnik/manul-browser/core/pkg/dom"
	"github.com/alexbeatnik/manul-browser/core/pkg/pagejs"
	"github.com/alexbeatnik/manul-browser/core/pkg/scorer"
)

// focus is what has the focus now, by element ID: on, the elements
// themselves, and ids, those and all that names them — their text, their
// label. named are the elements, focused or not, that hold the target's text
// as a text of its own.
type focus struct {
	on    []int
	ids   map[int]bool
	named map[int]bool
}

// focusNow reads what has the focus: the browser's own, or every element
// focused_selector matches that a person sees. IDs are those of the last
// snapshot, which are unique over the page's frames.
func (rt *Runtime) focusNow(ctx context.Context, target string) (focus, error) {
	out := focus{ids: map[int]bool{}, named: map[int]bool{}}
	read := func(raw []byte, err error) (crossFrame bool, _ error) {
		if err != nil {
			return false, err
		}
		var f struct {
			On    []int  `json:"on"`
			IDs   []int  `json:"ids"`
			Named []int  `json:"named"`
			Frame bool   `json:"frame"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal(raw, &f); err != nil {
			return false, fmt.Errorf("read the focus: %w", err)
		}
		if f.Error != "" {
			return false, fmt.Errorf("focused_selector %q: %s", rt.cfg.FocusedSelector, f.Error)
		}
		out.on = append(out.on, f.On...)
		for _, id := range f.IDs {
			out.ids[id] = true
		}
		for _, id := range f.Named {
			out.named[id] = true
		}
		return f.Frame, nil
	}
	inFrames, err := read(rt.page.EvalJS(ctx, pagejs.Focused(rt.cfg.FocusedSelector, target, false)))
	if err != nil || (!inFrames && rt.cfg.FocusedSelector == "") {
		return out, err
	}
	for _, f := range rt.enteredFrames(ctx) {
		fctx, cancel := context.WithTimeout(ctx, frameTimeout)
		// A frame that does not answer is one the snapshot left out too.
		_, _ = read(rt.page.EvalJSInFrame(fctx, f.Index, pagejs.Focused(rt.cfg.FocusedSelector, target, true)))
		cancel()
	}
	return out, nil
}

// rankFocused ranks what the target names for `is focused`. Several elements
// may carry the name — three 'Edit' buttons, a heading with the words of a
// card — and the one with the focus comes first, with IsFocused set. An
// element the target names whole keeps out those it names in part: 'Dune' is
// not focused when 'Dune: Part Two' beside it is. With NEAR the anchor says
// which element is meant, and only that one is asked.
func (rt *Runtime) rankFocused(ctx context.Context, target string, elements []dom.ElementSnapshot, anchor *scorer.AnchorContext) ([]scorer.RankedCandidate, error) {
	now, err := rt.focusNow(ctx, target)
	if err != nil {
		return nil, err
	}
	var named, exact []scorer.RankedCandidate
	for _, c := range restoreDisabled(scorer.Rank(target, "", "none", asIfEnabled(elements), 0, anchor), elements) {
		whole := now.named[c.Element.ID] || scorer.ExactMatch(c.Explain.Score)
		if !whole && !scorer.ContainsQuery(target, &c.Element) {
			continue
		}
		named = append(named, c)
		if whole {
			exact = append(exact, c)
		}
	}
	if len(exact) > 0 {
		named = exact
	}
	if anchor != nil && len(named) > 1 {
		named = named[:1]
	}
	for i := range named {
		if el := &named[i].Element; now.ids[el.ID] && !nameOfAControlWithin(el, named, now) {
			el.IsFocused = true
			named[0], named[i] = named[i], named[0]
			break
		}
	}
	return named, nil
}

// nameOfAControlWithin reports whether el carries the name only by holding a
// control of its own that has it: a focused dialog's text has the words of
// every button in it, and none of them is focused.
func nameOfAControlWithin(el *dom.ElementSnapshot, named []scorer.RankedCandidate, now focus) bool {
	for i := range named {
		if n := &named[i].Element; n.FrameIndex == el.FrameIndex && !now.ids[n.ID] && scorer.IsXPathAncestor(el.XPath, n.XPath) {
			return true
		}
	}
	return false
}

// describeFocus says what has the focus, for a VERIFY that expected another
// element to have it, or none.
func (rt *Runtime) describeFocus(ctx context.Context) string {
	now, err := rt.focusNow(ctx, "")
	if err != nil {
		return err.Error()
	}
	elements, err := rt.loadSnapshot(ctx)
	if err != nil {
		return err.Error()
	}
	if len(now.on) == 0 {
		if rt.cfg.FocusedSelector != "" {
			return fmt.Sprintf("nothing on the screen matches focused_selector %q", rt.cfg.FocusedSelector)
		}
		return "nothing has the focus"
	}
	var names []string
	for _, id := range now.on {
		name := "an element with no name"
		for i := range elements {
			if elements[i].ID == id {
				name = fmt.Sprintf("'%s'", elements[i].Name)
				break
			}
		}
		names = append(names, name)
	}
	return "the focus is on " + strings.Join(names, ", ")
}
