(scope, read) => {
    // The visible text where a VERIFY's NEAR, ON and INSIDE point. The
    // runtime chose the container, the row's text and the anchor on the
    // page's snapshot; scope names them by their registry ids. read is the
    // visible-text probe. The answer is {text, held, frames}, held being the
    // registry ids of what stands in that place, for a condition that asks
    // for an element there, and frames where the iframes in it start, for the
    // runtime to read them too; or {missing}, naming what the page does not
    // have.
    //
    // up, kids and deep walk open shadow roots as well.
    const up = (n) => n.parentElement || (n.getRootNode && n.getRootNode().host) || null;
    const kids = (n) => [...(n.shadowRoot ? n.shadowRoot.children : []), ...n.children];
    const deep = (n, out = []) => {
        for (const k of kids(n)) { out.push(k); deep(k, out); }
        return out;
    };
    const within = (el, box) => {
        for (let n = el; n; n = up(n)) if (n === box) return true;
        return box === document;
    };
    const hidden = (el) => {
        for (let n = el; n && n !== document; n = up(n)) {
            const st = getComputedStyle(n);
            if (st.display === 'none' || parseFloat(st.opacity) < 0.01) return true;
        }
        return false;
    };
    const undrawn = (el) => !!el.checkVisibility && !el.checkVisibility() && getComputedStyle(el).display !== 'contents';
    const found = (id) => {
        const el = (window.__manulReg || {})[id];
        return el && el.isConnected ? el : null;
    };
    const fold = (s) => (s || '').replace(/\s+/g, ' ').trim().toLowerCase();
    const WORD = /[\p{L}\p{N}]/u;
    const UNSHOWN = /^(STYLE|SCRIPT|NOSCRIPT|TEMPLATE)$/;

    // labelled is the innermost element that shows the label the step wrote:
    // the snapshot has no <strong> or <time>, and gave the box around one. It
    // is null for a box named by an attribute, as aria-label names a window.
    const labelled = (el, label) => {
        const shows = (n) => fold(n.innerText).includes(fold(label));
        if (!shows(el)) return WORD.test(el.innerText || '') ? null : el;
        for (let k = el; k; k = kids(k).find(shows)) el = k;
        return el;
    };
    // more reports whether box shows anything beside its label: a word or a
    // control.
    const CONTROL = 'input:not([type="hidden"]), select, textarea, button';
    const more = (box, label) => [box, ...deep(box)].some(el => {
        if ((label && within(el, label)) || UNSHOWN.test(el.tagName) || undrawn(el)) return false;
        if (el.matches(CONTROL) && !(label && within(label, el))) return true;
        return [...el.childNodes].some(n => n.nodeType === Node.TEXT_NODE && WORD.test(n.nodeValue));
    });

    // An item is one of several of its kind: a table's row, a list's entry,
    // an article, or a box with a sibling that has the same tags where this
    // one has the anchor, as product cards made of <div>s do. A cell is no
    // item: what is beside it in the row is the point of the row.
    const ITEM = 'tr, li, article, [role="row"], [role="listitem"], [role="article"]';
    const CELL = 'td, th, [role="cell"], [role="gridcell"]';
    const WINDOW = 'dialog, [role="dialog"], [role="alertdialog"], [aria-modal="true"]';
    const isItem = (box, anchor) => {
        if (box.matches(ITEM)) return true;
        if (box.matches(CELL) || !box.parentNode) return false;
        const path = [];
        for (let n = anchor; n && n !== box; n = up(n)) path.unshift(n.tagName);
        const has = (n, at) => at === path.length || kids(n).some(k => k.tagName === path[at] && has(k, at + 1));
        return [...box.parentNode.children].some(s => s !== box && s.tagName === box.tagName && !undrawn(s) && has(s, 0));
    };

    // near is what stands near the anchor, inside top: the item it is in, or
    // the window, whole; elsewhere what is within REACH pixels of it, the
    // distance past which an action's NEAR counts nothing either. A distance
    // alone would not do: the row above is as near as the row's own cells.
    const REACH = 500;
    const near = (anchor, label, top) => {
        let holdsMore = false;
        for (let box = anchor; box && box !== top; box = up(box)) {
            if (box.matches(WINDOW)) return [box];
            holdsMore = holdsMore || more(box, label);
            if (holdsMore && isItem(box, label || anchor)) return [box];
        }
        const a = (label || anchor).getBoundingClientRect();
        const gap = (r) => Math.hypot(Math.max(a.left - r.right, r.left - a.right, 0), Math.max(a.top - r.bottom, r.top - a.bottom, 0));
        const reach = (r) => Math.hypot(Math.max(a.left - r.left, r.right - a.right, 0), Math.max(a.top - r.top, r.bottom - a.bottom, 0));
        const parts = [];
        const collect = (el) => {
            const st = getComputedStyle(el), r = el.getBoundingClientRect(), drawn = r.width > 0 && r.height > 0;
            if (UNSHOWN.test(el.tagName) || st.display === 'none' || parseFloat(st.opacity) < 0.01 || (drawn && undrawn(el))) return;
            const whole = /^(INPUT|TEXTAREA|SELECT|IMG|I?FRAME)$/.test(el.tagName) ? gap(r) : reach(r);
            if (drawn && whole <= REACH && 'innerText' in el) { parts.push(el); return; }
            for (const n of [...(el.shadowRoot ? el.shadowRoot.childNodes : []), ...el.childNodes]) {
                if (n.nodeType === Node.ELEMENT_NODE) collect(n);
                if (n.nodeType !== Node.TEXT_NODE || st.visibility !== 'visible' || parseFloat(st.fontSize) < 1) continue;
                const range = document.createRange();
                range.selectNodeContents(n);
                const box = range.getBoundingClientRect();
                if (box.width > 0 && box.height > 0 && gap(box) <= REACH) parts.push(' ' + fold(n.nodeValue) + ' ');
            }
        };
        collect(top === document ? document.body || document.documentElement : top);
        return parts;
    };

    // ── Where the step points ──────────────────────────────────────────────

    let top = document;
    if (scope.inside) {
        top = found(scope.inside);
        if (!top) return { missing: 'inside' };
    }
    if (scope.row) {
        const anchor = found(scope.row);
        if (!anchor || !within(anchor, top)) return { missing: 'row' };
        // The innermost row that says more than the text it is known by,
        // which may stand in a small table of its own inside a cell.
        const label = labelled(anchor, scope.row_text);
        let row = null;
        for (let n = anchor; n && n !== top; n = up(n)) {
            if (n.tagName !== 'TR') continue;
            row = n;
            if (more(n, label)) break;
        }
        if (!row) return { missing: 'tr' };
        top = row;
    }
    // The same landmarks EXTRACT reads.
    const REGIONS = {
        header: 'header, nav, [role="banner"], [role="navigation"]',
        footer: 'footer, [role="contentinfo"]'
    };
    let parts = [top];
    if (scope.region) {
        const marks = deep(document).filter(el => el.matches(REGIONS[scope.region]) && !hidden(el));
        parts = top === document
            ? marks.filter(m => !marks.some(o => o !== m && within(m, o)))
            : parts.filter(p => marks.some(m => within(p, m)));
        if (!parts.length) return { missing: 'region' };
    }
    if (scope.near) {
        const anchor = found(scope.near);
        top = anchor && parts.find(p => within(anchor, p));
        if (!top) return { missing: 'near' };
        parts = near(anchor, labelled(anchor, scope.near_text), top);
    }

    // A container's own aria-label or title is its name, not text inside it.
    const text = parts.map(p => typeof p === 'string' ? p : hidden(p) ? '' : read(p, p !== top)).join(' ');
    const frames = [];
    for (const p of parts) {
        if (typeof p === 'string' || hidden(p)) continue;
        for (const f of [p, ...deep(p)]) {
            if (!/^I?FRAME$/.test(f.tagName || '')) continue;
            const r = f.getBoundingClientRect(), st = getComputedStyle(f);
            frames.push({
                x: r.left + f.clientLeft + (parseFloat(st.paddingLeft) || 0),
                y: r.top + f.clientTop + (parseFloat(st.paddingTop) || 0)
            });
        }
    }
    // Nor is the container one of the elements inside it.
    const places = new Set(parts);
    const inPlace = (el) => {
        for (let n = el; n; n = up(n)) if (places.has(n)) return true;
        return places.has(document);
    };
    const held = Object.entries(window.__manulReg || {})
        .filter(([, el]) => el !== top && el.isConnected && inPlace(el)).map(([id]) => Number(id));
    return { text, held, frames };
}
