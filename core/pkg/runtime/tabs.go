package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/alexbeatnik/manul-browser/core/pkg/browser"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
)

// blankTabWait bounds the wait for a new tab to leave about:blank. A tab is
// listed before its first navigation starts, and a snapshot taken then is of
// an empty page; but a tab may also be opened blank on purpose, and that
// should not cost a whole nav_timeout.
const blankTabWait = 3 * time.Second

// Page returns the page the next step runs against — the tab most recently
// followed or switched to, not necessarily the one the Runtime was built with.
func (rt *Runtime) Page() browser.Page { return rt.page }

// noteTabs makes the page the hunt began on tab 1. It runs before the first
// step; it is not done in New, which has no context to ask the page with.
func (rt *Runtime) noteTabs(ctx context.Context) {
	if rt.tabsNoted {
		return
	}
	rt.tabsNoted = true
	rt.tabs = []browser.Page{rt.page}
	rt.openerOf = map[browser.Page]browser.Page{}
	rt.seenTabs = map[string]bool{}
	rt.noteOpenedTabs(ctx, rt.page)
}

// noteOpenedTabs marks the tabs p has opened so far as seen. They were open
// before the hunt came to p, not opened by any of its steps, so they are
// never followed.
func (rt *Runtime) noteOpenedTabs(ctx context.Context, p browser.Page) {
	if tabbed, ok := p.(browser.Tabbed); ok {
		if open, err := tabbed.OpenedTabs(ctx); err == nil {
			for _, t := range open {
				rt.seenTabs[t.ID] = true
			}
		}
	}
}

// followTabs runs before every step. A tab that the current page opened
// since the last step becomes the page the step runs against, and a page
// whose tab has been closed — an OAuth popup closes itself — hands back to
// the one that opened it, or, if that is gone too, to the last tab still open.
//
// Before this, CLICK on a target="_blank" link passed and every step after
// it looked for its target on the page that had been left behind.
func (rt *Runtime) followTabs(ctx context.Context) {
	rt.noteTabs(ctx)
	tabbed, ok := rt.page.(browser.Tabbed)
	if !ok {
		return
	}
	if tabbed.TabClosed(ctx) {
		closed := rt.page
		rt.pruneClosedTabs(ctx)
		next := rt.openerOf[closed]
		if !rt.isOpenTab(next) && len(rt.tabs) > 0 {
			next = rt.tabs[len(rt.tabs)-1]
		}
		if next == nil {
			return
		}
		rt.selectTab(ctx, next)
		url, _ := rt.page.CurrentURL(ctx)
		rt.logger.ActionDetail("↩️", "The tab was closed; back to %s", tabAddress(url))
		if tabbed, ok = rt.page.(browser.Tabbed); !ok {
			return
		}
	}

	open, err := tabbed.OpenedTabs(ctx)
	if err != nil {
		return
	}
	var fresh *browser.Tab
	for i := range open {
		if !rt.seenTabs[open[i].ID] {
			rt.seenTabs[open[i].ID] = true
			fresh = &open[i]
		}
	}
	if fresh == nil {
		return
	}

	next, err := tabbed.AttachTab(ctx, fresh.ID)
	if err != nil {
		rt.logger.Warn("A new tab was opened (%s), but it could not be attached: %v", fresh.URL, err)
		return
	}
	rt.openerOf[next] = rt.page
	rt.tabs = append(rt.tabs, next)
	rt.selectTab(ctx, next)
	rt.waitForNewTab(ctx)
	url, _ := rt.page.CurrentURL(ctx)
	rt.logger.ActionDetail("🗂️", "Following the new tab (tab %d): %s", len(rt.tabs), tabAddress(url))
}

// pruneClosedTabs drops every tab that has been closed, so positions count
// open tabs only, and lets go of the page the Runtime attached to it.
func (rt *Runtime) pruneClosedTabs(ctx context.Context) {
	kept := rt.tabs[:0]
	for _, p := range rt.tabs {
		if t, ok := p.(browser.Tabbed); ok && t.TabClosed(ctx) {
			if p != rt.origin {
				_ = p.Close()
			}
			continue
		}
		kept = append(kept, p)
	}
	rt.tabs = kept
}

// Close lets go of every tab the Runtime followed: over CDP each is a socket
// of its own, over BiDi a subscription and a preload script on the browser's
// connection. Nothing closed them, and a serve session or a daemon kept one
// more for every tab a hunt opened. The tabs themselves stay open, and the
// page the Runtime was made with is its owner's to close. The Runtime is
// back on that page afterwards.
func (rt *Runtime) Close() {
	for _, p := range rt.tabs {
		if p != rt.origin {
			_ = p.Close()
		}
	}
	rt.tabs, rt.openerOf, rt.seenTabs, rt.tabsNoted = nil, nil, nil, false
	rt.page = rt.origin
	rt.invalidateSnapshot()
}

func (rt *Runtime) isOpenTab(p browser.Page) bool {
	for _, t := range rt.tabs {
		if p != nil && t == p {
			return true
		}
	}
	return false
}

func (rt *Runtime) waitForNewTab(ctx context.Context) {
	blank, cancel := context.WithTimeout(ctx, blankTabWait)
	for {
		url, err := rt.page.CurrentURL(blank)
		if err == nil && url != "" && url != "about:blank" {
			break
		}
		select {
		case <-blank.Done():
		case <-time.After(50 * time.Millisecond):
			continue
		}
		break
	}
	cancel()
	limited, cancelNav := rt.withNavTimeout(ctx)
	defer cancelNav()
	_ = rt.page.WaitForLoad(limited)
}

