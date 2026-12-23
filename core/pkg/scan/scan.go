// Package scan implements the `manul scan <URL>` subcommand for Manul Browser.
//
// It opens a URL in Chrome, runs a DOM scanner JS, and writes a draft .hunt file.
package scan

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/alexbeatnik/manul-browser/core/pkg/browser"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

// reachable is what both scans leave out, by the snapshot probe's rules: the
// hidden, what a person cannot reach, and text drawn at font-size 0. It was
// in the full scan alone, and the draft manul scan writes had steps for the
// page under an open window and for a swatch's "hex".
const reachable = `    function isHidden(el) {
        if (el.getAttribute('aria-hidden') === 'true') return true;
        const r = el.getBoundingClientRect();
        if (r.width === 0 && r.height === 0) return true;
        try {
            const st = window.getComputedStyle(el);
            if (st.display === 'none' || st.visibility === 'hidden' || parseFloat(st.opacity) === 0) return true;
        } catch (_) {}
        return false;
    }
    // What a person cannot reach is not on the map, by the snapshot probe's
    // rule (pkg/heuristics/snapshot_probe.js): an element in an [inert]
    // subtree, or one outside an open modal that something covers — outside
    // a native modal <dialog>, everything. Found testing Freetter, whose map
    // listed the page under a window beside the window's own buttons.
    function upward(n) { return n.parentElement || (n.getRootNode && n.getRootNode().host) || null; }
    function within(el, container) {
        for (let n = el; n; n = upward(n)) if (n === container) return true;
        return false;
    }
    function isInert(el) {
        for (let n = el; n; n = upward(n)) if (n.hasAttribute && n.hasAttribute('inert')) return true;
        return false;
    }
    const activeModal = (() => {
        let found = null;
        for (const d of document.querySelectorAll('dialog, [aria-modal="true"]')) {
            let modal = false;
            if (d.tagName === 'DIALOG') {
                try { modal = d.open && d.matches(':modal'); } catch (_) { modal = false; }
            }
            if (!modal && d.getAttribute('aria-modal') === 'true') modal = !isHidden(d);
            if (modal) found = d;
        }
        return found;
    })();
    const nativeModal = activeModal && activeModal.tagName === 'DIALOG';
    function isCovered(el) {
        const r = el.getBoundingClientRect();
        const top = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
        return !top || !within(top, el);
    }
    // And what is laid out and not drawn — a closed <details>'s contents —
    // by the same rule: gryf's map listed the controls of a closed menu.
    function undrawn(el) {
        if (typeof el.checkVisibility !== 'function') return false;
        const r = el.getBoundingClientRect();
        return r.width > 0 && r.height > 0 && !el.checkVisibility();
    }
    function unreachable(el) {
        if (isInert(el) || undrawn(el)) return true;
        if (!activeModal || within(el, activeModal)) return false;
        return nativeModal || isCovered(el);
    }
    // The text a person sees in el: its innerText without the text drawn at
    // font-size 0. Allo writes "hex" into each colour swatch at size 0, and
    // Comfy's rating link repeats its score in a star at size 0; the map
    // listed 'hex' five times and '4.9 4.9 218'. It goes text node by text
    // node, because a container at size 0 whose children set a size of their
    // own — the way inline-blocks are packed without gaps — shows them all.
    // The same function is in pkg/heuristics' snapshot probe, so a label the
    // map gives is the text a step matches.
    const __manulSizes = new WeakMap();
    function shownText(el) {
        const text = el.innerText || el.textContent || '';
        if (!text.trim() || text.length > 300) return text;
        let out = text;
        const walker = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
        let node, seen = 0;
        while ((node = walker.nextNode()) && seen++ < 64) {
            const t = node.nodeValue.trim();
            const p = node.parentElement;
            if (!t || !p) continue;
            let size = __manulSizes.get(p);
            if (size === undefined) {
                const f = parseFloat(getComputedStyle(p).fontSize);
                size = isNaN(f) ? 16 : f;
                __manulSizes.set(p, size);
            }
            if (size < 1) {
                const i = out.indexOf(t);
                if (i >= 0) out = out.slice(0, i) + out.slice(i + t.length);
            }
        }
        return out;
    }
`

