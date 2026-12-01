package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/alexbeatnik/manul-browser/core/pkg/browser"
	"github.com/alexbeatnik/manul-browser/core/pkg/dom"
	"github.com/alexbeatnik/manul-browser/core/pkg/pagejs"
)

// errPointerSwallowed is a click the page never received, twice.
var errPointerSwallowed = errors.New("the click did not reach the page: nothing on it received a pointer event, and the same happened when it was tried again. " +
	"Something outside the page took it — in a browser manul attached to, usually its password manager's prompt after a sign-in. " +
	"Dismiss the prompt in the browser, or let manul launch a browser of its own, and run the step again")

// pointerAction runs a click-like action on el at (x, y) and checks that the
// press reached it.
//
// Clicks go to coordinates, and what is on top at that moment receives them.
// clickPoint already refuses an element another one on the page covers; what
// it cannot see is browser UI above the page. In a browser the engine did not
// launch, the password manager's prompt after a sign-in took the clicks meant
// for the page, and CLICK 'Add to cart' passed with the cart still empty.
//
// So the element's document counts the pointer events it receives during the
// action. None at all means the click went elsewhere, and the page saw
// nothing — so trying again cannot act twice, and a prompt the first click
// dismissed lets the second through. Nothing the second time fails the step.
// A document that went away, or cannot be asked, did receive the action: it
// navigated, or is navigating.
//
// A press the page received but another element would have taken — the page
// moved between measuring and clicking — is stopped before the page sees it
// (pagejs.ArmPointerWatch), and the element is measured and clicked again
// where it is now, at most pointerMoves times.
func (rt *Runtime) pointerAction(ctx context.Context, el dom.ElementSnapshot, target string, x, y float64, act func(x, y float64) error) error {
	page := rt.pageFor(el)
	if el.IsDisabled {
		// A disabled control receives no mouse events by design.
		return act(x, y)
	}
	for swallowed, moved := 0, 0; ; {
		if !armPointerWatch(ctx, page, el) {
			return act(x, y)
		}
		if err := act(x, y); err != nil {
			return err
		}
		switch pointerOutcome(ctx, page) {
		case pointerMissed:
			moved++
			by := pointerMissedBy(ctx, page)
			if moved >= pointerMoves {
				return fmt.Errorf("the click on '%s' went to %s instead, %d times: the element moves as it is clicked, and nothing was clicked", target, by, moved)
			}
			rt.logger.Warn("'%s' moved as it was clicked, and the press went to %s; it was stopped, and the click is made where '%s' is now", target, by, target)
			nx, ny, err := rt.clickPoint(ctx, el, target)
			if err != nil {
				return err
			}
			x, y = nx, ny
		case pointerNone:
			if swallowed++; swallowed >= 2 {
				return errPointerSwallowed
			}
			rt.logger.Warn("The click did not reach the page; trying it once more")
		default:
			return nil
		}
	}
}

// pointerMoves is how many times a press may go to another element, because
// the one it was for moved, before the step fails.
const pointerMoves = 3

type pointerResult int

const (
	pointerReached pointerResult = iota
	pointerNone
	pointerMissed
)

func armPointerWatch(ctx context.Context, page browser.Page, el dom.ElementSnapshot) bool {
	_, err := page.EvalJS(ctx, pagejs.ArmPointerWatch(el.ID, el.XPath))
	return err == nil
}

// pointerOutcome is what the document saw of the press. A page that cannot be
// asked is one in transit: it received the action.
func pointerOutcome(ctx context.Context, page browser.Page) pointerResult {
	raw, err := page.EvalJS(ctx, pagejs.PointerReceived)
	if err != nil {
		return pointerReached
	}
	switch strings.TrimSpace(string(raw)) {
	case "0":
		return pointerNone
	case "3":
		return pointerMissed
	}
	return pointerReached
}

func pointerMissedBy(ctx context.Context, page browser.Page) string {
	raw, err := page.EvalJS(ctx, pagejs.PointerMissedBy)
	if err != nil || len(raw) == 0 {
		return "something else"
	}
	return string(raw)
}

// hoverOver moves the pointer over el at (x, y) and checks that it is there.
// A hover is not a press, so nothing is stopped: whether the pointer is over
// the element is asked after the move, and when the page moved it out from
// under the point, the element is measured again and the pointer moved
// there, at most pointerMoves times. The tooltip HOVER was for never opened,
// and the step passed.
func (rt *Runtime) hoverOver(ctx context.Context, el dom.ElementSnapshot, target string, x, y float64) error {
	page := rt.pageFor(el)
	for moved := 0; ; {
		if err := rt.page.Hover(ctx, x, y); err != nil {
			return err
		}
		raw, err := page.EvalJS(ctx, pagejs.Hovered(el.ID, el.XPath))
		if err != nil || strings.TrimSpace(string(raw)) != "0" {
			return nil
		}
		if moved++; moved >= pointerMoves {
			return fmt.Errorf("the pointer could not be put over '%s': the element moves as the pointer reaches it, %d times", target, moved)
		}
		rt.logger.Warn("'%s' moved as the pointer reached it; moving the pointer to where it is now", target)
		nx, ny, err := rt.clickPoint(ctx, el, target)
		if err != nil {
			return err
		}
		x, y = nx, ny
	}
}

// dragFrom drags from src at (x1, y1) to dst at (x2, y2), with the press
// checked as a click's is: one that lands on another element, because the
// page moved, is stopped in the page — so no drag starts — and both ends are
// measured again, at most pointerMoves times. A drag the backend dispatches
// as HTML5 events (Firefox, a draggable source) makes no pointer events, and
// is not checked.
func (rt *Runtime) dragFrom(ctx context.Context, src, dst dom.ElementSnapshot, target string, x1, y1, x2, y2 float64) error {
	page := rt.pageFor(src)
	for moved := 0; ; {
		watch := !src.IsDisabled && armPointerWatch(ctx, page, src)
		if err := rt.page.DragAndDrop(ctx, x1, y1, x2, y2); err != nil || !watch {
			return err
		}
		if pointerOutcome(ctx, page) != pointerMissed {
			return nil
		}
		by := pointerMissedBy(ctx, page)
		if moved++; moved >= pointerMoves {
			return fmt.Errorf("the drag of '%s' started on %s instead, %d times: the element moves as it is pressed, and nothing was dragged", target, by, moved)
		}
		rt.logger.Warn("'%s' moved as it was pressed, and the press went to %s; it was stopped, and the drag is made from where '%s' is now", target, by, target)
		nx1, ny1, nx2, ny2, err := page.GetDragCenters(ctx, src.ID, src.XPath, dst.ID, dst.XPath)
		if err != nil {
			return fmt.Errorf("drag centre calc failed: %w", err)
		}
		x1, y1, x2, y2 = nx1, ny1, nx2, ny2
	}
}
