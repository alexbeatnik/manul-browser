(() => {
    // A document with no body — an SVG drawing, an XML file — has text to
    // read in its attributes still, and failed every VERIFY on it.
    let t = ((document.body && document.body.innerText) || "") + " ";
    // Every shadow root, however deep. document.querySelectorAll stops at the
    // first one, and a page built of web components nests them: archive.org
    // is app-root > collection-page > collection-browser > …, and the whole
    // of its text read as "skip to main content".
    const roots = [document];
    for (let i = 0; i < roots.length; i++) {
        roots[i].querySelectorAll('*').forEach(el => {
            if (el.shadowRoot) roots.push(el.shadowRoot);
        });
    }
    // Transparent is not shown. innerText leaves out display:none and
    // visibility:hidden but keeps opacity:0, and opacity is not inherited —
    // the text inside a faded-out block has an opacity of 1 of its own — so
    // VERIFY that 'X' is NOT present failed on text nobody could see. The
    // same bar as the snapshot's: under 0.01 is invisible.
    const transparent = (st) => parseFloat(st.opacity) < 0.01;
    const hidden = (el) => {
        const st = window.getComputedStyle(el);
        return st.display === 'none' || st.visibility === 'hidden' || transparent(st);
    };
    const faded = [];
    const inFaded = (el) => faded.some(f => f.contains(el));
    const sizes = new WeakMap();
    roots.forEach((root, i) => {
        if (i > 0) {
            // A shadow root's own text, a top-level child at a time:
            // innerText of an element covers what is below it in the same
            // tree. One that is not rendered answers with its textContent,
            // which for a <style> is CSS, so those are skipped.
            Array.from(root.children).forEach(c => {
                if (/^(STYLE|SCRIPT|TEMPLATE|LINK)$/.test(c.tagName) || hidden(c)) return;
                t += (c.innerText || "") + " ";
            });
        }
        root.querySelectorAll('*').forEach(el => {
            const st = window.getComputedStyle(el);
            sizes.set(el, parseFloat(st.fontSize));
            if (transparent(st) && !inFaded(el)) faded.push(el);
            if (st.display === 'none' || st.visibility === 'hidden' || inFaded(el)) return;
            if (el.title)       t += el.title + " ";
            if (el.value && typeof el.value === 'string') t += el.value + " ";
            if (el.placeholder) t += el.placeholder + " ";
            const ariaLabel = el.getAttribute && el.getAttribute('aria-label');
            if (ariaLabel) t += ariaLabel + " ";
            const ariaValText = el.getAttribute && el.getAttribute('aria-valuetext');
            if (ariaValText) t += ariaValText + " ";
        });
    });
    // Each transparent block takes its own text out once. Once, not every
    // occurrence: the same words shown elsewhere on the page stay present.
    const fold = (s) => s.replace(/\s+/g, ' ').trim().toLowerCase();
    // cut takes s out of text once, where it stands as words of its own. Its
    // first occurrence was taken wherever it was: a faded "in" cut "login" to
    // "log". innerText glues inline neighbours ("secret" + "visible" =
    // "secretvisible"), so a text of four letters or more is still taken where
    // it is glued when it stands nowhere on its own; a shorter one, inside a
    // word, is that word's.
    const wordChar = /[\p{L}\p{N}]/u;
    const cut = (text, s) => {
        let loose = -1;
        for (let from = 0; ;) {
            const at = text.indexOf(s, from);
            if (at < 0) break;
            const before = text[at - 1], after = text[at + s.length];
            if (!(before && wordChar.test(before)) && !(after && wordChar.test(after))) {
                return text.slice(0, at) + ' ' + text.slice(at + s.length);
            }
            if (loose < 0) loose = at;
            from = at + 1;
        }
        if (loose >= 0 && s.length >= 4) return text.slice(0, loose) + ' ' + text.slice(loose + s.length);
        return text;
    };
    t = ' ' + fold(t) + ' ';
    faded.forEach(el => {
        const s = fold(el.innerText || '');
        if (!s) return;
        t = cut(t, s);
    });
    // Text drawn at font-size 0 is not shown either: Allo writes "hex" into
    // its colour swatches that way. It goes text node by text node, as the
    // map's labels do, because a container at size 0 whose children set a
    // size of their own shows them; and only where innerText took the text
    // in, or the same words shown elsewhere would go instead.
    roots.forEach(root => {
        const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
        let node;
        while ((node = walker.nextNode())) {
            const p = node.parentElement;
            const size = p ? sizes.get(p) : undefined;
            if (size === undefined || isNaN(size) || size >= 1 || inFaded(p)) continue;
            if (p.checkVisibility && !p.checkVisibility()) continue;
            const s = fold(node.nodeValue || '');
            if (!s) continue;
            t = cut(t, s);
        }
    });
    // VERIFY finds text where a word begins: 'Рок' is not in «Уроки» (found
    // testing gryf). Where one element's text begins is such a place, and
    // innerText may have glued it to the word before: <button>Deep
    // button</button><span>inner clicked</span> reads "deep buttoninner
    // clicked", and 'inner clicked' is there. A mark (\u0001) goes where
    // the text of one node begins against a word in the one before, for
    // VERIFY to count as a word start; it reads the page without the marks.
    const lastWord = /[\p{L}\p{N}]+$/u, firstWord = /^[\p{L}\p{N}]+/u;
    const glued = new Set();
    roots.forEach(root => {
        const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
        let prev = '', node;
        while ((node = walker.nextNode())) {
            const p = node.parentElement;
            if (p && /^(STYLE|SCRIPT|NOSCRIPT|TEMPLATE)$/.test(p.tagName)) { prev = ''; continue; }
            const s = node.nodeValue || '';
            if (!s) continue;
            const a = prev.match(lastWord), b = s.match(firstWord);
            if (a && b) glued.add(a[0].toLowerCase() + '\u0001' + b[0].toLowerCase());
            prev = s;
        }
    });
    const marks = new Set();
    glued.forEach(pair => {
        const [before, after] = pair.split('\u0001'), word = before + after;
        for (let at = t.indexOf(word); at >= 0; at = t.indexOf(word, at + 1)) marks.add(at + before.length);
    });
    if (marks.size) {
        let out = '', from = 0;
        [...marks].sort((x, y) => x - y).forEach(i => { out += t.slice(from, i) + '\u0001'; from = i; });
        t = out + t.slice(from);
    }
    return t;
})()