// SCAN_JS is the JavaScript payload executed in the browser to discover
// interactive elements.
const SCAN_JS = `() => {
` + reachable + `    // The <label> bound to a form control, by for= or by wrapping it: what a
    // person calls the field. Without this a labelled input was listed under
    // its name attribute ("my-text") and a <select> under its own options.
    function labelText(el) {
        for (const lbl of (el.labels || [])) {
            const copy = lbl.cloneNode(true);
            copy.querySelectorAll('input, select, textarea').forEach(c => c.remove());
            const t = (copy.textContent || '').replace(/\s+/g, ' ').trim().replace(/[\s:*]+$/, '');
            if (t) return t;
        }
        return '';
    }
    function bestLabel(el) {
        const tag  = el.tagName ? el.tagName.toUpperCase() : '';
        const type = (el.getAttribute('type') || '').toLowerCase();
        const bound = labelText(el);
        if (bound) return bound;
        if (tag === 'INPUT' && (type === 'radio' || type === 'checkbox')) {
            const nextSib = el.nextElementSibling;
            if (nextSib && nextSib.tagName === 'LABEL') return nextSib.innerText.trim();
        }
        // A <select>'s text is its options, not its name.
        const text = tag === 'SELECT' ? '' : shownText(el).replace(/\s+/g, ' ').trim();
        if (text && text.length <= 80) return text;
        const aria = el.getAttribute('aria-label') || '';
        if (aria.trim()) return aria.trim();
        const ph = el.getAttribute('placeholder') || '';
        if (ph.trim()) return ph.trim();
        const title = el.getAttribute('title') || '';
        if (title.trim()) return title.trim();
        const name = el.getAttribute('name') || '';
        if (name.trim()) return name.trim();
        const id = el.getAttribute('id') || '';
        if (id.trim()) return id.trim();
        return '';
    }
    function classify(el) {
        const tag = el.tagName ? el.tagName.toUpperCase() : '';
        const type = (el.getAttribute('type') || '').toLowerCase();
        const role = (el.getAttribute('role') || '').toLowerCase();
        if (tag === 'SELECT') return 'select';
        if (tag === 'INPUT' && type === 'checkbox') return 'checkbox';
        if (tag === 'INPUT' && type === 'radio') return 'radio';
        if (tag === 'INPUT' && !['submit', 'reset', 'image', 'hidden', 'button'].includes(type)) return 'input';
        if (tag === 'TEXTAREA') return 'input';
        if (tag === 'BUTTON') return 'button';
        if (tag === 'A' && el.getAttribute('href') !== null) return 'link';
        if (role === 'button') return 'button';
        if (role === 'link') return 'link';
        if (role === 'checkbox') return 'checkbox';
        if (role === 'radio') return 'radio';
        if (role === 'combobox') return 'select';
        if (role === 'switch') return 'checkbox';
        if (tag === 'INPUT' && type === 'submit') return 'button';
        if (tag === 'INPUT' && type === 'button') return 'button';
        return null;
    }
    function scanRoot(root, results, seen) {
        const candidates = root.querySelectorAll(
            'button, a[href], input, select, textarea, ' +
            '[role="button"], [role="link"], [role="checkbox"], [role="radio"], ' +
            '[role="combobox"], [role="switch"]'
        );
        for (const el of candidates) {
            if (seen.has(el)) continue;
            seen.add(el);
            if (isHidden(el) || unreachable(el)) continue;
            const kind = classify(el);
            if (!kind) continue;
            const label = bestLabel(el);
            if (!label) continue;
            const entry = { type: kind, identifier: label };
            if ((kind === 'input' || kind === 'select') && el.value !== undefined && el.value !== '') {
                entry.value = el.value;
            }
            results.push(entry);
        }
        // Any element may host a component's contents, not only a control:
        // an <order-form>'s fields were missing from the draft.
        for (const el of root.querySelectorAll('*')) {
            if (el.shadowRoot) scanRoot(el.shadowRoot, results, seen);
        }
    }
    const results = [];
    const seen = new Set();
    scanRoot(document, results, seen);
    return JSON.stringify(results);
}`

