(sel) => {
    // Returns the human-readable visible text of the page, case-preserved and
    // shadow-DOM aware. Unlike the visible-text presence probe, this is meant
    // for an agent (or LLM) to READ — so it keeps original casing and joins
    // shadow content rather than flattening everything for matching.
    //
    // sel is an optional CSS selector scoping extraction to one region; when
    // empty, the whole document body is used.
    //
    // A selector that matches nothing reads as nothing. It used to fall back
    // to the body, so asking for '#result' on a page without one returned the
    // whole page as if that were the result. A selector that cannot parse is
    // answered with an object, which no text can be mistaken for.
    sel = sel || "";

    let root = document.body;
    if (sel) {
        try {
            root = document.querySelector(sel);
        } catch (_) {
            return { invalidSelector: true };
        }
    }
    if (!root) return "";

    let t = root.innerText || "";
    // Append shadow-root text the flat innerText misses, from every shadow
    // root however deep: querySelectorAll does not enter one, and pages of
    // web components nest them. Each root's text is read a top-level child at
    // a time — innerText covers the rest of that tree — skipping <style> and
    // the like, whose innerText is their source when they are not rendered.
    const roots = [root];
    for (let i = 0; i < roots.length; i++) {
        roots[i].querySelectorAll('*').forEach(el => {
            if (el.shadowRoot) roots.push(el.shadowRoot);
        });
    }
    // Transparent text is not on the page for anyone reading it, and VERIFY
    // already says so: innerText keeps opacity:0, and opacity is not
    // inherited, so the topmost transparent elements are found and each one's
    // text taken out once. The same bar as VERIFY and the snapshot.
    const transparent = (st) => parseFloat(st.opacity) < 0.01;
    if (root.nodeType === 1 && transparent(getComputedStyle(root))) return "";
    const faded = [];
    const inFaded = (el) => faded.some(f => f.contains(el));
    const sizes = new WeakMap();
    if (root.nodeType === 1) sizes.set(root, parseFloat(getComputedStyle(root).fontSize));
    roots.forEach(r => r.querySelectorAll('*').forEach(el => {
        const st = getComputedStyle(el);
        sizes.set(el, parseFloat(st.fontSize));
        if (transparent(st) && !inFaded(el)) faded.push(el);
    }));
    roots.slice(1).forEach(sr => {
        const shadow = Array.from(sr.children)
            .filter(c => !/^(STYLE|SCRIPT|TEMPLATE|LINK)$/.test(c.tagName) && !faded.includes(c))
            .map(c => (c.innerText || "")).join(' ');
        if (shadow.trim()) t += "\n" + shadow;
    });
    // cut takes s out of text once, where it stands as words of its own, as
    // VERIFY's probe does. Its first occurrence was taken wherever it was: a
    // faded "in" cut "login" to "log". innerText glues inline neighbours, so
    // a text of four letters or more is still taken where it is glued when it
    // stands nowhere on its own; a shorter one, inside a word, is that word's.
    const wordChar = /[\p{L}\p{N}]/u;
    const cut = (text, s) => {
        let loose = -1;
        for (let from = 0; ;) {
            const at = text.indexOf(s, from);
            if (at < 0) break;
            const before = text[at - 1], after = text[at + s.length];
            if (!(before && wordChar.test(before)) && !(after && wordChar.test(after))) {
                return text.slice(0, at) + text.slice(at + s.length);
            }
            if (loose < 0) loose = at;
            from = at + 1;
        }
        if (loose >= 0 && s.length >= 4) return text.slice(0, loose) + text.slice(loose + s.length);
        return text;
    };
    // Once, case and lines kept: the same words shown elsewhere stay. A block
    // whose text is not found exactly as innerText laid it out stays too.
    faded.forEach(el => {
        const s = (el.innerText || "").trim();
        if (s) t = cut(t, s);
    });
    // Text drawn at font-size 0 is not shown either, and VERIFY and the map
    // already leave it out: Allo writes "hex" into its colour swatches that
    // way. Text node by text node, because a container at size 0 whose
    // children set a size of their own shows them.
    roots.forEach(r => {
        const walker = document.createTreeWalker(r, NodeFilter.SHOW_TEXT);
        let node;
        while ((node = walker.nextNode())) {
            const p = node.parentElement;
            const size = p ? sizes.get(p) : undefined;
            if (size === undefined || isNaN(size) || size >= 1 || inFaded(p)) continue;
            if (p.checkVisibility && !p.checkVisibility()) continue;
            const s = (node.nodeValue || "").replace(/\s+/g, " ").trim();
            if (s) t = cut(t, s);
        }
    });
    return t.replace(/\n{3,}/g, "\n\n");
}
