package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/alexbeatnik/manul-browser/core/pkg/browser"
	"github.com/alexbeatnik/manul-browser/core/pkg/dom"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/heuristics"
	"github.com/alexbeatnik/manul-browser/core/pkg/scorer"
)

// textScope is where a VERIFY that a text is present looks, as the scoped text
// probe reads it: the registry ids of the container INSIDE names, of what
// carries its row's text and of the anchor of NEAR, and ON's region.
type textScope struct {
	Inside   int    `json:"inside,omitempty"`
	Row      int    `json:"row,omitempty"`
	RowText  string `json:"row_text,omitempty"`
	Near     int    `json:"near,omitempty"`
	NearText string `json:"near_text,omitempty"`
	Region   string `json:"region,omitempty"`
}

// place is what stands where a step's NEAR, ON and INSIDE point: the text shown
// there, and the page's elements there, by frame and registry id.
type place struct {
	text string
	held map[[2]int]bool
}

func (p *place) add(more place) {
	p.text += " " + more.text
	for id := range more.held {
		p.held[id] = true
	}
}

// among is those of elements that stand in the place.
func (p place) among(elements []dom.ElementSnapshot) []dom.ElementSnapshot {
	var held []dom.ElementSnapshot
	for _, el := range elements {
		if p.held[[2]int{el.FrameIndex, el.ID}] {
			held = append(held, el)
		}
	}
	return held
}

// verifyText is the text a VERIFY that something is present looks in: the
// page's, or that of the part of it NEAR, ON and INSIDE point to. missing says
// which of them the page does not have. That answers neither 'is present' nor
// 'is NOT present': a text is not known to be absent from a row that is not
// there.
//
// The qualifiers were parsed and not used, and VERIFY that 'Paid' is present
// INSIDE 'Orders' row with 'Bob' passed on Alice's row.
func (rt *Runtime) verifyText(ctx context.Context, cmd dsl.Command) (text string, missing, err error) {
	if describeExtractScope(cmd) == "" {
		raw, err := rt.visibleText(ctx)
		return string(raw), nil, err
	}
	at, missing, err := rt.readPlace(ctx, cmd)
	return at.text, missing, err
}

// readPlace reads the place cmd's NEAR, ON and INSIDE point to; missing is as
// verifyText has it.
func (rt *Runtime) readPlace(ctx context.Context, cmd dsl.Command) (there place, missing, err error) {
	scope, frame := textScope{Region: cmd.OnRegion}, -1
	if cmd.NearAnchor != "" || cmd.InsideContainer != "" || cmd.InsideRowText != "" {
		elements, err := rt.loadSnapshot(ctx)
		if err != nil {
			return place{}, nil, err
		}
		what := ""
		if scope, frame, what = rt.textScope(cmd, elements); what != "" {
			return place{}, missingScope(cmd, what), nil
		}
	}

	frames := rt.enteredFrames(ctx)
	at := enteredFrame{}
	for _, f := range frames {
		if f.Index == frame {
			at = f
		}
	}
	there, what, err := rt.scopedText(ctx, at, scope, frames)
	if err != nil {
		return place{}, nil, err
	}
	if frame < 0 {
		// A region alone: the landmarks of the page and of every iframe.
		for _, f := range frames {
			if more, none, err := rt.scopedText(ctx, f, scope, frames); err == nil && none == "" {
				there.add(more)
				what = ""
			}
		}
	}
	if what != "" {
		return place{}, missingScope(cmd, what), nil
	}
	return there, nil, nil
}

// missingScope is the error for the part of cmd's scope that is not on the
// page, by the name the scoped text probe gives it.
func missingScope(cmd dsl.Command, what string) error {
	switch what {
	case "near":
		return fmt.Errorf("near anchor not found: %q", cmd.NearAnchor)
	case "row":
		return fmt.Errorf("inside row anchor not found: %q", cmd.InsideRowText)
	case "tr":
		return fmt.Errorf("no table row holds %q", cmd.InsideRowText)
	case "region":
		landmarks := "<header>, <nav> or role banner or navigation"
		if cmd.OnRegion == "footer" {
			landmarks = "<footer> or role contentinfo"
		}
		return fmt.Errorf("no %s found: no %s", cmd.OnRegion, landmarks)
	}
	return fmt.Errorf("inside container not found: %q", cmd.InsideContainer)
}