var skipLabels = map[string]bool{
	"": true, "click": true, "button": true, "submit": true, "link": true,
	"go": true, "close": true, "×": true, "✕": true, "✖": true,
	"menu": true, "toggle": true, "show": true, "hide": true,
}

// Element represents a scanned interactive element.
type Element struct {
	Type       string `json:"type"`
	Identifier string `json:"identifier"`
	Value      string `json:"value,omitempty"`
}

func isUseful(identifier, kind string) bool {
	label := strings.TrimSpace(strings.ToLower(identifier))
	if label == "" || skipLabels[label] {
		return false
	}
	if utf8.RuneCountInString(label) > 80 {
		return false
	}
	if strings.HasPrefix(label, "http://") || strings.HasPrefix(label, "https://") {
		return false
	}
	return true
}

func mapToStep(kind, identifier string) string {
	i := dsl.Quote(strings.TrimSpace(identifier))
	switch kind {
	case "input", "textbox":
		return fmt.Sprintf("Fill %s with ''", i)
	case "select", "combobox", "listbox":
		return fmt.Sprintf("Select 'Option' from the %s dropdown", i)
	case "checkbox", "switch":
		return fmt.Sprintf("Check the checkbox for %s", i)
	case "radio":
		return fmt.Sprintf("Click the radio button for %s", i)
	case "link":
		return fmt.Sprintf("Click the %s link", i)
	default:
		return fmt.Sprintf("Click the %s button", i)
	}
}

// BuildHunt generates a draft .hunt file from a URL and scanned elements.
func BuildHunt(url string, elements []Element) string {
	lines := []string{
		fmt.Sprintf("@context: Auto-generated scan for %s", url),
		"@title: scan-draft",
		"",
		fmt.Sprintf("STEP 1:\n    NAVIGATE to %s", url),
		"",
		"STEP 2:\n    WAIT 2",
		"",
	}

	step := 3
	seen := make(map[string]bool)

	for _, el := range elements {
		if !isUseful(el.Identifier, el.Type) {
			continue
		}
		key := el.Type + "|" + strings.ToLower(el.Identifier)
		if seen[key] {
			continue
		}
		seen[key] = true

		action := mapToStep(el.Type, el.Identifier)
		lines = append(lines, fmt.Sprintf("STEP %d:\n    %s", step, action))
		lines = append(lines, "")
		step++
	}

	lines = append(lines, "DONE.")
	return strings.Join(lines, "\n") + "\n"
}

// ScanPage opens url in a headless browser, runs the DOM scanner, and returns
// the scanned elements. browserName selects the engine ("" = chromium).
func ScanPage(ctx context.Context, url string, headless bool, browserName string) ([]Element, error) {
	url = utils.WithScheme(url)

	opts := browser.DefaultLaunchOptions()
	opts.Browser = browserName
	opts.Headless = headless
	proc, err := browser.Launch(ctx, opts)
	if err != nil {
		return nil, fmt.Errorf("launch browser: %w", err)
	}
	defer proc.Close()

	b := browser.Connect(proc.Endpoint())
	page, err := b.FirstPage(ctx)
	if err != nil {
		return nil, fmt.Errorf("connect to page: %w", err)
	}
	defer page.Close()

	if err := page.Navigate(ctx, url); err != nil {
		return nil, fmt.Errorf("navigate: %w", err)
	}
	_ = page.Wait(ctx, 2*time.Second)
	_ = page.WaitForLoad(ctx)

	raw, err := page.EvalJS(ctx, SCAN_JS)
	if err != nil {
		return nil, fmt.Errorf("scan js: %w", err)
	}

	var elements []Element
	if err := decodeScan(raw, &elements); err != nil {
		return nil, fmt.Errorf("scan js: %w", err)
	}
	return elements, nil
}

// decodeScan decodes a scan's answer: JSON, or JSON in a string, as an
// evaluation may hand it back. One that is neither is an error. Both scans
// dropped it and returned nothing found, as if the page had no controls.
func decodeScan(raw []byte, v any) error {
	err := json.Unmarshal(raw, v)
	if err == nil {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return fmt.Errorf("decode scan result: %w", err)
	}
	if err := json.Unmarshal([]byte(s), v); err != nil {
		return fmt.Errorf("decode scan result: %w", err)
	}
	return nil
}

