package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/alexbeatnik/manul-browser/core/pkg/config"
	"github.com/alexbeatnik/manul-browser/core/pkg/dom"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/scorer"
)

// Explicit waits.
//
// The engine's ordinary actions already retry while resolving, so a hunt rarely
// needs to wait by hand. These exist for the cases where it does: a spinner that
// must clear before the next step means anything, or a widget that renders after
// an XHR the DSL has no other handle on.
const (
	// defaultWaitTimeout is the ceiling for an explicit wait, unless the
	// configured timeout says otherwise (explicitWait).
	defaultWaitTimeout = 15 * time.Second
	// waitPollInterval is a compromise: tight enough that a wait rarely costs
	// more than it must, loose enough not to hammer CDP with snapshots.
	waitPollInterval = 250 * time.Millisecond
)

// waitForElement blocks until the element named by cmd.Target reaches the
// requested state, or the timeout expires.
//
// States: visible (the default), hidden / disappear, enabled, disabled.
//
// NEAR, ON and INSIDE say where the element stands, as they do for a VERIFY
// that a text is present, and not which one is preferred: the nearest 'In
// stock' to an item is another item's until its own appears.
func (rt *Runtime) waitForElement(ctx context.Context, cmd dsl.Command) error {
	target := rt.resolveVariables(cmd.Target)
	if strings.TrimSpace(target) == "" {
		return fmt.Errorf("WAIT FOR: missing target")
	}

	state := strings.ToLower(strings.TrimSpace(cmd.WaitForState))
	if state == "" {
		state = "visible"
	}

	switch state {
	case "visible", "present", "shown", "hidden", "disappear", "invisible", "gone", "enabled", "disabled":
	default:
		// No amount of waiting makes a state the engine does not know come
		// true; polling for the whole timeout only delayed saying so.
		return fmt.Errorf("WAIT FOR %q: unknown state %q (want visible, hidden, enabled, disabled or disappear)", target, state)
	}

	limit := rt.explicitWait()
	deadline := time.Now().Add(limit)
	cmd = rt.resolveQualifiers(cmd)
	var lastErr error

	for {
		// The snapshot cache exists to make resolution cheap within a step;
		// here it would make the wait blind to the change it is waiting for.
		// So would a tab opened since the last look.
		rt.pollTick(ctx)

		satisfied, err := rt.elementStateSatisfied(ctx, cmd, target, state)
		lastErr = err
		if satisfied {
			return nil
		}

		if time.Now().After(deadline) {
			awaited := "to be " + state
			if state == "disappear" {
				awaited = "to disappear"
			}
			if lastErr != nil {
				return fmt.Errorf("WAIT FOR %q %s: timed out after %s: %w",
					target, awaited, limit, lastErr)
			}
			return fmt.Errorf("WAIT FOR %q %s: timed out after %s",
				target, awaited, limit)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(waitPollInterval):
		}
	}
}

// elementStateSatisfied reports whether the target currently matches state.
func (rt *Runtime) elementStateSatisfied(ctx context.Context, cmd dsl.Command, target, state string) (bool, error) {
	elements, err := rt.loadSnapshot(ctx)
	if err != nil {
		return false, err
	}
	if describeExtractScope(cmd) != "" {
		there, missing, err := rt.readPlace(ctx, cmd)
		if err != nil {
			return false, err
		}
		if missing != nil {
			// Nothing has disappeared from a place that is not there.
			return false, missing
		}
		elements = there.among(elements)
	}

	mode := string(cmd.InteractionMode)
	if mode == "" {
		mode = string(dsl.ModeNone)
	}
	// Only an element that carries the target whole can be the one awaited.
	// The scorer also ranks by word overlap, and one shared word is enough to
	// clear the bar below: 'A checkbox' stayed "present" for as long as any
	// paragraph on the page mentioned checkboxes.
	carrying := make([]dom.ElementSnapshot, 0, len(elements))
	for i := range elements {
		if scorer.ContainsQuery(target, &elements[i]) {
			carrying = append(carrying, elements[i])
		}
	}

	// Ranked as if nothing were disabled: a wait reads state, and the scorer
	// would otherwise hide exactly the element `to be disabled` is waiting on.
	ranked := restoreDisabled(scorer.Rank(target, cmd.TypeHint, mode, asIfEnabled(carrying), 1, nil), carrying)

	// The scorer always ranks something, so "the top candidate exists" is not
	// the same as "the target is present". ThresholdAmbiguous is the same bar
	// the rest of the engine uses to call a target resolved; without it a wait
	// for an element that is not there passes on the first poll against
	// whatever scored highest.
	if len(ranked) == 0 || ranked[0].Explain.Score.Total < ThresholdAmbiguous {
		switch state {
		case "hidden", "disappear", "invisible", "gone":
			return true, nil
		}
		return false, nil
	}

	el := ranked[0].Element
	switch state {
	case "visible", "present", "shown":
		return el.IsVisible, nil
	case "hidden", "disappear", "invisible", "gone":
		return !el.IsVisible, nil
	case "enabled":
		return el.IsVisible && !el.IsDisabled, nil
	case "disabled":
		return el.IsDisabled, nil
	}
	return false, fmt.Errorf("unknown wait state %q", state)
}

// waitForSelector blocks until a CSS selector matches something in the DOM.
//
// Unlike every other targeting path this one bypasses the scorer entirely: the
// caller gave an exact selector, so honouring it literally is the whole point.
func (rt *Runtime) waitForSelector(ctx context.Context, selector string) error {
	selector = rt.resolveVariables(selector)
	if strings.TrimSpace(selector) == "" {
		return fmt.Errorf("WAIT FOR SELECTOR: missing selector")
	}

	sel, _ := json.Marshal(selector)
	js := `(() => { try { return document.querySelector(` + string(sel) + `) !== null; } catch (e) { return "bad-selector"; } })()`

	limit := rt.explicitWait()
	deadline := time.Now().Add(limit)
	for {
		rt.followTabs(ctx)
		raw, err := rt.page.EvalJS(ctx, js)
		if err == nil {
			// EvalJS returns booleans as JSON but strings as bare bytes, so the
			// sentinel is compared as text rather than decoded.
			text := strings.TrimSpace(strings.Trim(string(raw), `"`))
			if text == "bad-selector" {
				// An invalid selector will never match; waiting out the full
				// timeout would only delay a message the caller needs now.
				return fmt.Errorf("WAIT FOR SELECTOR %q: not a valid CSS selector", selector)
			}
			if text == "true" {
				return nil
			}
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("WAIT FOR SELECTOR %q: timed out after %s", selector, limit)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(waitPollInterval):
		}
	}
}

// explicitWait is how long WAIT FOR and WAIT FOR SELECTOR wait: 15 s, or the
// configured timeout when it is longer. With timeout 30000 a CLICK waited 30 s
// for its target and an explicit wait for the same one gave up after 15.
//
// A timeout under the default is set to fail fast, and bounds an explicit wait
// too: `--timeout 2s` left it at 15 s (found testing Gryf). One from the
// default up to 15 s is set to be more patient, and shortens nothing.
func (rt *Runtime) explicitWait() time.Duration {
	if t := rt.cfg.DefaultTimeout; t > 0 && t < config.Default().DefaultTimeout {
		return t
	}
	return max(defaultWaitTimeout, rt.cfg.DefaultTimeout)
}