// switchTab is SWITCH TO TAB: by position among the open tabs the hunt knows,
// 1 being the one it began on, or by text found in a tab's title or URL.
// Positions count only the tabs the hunt began on, followed or went to. Text
// that none of them has is looked for in the browser's other pages too
// (reachTab).
func (rt *Runtime) switchTab(ctx context.Context, cmd dsl.Command) (string, error) {
	rt.pruneClosedTabs(ctx)
	if want := strings.TrimSpace(rt.resolveVariables(cmd.Target)); want != "" {
		needle := strings.ToLower(want)
		for i, p := range rt.tabs {
			url, _ := p.CurrentURL(ctx)
			// Wrapped in JSON.stringify: a bare string comes back unquoted.
			var title string
			if raw, err := p.EvalJS(ctx, "JSON.stringify(document.title)"); err == nil {
				_ = json.Unmarshal(raw, &title)
			}
			if tabHas(title, url, needle) {
				rt.selectTab(ctx, p)
				return fmt.Sprintf("tab %d: %s", i+1, tabAddress(url)), nil
			}
		}
		p, err := rt.reachTab(ctx, want)
		if err != nil {
			return "", err
		}
		rt.noteOpenedTabs(ctx, p)
		rt.openerOf[p] = rt.page
		rt.tabs = append(rt.tabs, p)
		rt.selectTab(ctx, p)
		url, _ := p.CurrentURL(ctx)
		return fmt.Sprintf("tab %d: %s", len(rt.tabs), tabAddress(url)), nil
	}

	raw := strings.TrimSpace(rt.resolveVariables(cmd.Value))
	n, err := strconv.Atoi(raw)
	if err != nil {
		return "", fmt.Errorf("SWITCH TO TAB: want a tab number or a quoted title, got %q", raw)
	}
	if n < 1 || n > len(rt.tabs) {
		return "", fmt.Errorf("SWITCH TO TAB %d: there are %d open tab(s)", n, len(rt.tabs))
	}
	p := rt.tabs[n-1]
	rt.selectTab(ctx, p)
	url, _ := p.CurrentURL(ctx)
	return fmt.Sprintf("tab %d: %s", n, tabAddress(url)), nil
}

// reachTab attaches to the one page of the browser, opened by nobody the hunt
// knows, that has want in its title or URL. In a browser the run attached to
// that is how a hunt gets to an app's second window or to a view embedded in
// its first, which Electron gives a page of its own: a shop inside the app
// could not be read or photographed from the hunt that filled it (found
// testing Krok). A page in a browser context of its own has no others.
//
// Two that match are an error and not the first of them: the browser lists
// its pages in an order that changes from run to run.
func (rt *Runtime) reachTab(ctx context.Context, want string) (browser.Page, error) {
	known := map[string]bool{}
	for _, p := range rt.tabs {
		if t, ok := p.(browser.Tabbed); ok {
			id, _ := t.TabID(ctx)
			known[id] = true
		}
	}
	var open, matching []browser.Tab
	tabbed, ok := rt.page.(browser.Tabbed)
	if ok {
		open, _ = tabbed.OtherTabs(ctx)
	}
	more := 0
	needle := strings.ToLower(want)
	for _, t := range open {
		if known[t.ID] {
			continue
		}
		more++
		if tabHas(t.Title, t.URL, needle) {
			matching = append(matching, t)
		}
	}
	switch len(matching) {
	case 0:
		return nil, fmt.Errorf("SWITCH TO TAB: no open tab has %q in its title or URL (%d open, %d more in the browser)", want, len(rt.tabs), more)
	case 1:
		p, err := tabbed.AttachTab(ctx, matching[0].ID)
		if err != nil {
			return nil, fmt.Errorf("SWITCH TO TAB %q: %w", want, err)
		}
		return p, nil
	}
	var names []string
	for _, t := range matching {
		names = append(names, fmt.Sprintf("%q (%.80s)", t.Title, tabAddress(t.URL)))
	}
	return nil, fmt.Errorf("SWITCH TO TAB: %d pages of the browser have %q in their title or URL, name one of them: %s", len(matching), want, strings.Join(names, ", "))
}

// tabHas reports whether a tab's title or address has needle, which is in
// lower case.
func tabHas(title, url, needle string) bool {
	return strings.Contains(strings.ToLower(title), needle) || strings.Contains(strings.ToLower(tabAddress(url)), needle)
}

// tabAddress is a tab's URL to name it by. A data: URL holds the whole page,
// as the URL of Krok's shop does: eight kilobytes in the log, and a tab that
// any word of its source would find. Its media type is what is left.
func tabAddress(url string) string {
	if strings.HasPrefix(url, "data:") {
		url, _, _ = strings.Cut(url, ",")
	}
	return url
}

// selectTab makes p the page steps run against and brings its tab to the
// front. Activation failing is not the step's failure: the engine drives a
// tab whether or not it is the one on screen.
func (rt *Runtime) selectTab(ctx context.Context, p browser.Page) {
	if p != rt.page {
		rt.page = p
		rt.invalidateSnapshot()
	}
	if t, ok := p.(browser.Tabbed); ok {
		_ = t.ActivateTab(ctx)
	}
}

// pollTick starts one look of a step that waits — VERIFY, WAIT FOR: a fresh
// snapshot, and the tab a page opened since the last look. A click that opens
// its tab from a timer, a moment later, left the next step looking at the old
// page: the tab was looked for once, before the step, and not after.
func (rt *Runtime) pollTick(ctx context.Context) {
	rt.followTabs(ctx)
	rt.invalidateSnapshot()
}