// FULL_SCAN_JS discovers all interactive elements grouped by semantic page regions
// (forms, navigation, main, dialog, etc.) including Shadow DOM.
const FULL_SCAN_JS = `() => {
` + reachable + `    // The <label> bound to a form control, by for= or by wrapping it: what a
    // person calls the field. Without this a labelled input was listed under
    // its name attribute ("my-text") and a <select> under its own options.
    function labelText(el) {
        for (const lbl of (el.labels || [])) {
            const copy = lbl.cloneNode(true);
            copy.querySelectorAll('input, select, textarea').forEach(c => c.remove());
            const t = (copy.textContent || '').replace(/\s+/g, ' ').trim().replace(/[\s:*]+$/, '');
            if (t) return t;
        }
        return '';
    }
    function bestLabel(el) {
        const tag  = (el.tagName || '').toUpperCase();
        const bound = labelText(el);
        if (bound) return bound;
        const ariaLabel = el.getAttribute('aria-label') || '';
        if (ariaLabel.trim()) return ariaLabel.trim();
        const ph = el.getAttribute('placeholder') || '';
        if (ph.trim()) {
            // A label taken from the placeholder is remembered on the
            // element, where the snapshot probe (pkg/heuristics) records too:
            // a page may change the placeholder before the step that uses it.
            const seen = el.__manulPh || (el.__manulPh = []);
            if (seen.indexOf(ph.trim()) === -1) {
                seen.push(ph.trim());
                if (seen.length > 32) seen.shift();
            }
            return ph.trim();
        }
        // A <select>'s text is its options, not its name.
        const text = tag === 'SELECT' ? '' : shownText(el).replace(/\s+/g, ' ').trim();
        if (text && text.length <= 80) return text;
        const title = el.getAttribute('title') || '';
        if (title.trim()) return title.trim();
        const name = el.getAttribute('name') || '';
        if (name.trim()) return name.trim();
        return el.getAttribute('id') || '';
    }
    function bestLocator(el) {
        const id = el.getAttribute('id');
        if (id) return '#' + CSS.escape(id);
        // The attribute the element has, its value a CSS string: a quote in
        // it ended the selector, and data-test-id was written as data-testid.
        for (const attr of ['data-testid', 'data-test-id']) {
            const v = el.getAttribute(attr);
            if (v) return '[' + attr + '=' + JSON.stringify(v) + ']';
        }
        const label = bestLabel(el).slice(0, 60);
        if (label) return 'text=' + label;
        const name = el.getAttribute('name');
        if (name) return '[name=' + JSON.stringify(name) + ']';
        return (el.tagName || '').toLowerCase();
    }
    function elementRole(el) {
        const role = (el.getAttribute('role') || '').toLowerCase();
        if (role) return role;
        const tag  = (el.tagName || '').toUpperCase();
        const type = (el.getAttribute('type') || '').toLowerCase();
        if (tag === 'BUTTON' || type === 'submit' || type === 'button') return 'button';
        if (tag === 'A') return 'link';
        if (tag === 'INPUT' && type === 'checkbox') return 'checkbox';
        if (tag === 'INPUT' && type === 'radio') return 'radio';
        if (tag === 'SELECT') return 'combobox';
        // A <summary> opens its <details>, and a range input is a slider:
        // gryf's menu button was missing from the map, and its volume
        // sliders were textboxes.
        if (tag === 'SUMMARY') return 'button';
        if (tag === 'INPUT' && type === 'range') return 'slider';
        if (tag === 'TEXTAREA' || tag === 'INPUT') return 'textbox';
        return (tag || '').toLowerCase();
    }
    function isInteractive(el) {
        const tag  = (el.tagName || '').toUpperCase();
        const type = (el.getAttribute('type') || '').toLowerCase();
        if (['BUTTON', 'SELECT', 'TEXTAREA', 'SUMMARY'].includes(tag)) return true;
        if (tag === 'INPUT' && type !== 'hidden') return true;
        if (tag === 'A' && el.getAttribute('href') !== null) return true;
        const role = (el.getAttribute('role') || '').toLowerCase();
        return ['button','link','checkbox','radio','combobox','switch','menuitem',
                'tab','option','menuitemcheckbox','menuitemradio'].includes(role);
    }

    const LANDMARK_ROLES = new Set(['form','navigation','search','banner','contentinfo',
                                    'complementary','main','region','dialog','alertdialog']);
    // A landmark made by its role is named by the role, as one made by its
    // tag is by the tag: Freetter's window, a <div role="dialog">, was
    // "Div: Підтвердження".
    const ROLE_KIND = { dialog: 'Dialog', alertdialog: 'Dialog', navigation: 'Nav', banner: 'Header',
                        contentinfo: 'Footer', complementary: 'Aside', main: 'Main', form: 'Form',
                        search: 'Search', region: 'Section' };
    const LANDMARK_TAGS  = new Set(['FORM','NAV','HEADER','FOOTER','ASIDE','MAIN','DIALOG',
                                    'SECTION','ARTICLE']);

    function groupLabel(container) {
        const al = container.getAttribute('aria-label') || '';
        if (al.trim()) return al.trim();
        const lby = container.getAttribute('aria-labelledby') || '';
        if (lby) {
            const ref = document.getElementById(lby);
            if (ref) return (ref.innerText || ref.textContent || '').trim();
        }
        if (container.tagName === 'FIELDSET') {
            const legend = container.querySelector('legend');
            if (legend) return legend.innerText.trim();
        }
        // A heading of the container's own, not one inside a card or a
        // section within it: on books.toscrape the section holding the
        // catalogue and its pager was named after the first book.
        for (const h of container.querySelectorAll('h1,h2,h3,h4,h5,h6')) {
            if (nearestLandmark(h) !== container) continue;
            if (h.innerText.trim()) return h.innerText.trim().slice(0, 60);
        }
        const id = container.getAttribute('id') || '';
        if (id) {
            const lbl = document.querySelector('label[for="' + CSS.escape(id) + '"]');
            if (lbl) return lbl.innerText.trim();
        }
        return '';
    }

    function isLandmark(node) {
        const tag  = (node.tagName || '').toUpperCase();
        const role = (node.getAttribute('role') || '').toLowerCase();
        return LANDMARK_TAGS.has(tag) || LANDMARK_ROLES.has(role);
    }

    function nearestLandmark(el) {
        for (let node = el.parentElement; node && node !== document.body; node = node.parentElement) {
            if (isLandmark(node)) return node;
        }
        return null;
    }

    // cardCount is how many cards node is one of: landmarks of its tag and
    // class side by side, or each alone in a wrapper side by side (an <li>
    // per <article>). A catalogue's twenty product cards were twenty groups
    // of a title and an "Add to basket" each.
    function cardCount(node) {
        const key = n => n.tagName + '|' + (typeof n.className === 'string' ? n.className.trim() : '');
        const want = key(node);
        for (const up of [node.parentElement, node.parentElement && node.parentElement.parentElement]) {
            if (!up) continue;
            let same = 0;
            for (const child of up.children) {
                if (key(child) === want || (child.children.length === 1 && key(child.firstElementChild) === want)) same++;
            }
            if (same >= 3) return same;
        }
        return 0;
    }

    // A group is the nearest landmark holding the element. Cards are folded
    // into the landmark around them, one group named with their count, in
    // which a label every card has ('Add to basket') is listed once.
    function resolveGroup(el) {
        let cards = 0;
        for (let node = el.parentElement; node && node !== document.body; node = node.parentElement) {
            if (!isLandmark(node)) continue;
            if (!cards) {
                const n = cardCount(node);
                if (n) {
                    cards = n;
                    continue;
                }
            }
            const tag = (node.tagName || '').toUpperCase();
            const label = groupLabel(node);
            const kind = ROLE_KIND[(node.getAttribute('role') || '').toLowerCase()] ||
                         tag.charAt(0) + tag.slice(1).toLowerCase();
            const name = label ? kind + ': ' + label : kind;
            return cards ? name + ' — ' + cards + ' cards' : name;
        }
        return cards ? 'Page — ' + cards + ' cards' : 'Page';
    }

    const seen   = new WeakSet();
    const groups = {};

    const SELECTOR =
        'button, a[href], input:not([type=hidden]), select, textarea, summary, ' +
        '[role="button"], [role="link"], [role="checkbox"], [role="radio"], ' +
        '[role="combobox"], [role="switch"], [role="menuitem"], [role="tab"]';

    function processElement(el, inShadow) {
        if (seen.has(el) || isHidden(el)) return;
        if (!isInteractive(el)) return;
        if (unreachable(el)) return;
        seen.add(el);
        const label = bestLabel(el);
        if (!label) return;
        const role     = elementRole(el);
        const locator  = bestLocator(el);
        const tag      = (el.tagName || '').toLowerCase();
        const editable = ['textbox','combobox'].includes(role) ||
                         tag === 'textarea' ||
                         (tag === 'input' && !['checkbox','radio','button','submit','image'].includes(
                             (el.getAttribute('type') || '').toLowerCase()));
        const group    = resolveGroup(el);
        const suffix   = inShadow ? ' [shadow]' : '';
        if (!groups[group + suffix]) groups[group + suffix] = [];
        groups[group + suffix].push({ role, label, locator, tag, editable });
    }

    function scanRoot(root, inShadow) {
        for (const el of root.querySelectorAll(SELECTOR)) {
            processElement(el, inShadow);
        }
        for (const el of root.querySelectorAll('*')) {
            if (el.shadowRoot) scanRoot(el.shadowRoot, true);
        }
    }

    scanRoot(document, false);
    return JSON.stringify(groups);
}`