// textScope finds the container, the row's text and the anchor of cmd among
// elements, and the frame they are in; missing names one that is not there.
// They are the ones an action takes, but each has to carry its label whole:
// an action takes the best of what resembles it, and 'is NOT present' would
// pass beside whatever that was.
func (rt *Runtime) textScope(cmd dsl.Command, elements []dom.ElementSnapshot) (scope textScope, frame int, missing string) {
	scope, frame = textScope{Region: cmd.OnRegion}, -1
	if cmd.InsideContainer != "" {
		// A container with no snapshot elements in it still has text to read.
		container, inside, _ := rt.pickContainer(cmd.InsideContainer, cmd.InsideKind, elements)
		if container.XPath == "" || !carriesLabel(cmd.InsideContainer, container) {
			return scope, frame, "inside"
		}
		scope.Inside, frame, elements = container.ID, container.FrameIndex, inside
	}
	if cmd.InsideRowText != "" {
		row, err := rt.resolveStructuralAnchor(cmd.InsideRowText, elements)
		if err != nil || !carriesLabel(cmd.InsideRowText, row) {
			return scope, frame, "row"
		}
		scope.Row, scope.RowText, frame = row.ID, cmd.InsideRowText, row.FrameIndex
	}
	if cmd.NearAnchor != "" {
		anchor, err := rt.resolveStructuralAnchor(cmd.NearAnchor, elements)
		if err != nil || !carriesLabel(cmd.NearAnchor, anchor) || (frame >= 0 && anchor.FrameIndex != frame) {
			return scope, frame, "near"
		}
		scope.Near, scope.NearText, frame = anchor.ID, cmd.NearAnchor, anchor.FrameIndex
	}
	return scope, frame, ""
}

// carriesLabel reports whether el carries the label whole, in what it shows,
// its attributes or its class names: INSIDE 'sidebar' is <div class="sidebar">.
func carriesLabel(label string, el dom.ElementSnapshot) bool {
	class := strings.NewReplacer("-", " ", "_", " ").Replace(strings.ToLower(el.ClassName))
	return scorer.ContainsQuery(label, &el) || scorer.ContainsQuery(label, &dom.ElementSnapshot{NormText: class})
}

// scopedText is what stands where scope points in the frame at, and in the
// iframes there; missing names what of the scope is not there.
func (rt *Runtime) scopedText(ctx context.Context, at enteredFrame, scope textScope, frames []enteredFrame) (there place, missing string, err error) {
	there.held = map[[2]int]bool{}
	var raw []byte
	if at.Index == 0 {
		raw, err = rt.page.CallProbe(ctx, heuristics.BuildScopedTextProbe(), scope)
	} else {
		fctx, cancel := context.WithTimeout(ctx, frameTimeout)
		raw, err = browser.InFrame(rt.page, at.Index).CallProbe(fctx, heuristics.BuildScopedTextProbe(), scope)
		cancel()
	}
	if err != nil {
		return there, "", err
	}
	var read struct {
		Text    string
		Held    []int
		Missing string
		Frames  []struct{ X, Y float64 }
	}
	if err := json.Unmarshal(raw, &read); err != nil {
		return there, "", fmt.Errorf("decode the text read: %w", err)
	}
	if read.Missing != "" {
		return there, read.Missing, nil
	}
	there.text = read.Text
	for _, id := range read.Held {
		there.held[[2]int{at.Index, id}] = true
	}
	for _, box := range read.Frames {
		for _, f := range frames {
			if f.Index == at.Index || math.Abs(at.dx+box.X-f.dx) > 1 || math.Abs(at.dy+box.Y-f.dy) > 1 {
				continue
			}
			if inner, _, ferr := rt.scopedText(ctx, f, textScope{}, frames); ferr == nil {
				there.add(inner)
			}
		}
	}
	return there, "", nil
}
