package runtime

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/alexbeatnik/manul-browser/core/pkg/browser"
	"github.com/alexbeatnik/manul-browser/core/pkg/config"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/explain"
)

// press performs a PRESS: its keys in the order they are written. What it
// says is read whole before anything is focused or pressed, so a wrong name at
// the end of the line leaves the page as it was.
//
// The page is waited for after each press of N TIMES, as after each PRESS of a
// REPEAT, and not between the keys THEN joins: a remote's OK and Back within
// a moment of each other is what such a line is for.
func (rt *Runtime) press(ctx context.Context, cmd dsl.Command, res *explain.ExecutionResult) error {
	type press struct {
		chord, key       string
		modifiers, times int
		tvCode           int // the keyCode of a remote's button, else 0
	}
	coder, canCode := rt.page.(browser.KeyCoder)
	var presses []press
	var said []string
	for _, k := range cmd.PressKeys {
		chord := strings.TrimSpace(rt.resolveVariables(k.Key))
		if chord == "" {
			return fmt.Errorf("PRESS: missing key name")
		}
		key, modifiers := splitKeyChord(chord)
		tvCode := 0
		if rt.cfg.TVKeys == config.SamsungTVKeys {
			tvCode, _ = browser.SamsungKeyCode(key)
		}
		if tvCode != 0 && !canCode {
			return fmt.Errorf("PRESS %s: only Chromium presses the keys of a TV's remote (tv_keys)", chord)
		}
		if tvCode == 0 && !browser.KnownKey(key) {
			// Chromium takes any name and gives the page a keydown with an
			// empty key: PRESS ArowDown passed with nothing pressed.
			return fmt.Errorf("PRESS: there is no key called %q; a key is one character or a name such as Enter, ArrowDown or F5, with Control+, Alt+, Shift+ or Meta+ before it", key)
		}
		times, text := 1, chord
		if k.Times != "" {
			resolved := strings.TrimSpace(rt.resolveVariables(k.Times))
			n, err := strconv.Atoi(resolved)
			if err != nil || n < 0 {
				return fmt.Errorf("PRESS %s: %q is not a number of times", chord, resolved)
			}
			times, text = n, fmt.Sprintf("%s %d TIMES", chord, n)
		}
		presses = append(presses, press{chord, key, modifiers, times, tvCode})
		said = append(said, text)
	}
	line := strings.Join(said, " THEN ")
	res.ActionValue = line
	if target := strings.TrimSpace(rt.resolveVariables(cmd.PressTarget)); target != "" {
		res.TargetQuery = target
		if err := rt.focusTarget(ctx, cmd, target); err != nil {
			res.FailureReason = explain.ReasonNotFound
			return fmt.Errorf("PRESS %s ON %q: %w", line, target, err)
		}
	}
	// Enter in a field submits its form. The results page came in under the
	// steps that followed, still loading, and a CLICK measured a link that the
	// page's images then pushed out from under the pointer. settleNavigation
	// waits for it to start, and then for it to load.
	watching := false
	settle := func() {
		rt.invalidateSnapshot()
		rt.settleNavigation(ctx)
		watching = false
	}
	for _, p := range presses {
		for n := 1; n <= p.times; n++ {
			if !watching {
				rt.armNavigationWatch(ctx)
				watching = true
			}
			rt.acted = true
			var err error
			if p.tvCode != 0 {
				err = coder.DispatchKeyCode(ctx, p.key, p.tvCode, p.modifiers)
			} else {
				err = rt.page.DispatchKey(ctx, p.key, p.modifiers)
			}
			if err != nil {
				return fmt.Errorf("PRESS %s: %w", p.chord, err)
			}
			if n < p.times {
				settle()
			}
		}
	}
	if watching {
		settle()
	}
	return nil
}