// FullElement represents one interactive element from a full-page scan.
type FullElement struct {
	Role     string `json:"role"`
	Label    string `json:"label"`
	Locator  string `json:"locator"`
	Tag      string `json:"tag"`
	Editable bool   `json:"editable"`
}

// BuildHuntFull generates a draft .hunt file from grouped full-page scan results.
// Groups from Shadow DOM roots are annotated with [shadow].
func BuildHuntFull(url string, groups map[string][]FullElement) string {
	lines := []string{
		fmt.Sprintf("@context: Auto-generated full scan for %s", url),
		"@title: scan-full-draft",
		"",
		fmt.Sprintf("STEP 1:\n    NAVIGATE to %s", url),
		"",
		"STEP 2:\n    WAIT 2",
		"",
	}

	step := 3
	seen := make(map[string]bool)

	// Stable group order: Page first, then alphabetically.
	groupNames := make([]string, 0, len(groups))
	for g := range groups {
		groupNames = append(groupNames, g)
	}
	sort.Slice(groupNames, func(i, j int) bool {
		if groupNames[i] == "Page" {
			return true
		}
		if groupNames[j] == "Page" {
			return false
		}
		return groupNames[i] < groupNames[j]
	})

	for _, groupName := range groupNames {
		els := groups[groupName]
		if len(els) == 0 {
			continue
		}
		lines = append(lines, fmt.Sprintf("# ── %s ──", groupName), "")
		for _, el := range els {
			if !isUseful(el.Label, el.Role) {
				continue
			}
			key := el.Role + "|" + strings.ToLower(el.Label)
			if seen[key] {
				continue
			}
			seen[key] = true

			action := mapToStep(el.Role, el.Label)
			lines = append(lines, fmt.Sprintf("STEP %d:\n    %s", step, action))
			lines = append(lines, "")
			step++
		}
	}

	lines = append(lines, "DONE.")
	return strings.Join(lines, "\n") + "\n"
}

// ScanPageFull opens url in a browser, runs the full-page grouped DOM scanner
// (including Shadow DOM), and returns elements grouped by semantic region.
// browserName selects the engine ("" = chromium).
func ScanPageFull(ctx context.Context, url string, headless bool, browserName string) (map[string][]FullElement, error) {
	url = utils.WithScheme(url)

	opts := browser.DefaultLaunchOptions()
	opts.Browser = browserName
	opts.Headless = headless
	proc, err := browser.Launch(ctx, opts)
	if err != nil {
		return nil, fmt.Errorf("launch browser: %w", err)
	}
	defer proc.Close()

	b := browser.Connect(proc.Endpoint())
	page, err := b.FirstPage(ctx)
	if err != nil {
		return nil, fmt.Errorf("connect to page: %w", err)
	}
	defer page.Close()

	if err := page.Navigate(ctx, url); err != nil {
		return nil, fmt.Errorf("navigate: %w", err)
	}
	_ = page.Wait(ctx, 2*time.Second)
	_ = page.WaitForLoad(ctx)

	return ScanCurrentPageFull(ctx, page)
}

// ScanCurrentPageFull runs the full-page scan against an already-connected
// Page. Use when you've already navigated (typically because the page is
// being driven through an existing CDP session) and just want the
// landmark-grouped element map for the page that's currently visible.
//
// Same return shape as ScanPageFull, but with no Chrome lifecycle and no
// navigation — strictly a JS probe on whatever's loaded right now.
func ScanCurrentPageFull(ctx context.Context, page browser.Page) (map[string][]FullElement, error) {
	raw, err := page.EvalJS(ctx, FULL_SCAN_JS)
	if err != nil {
		return nil, fmt.Errorf("full scan js: %w", err)
	}

	groups := make(map[string][]FullElement)
	if err := decodeScan(raw, &groups); err != nil {
		return nil, fmt.Errorf("full scan js: %w", err)
	}
	return groups, nil
}

// ScanPageFullCDP runs the full-page scan against an external browser via its
// endpoint — a CDP HTTP endpoint for Chromium, a BiDi WebSocket URL for
// Firefox — without launching or navigating. Attaches to the first available
// page and probes whatever's currently loaded.
//
// This is the integration entry point for callers (OS-Manul, IDE
// extensions, …) that own the browser lifecycle themselves and want the
// landmark map of the page their user is looking at right now.
func ScanPageFullCDP(ctx context.Context, cdpEndpoint string) (map[string][]FullElement, error) {
	if cdpEndpoint == "" {
		return nil, fmt.Errorf("scan: cdp endpoint required")
	}
	b := browser.Connect(cdpEndpoint)
	page, err := b.FirstPage(ctx)
	if err != nil {
		return nil, fmt.Errorf("scan: connect to page at %q: %w", cdpEndpoint, err)
	}
	defer page.Close()
	return ScanCurrentPageFull(ctx, page)
}

// RunFull is the entry point for `manul scan --full <URL>`.
func RunFull(ctx context.Context, url, outputFile string, headless bool, browserName string) error {
	fmt.Printf("\n🔍 Manul Full Scanner — scanning %s\n", url)
	fmt.Printf("   Headless: %v\n", headless)

	groups, err := ScanPageFull(ctx, url, headless, browserName)
	if err != nil {
		return err
	}
	total := 0
	for _, els := range groups {
		total += len(els)
	}
	fmt.Printf("   Found %d interactive element(s) in %d group(s) before dedup/filter.\n", total, len(groups))

	huntText := BuildHuntFull(url, groups)

	absOut, _ := filepath.Abs(outputFile)
	_ = os.MkdirAll(filepath.Dir(absOut), 0755)
	if err := os.WriteFile(absOut, []byte(huntText), 0644); err != nil {
		return fmt.Errorf("write output: %w", err)
	}

	fmt.Printf("\n✅ Draft saved → %s\n", absOut)
	fmt.Println(strings.Repeat("─", 60))
	fmt.Println(huntText)
	fmt.Println(strings.Repeat("─", 60))
	return nil
}

// Run is the entry point for `manul scan <URL>`.
func Run(ctx context.Context, url, outputFile string, headless bool, browserName string) error {
	fmt.Printf("\n🔍 Manul Scanner — scanning %s\n", url)
	fmt.Printf("   Headless: %v\n", headless)

	elements, err := ScanPage(ctx, url, headless, browserName)
	if err != nil {
		return err
	}
	fmt.Printf("   Found %d interactive element(s) before dedup/filter.\n", len(elements))

	huntText := BuildHunt(url, elements)

	absOut, _ := filepath.Abs(outputFile)
	_ = os.MkdirAll(filepath.Dir(absOut), 0755)
	if err := os.WriteFile(absOut, []byte(huntText), 0644); err != nil {
		return fmt.Errorf("write output: %w", err)
	}

	fmt.Printf("\n✅ Draft saved → %s\n", absOut)
	fmt.Println(strings.Repeat("─", 60))
	fmt.Println(huntText)
	fmt.Println(strings.Repeat("─", 60))
	return nil
}
