([target, hint, scope]) => {
    target = (target || '').toLowerCase();
    hint = (hint || '').toLowerCase();

    // extractFrom looks for the target in root and what is inside it: the
    // document, or the part of it a step's NEAR, INSIDE or ON points to.
    var extractFrom = function (root) {

        var ALL_TAGS = 'div, span, p, h1, h2, h3, h4, h5, h6, li, dd, dt, '
            + 'strong, b, i, em, label, a, button, td, th, article, section';
        var hintWords = hint ? hint.split(/\s+/).filter(function(w) { return w.length > 1; }) : [];

        // deepAll is querySelectorAll over the document and every open shadow
        // root in it, however deep. The strategies below read document only, and
        // a table inside a web component was not there.
        var shadowRoots = [root];
        for (var sr = 0; sr < shadowRoots.length; sr++) {
            shadowRoots[sr].querySelectorAll('*').forEach(function(el) {
                if (el.shadowRoot) shadowRoots.push(el.shadowRoot);
            });
        }
        // The root itself is looked at too, when it is an element: a row
        // INSIDE points to, a box around a NEAR anchor.
        var deepAll = function(sel) {
            var out = root !== document && root.matches(sel) ? [root] : [];
            shadowRoots.forEach(function(sr) {
                Array.prototype.push.apply(out, Array.from(sr.querySelectorAll(sel)));
            });
            return out;
        };
        var wordMatch = function(text, word) {
            if (word.length >= 5) return text.includes(word);
            // Not \b, which knows only the Latin letters: 'ціна' was a word
            // nowhere, and the column it names was never found.
            var re = new RegExp('(?<![\\p{L}\\p{N}_])' + word.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '(?![\\p{L}\\p{N}_])', 'iu');
            return re.test(text);
        };

        // ── Form controls ─────────────────────────────────────────────────────────
        // What a field holds is not text: it is in none of the nodes the strategies
        // below read. A filled input used to come back as its own label, or as
        // whichever nearby sentence happened to contain the word.
        var FIELDS = 'input, textarea, select, [contenteditable="true"], [role="textbox"], [role="searchbox"]';
        var NOT_TEXT_INPUTS = ['checkbox', 'radio', 'button', 'submit', 'reset', 'image', 'file', 'hidden'];
        var isField = function(el) {
            if (!el || !el.matches || !el.matches(FIELDS)) return false;
            return el.tagName !== 'INPUT' || NOT_TEXT_INPUTS.indexOf((el.type || '').toLowerCase()) < 0;
        };
        // An object, not a string: an empty field is still an answer, and an empty
        // string is how every other strategy says it found nothing.
        var fieldValue = function(el) {
            var v;
            if (el.tagName === 'SELECT') {
                // What is shown as selected, not the option's value attribute.
                v = Array.from(el.selectedOptions).map(function(o) {
                    return o.text.replace(/\s+/g, ' ').trim();
                }).join(', ');
            } else if (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA') {
                v = el.value;
            } else {
                v = (el.innerText || el.textContent || '').trim();
            }
            return { field: true, value: v == null ? '' : String(v) };
        };
        // "Customer name:" and "Email *" are the names "customer name" and "email".
        var asName = function(s) {
            return (s || '').replace(/\s+/g, ' ').trim().toLowerCase().replace(/[\s:*]+$/, '');
        };
        var fieldNames = function(el) {
            var names = ['aria-label', 'placeholder', 'title', 'name', 'id', 'data-qa', 'data-testid', 'data-test']
                .map(function(attr) { return el.getAttribute(attr); });
            Array.from(el.labels || []).forEach(function(lbl) {
                // A wrapping label's text includes its control's own: the options
                // of a <select>, the content of a <textarea>.
                var copy = lbl.cloneNode(true);
                Array.from(copy.querySelectorAll('input, select, textarea')).forEach(function(c) { c.remove(); });
                names.push(copy.textContent);
            });
            var scope = el.getRootNode();
            (el.getAttribute('aria-labelledby') || '').split(/\s+/).forEach(function(id) {
                var ref = id && scope.getElementById && scope.getElementById(id);
                if (ref) names.push(ref.textContent);
            });
            return names.map(asName).filter(Boolean);
        };
        var collectFields = function(root, out) {
            Array.from(root.querySelectorAll(FIELDS)).forEach(function(el) {
                if (isField(el) && el.getClientRects().length > 0) out.push(el);
            });
            Array.from(root.querySelectorAll('*')).forEach(function(el) {
                if (el.shadowRoot) collectFields(el.shadowRoot, out);
            });
            return out;
        };
        // A caption names the value; it is not part of it. "Price: $24.50" is
        // the value "$24.50" of 'Price', and <dt>Total</dt><dd>42</dd> the value
        // "42" of 'Total'. The whole text used to come back, caption and all.
        //
        // Only a caption that is the target, and only when the rest reads as a
        // value: after ':', '=' or a dash, or after a space when it starts like a
        // number or an amount. 'Manul' on "Manul Plush" is the text itself.
        var VALUE_START = /^[\d$\u20ac\u00a3\u20b4\u00a5+\-\u2212.,(]/;
        var afterCaption = function(text) {
            var lower = text.toLowerCase();
            if (!wanted || lower.indexOf(wanted) !== 0) return null;
            var rest = text.slice(wanted.length);
            var sep = rest.match(/^\s*[:=\u2014\u2013-]+\s*/);
            if (sep) {
                rest = rest.slice(sep[0].length).trim();
                return rest || null;
            }
            rest = rest.trim();
            if (rest && /^\s/.test(text.slice(wanted.length)) && VALUE_START.test(rest)) return rest;
            return null;
        };
        // An element that is the caption and nothing else, in a form that marks it
        // as one, gives the value beside it.
        var CAPTION_TAGS = ['DT', 'TH', 'LABEL'];
        var besideCaption = function(el, text) {
            if (asName(text) !== wanted) return null;
            var next = el.nextElementSibling;
            if (!next) return null;
            var marked = CAPTION_TAGS.indexOf(el.tagName) >= 0 || /:\s*$/.test(text) || next.tagName === 'DD';
            if (!marked) return null;
            if (isField(next)) return fieldValue(next);
            var v = (next.innerText || '').trim();
            return v || null;
        };
        // Text that turns out to be a field's label answers with the field.
        var textOrField = function(el) {
            var lbl = el.closest('label');
            if (lbl && isField(lbl.control)) return fieldValue(lbl.control);
            var text = el.innerText.trim();
            var beside = besideCaption(el, text);
            if (beside !== null) return beside;
            var after = afterCaption(text);
            return after !== null ? after : text;
        };

        // Strategy 0: a form control the target names outright. Ahead of the text
        // strategies because they would find the same words in its label.
        var wanted = asName(target);
        if (wanted) {
            var spellings = [wanted, wanted.replace(/ /g, '-'), wanted.replace(/ /g, '_'), wanted.replace(/ /g, '')];
            var fields = collectFields(root, []);
            for (var fi = 0; fi < fields.length; fi++) {
                var named = fieldNames(fields[fi]).some(function(n) { return spellings.indexOf(n) >= 0; });
                if (named) return fieldValue(fields[fi]);
            }

            // Strategy 0b: a field with no name of its own, captioned by the
            // element just before it — "<p>Number</p><input>", an unbound <label>,
            // or the table cell beside the one holding the field. The caption has
            // to be the target and nothing else, and to sit beside exactly one
            // field; anything looser belongs to the text strategies.
            var captions = deepAll(ALL_TAGS);
            for (var pi = 0; pi < captions.length; pi++) {
                var caption = captions[pi];
                // textContent is free; innerText costs a layout, so rule out by
                // length first.
                if ((caption.textContent || '').length > wanted.length + 200) continue;
                if (asName(caption.innerText) !== wanted) continue;
                var beside = caption.nextElementSibling;
                if (!beside) continue;
                var held = isField(beside) ? [beside] : collectFields(beside, []);
                if (held.length === 1) return fieldValue(held[0]);
            }
        }

        // Strategy 0c: any element the target names by its id or test id —
        // 'order-total' for <span id="order-total">. Only fields were read this
        // way; the id of a price, a status or a counter was looked for as text,
        // which it never is. The element's own text is the answer; it is split
        // from a caption only when the caption is the target itself (id 'total'
        // on "Total: $5" gives "$5", id 'summary-line' on "Subtotal: $55.00"
        // gives all of it).
        if (wanted) {
            var ids = [wanted, wanted.replace(/ /g, '-'), wanted.replace(/ /g, '_'), wanted.replace(/ /g, '')];
            var ATTRS = ['id', 'data-testid', 'data-qa', 'data-test'];
            var byId = null;
            (function walk(root) {
                if (byId) return;
                var all = root.querySelectorAll('*');
                for (var ii = 0; ii < all.length && !byId; ii++) {
                    var el = all[ii];
                    for (var ai = 0; ai < ATTRS.length; ai++) {
                        var v = (el.getAttribute(ATTRS[ai]) || '').toLowerCase();
                        if (v && ids.indexOf(v) >= 0 && el.getClientRects().length > 0) { byId = el; break; }
                    }
                    if (!byId && el.shadowRoot) walk(el.shadowRoot);
                }
            })(root);
            if (byId) {
                if (isField(byId)) return fieldValue(byId);
                if ((byId.innerText || '').trim()) return textOrField(byId);
            }
        }

        // A table drawn with ARIA roles is a table too: role=columnheader is its
        // <th>, role=cell its <td>. Without them "Chrome CPU" on a grid of divs
        // came back as the header row, which shares the word "CPU".
        var TABLES = 'table, [role="table"], [role="grid"], [role="treegrid"]';
        var HEADERS = 'th, [role="columnheader"]';
        var CELLS = 'td, [role="cell"], [role="gridcell"]';
        // Gather all header text once for column/row word splitting
        var allTables = deepAll(TABLES);
        // A row INSIDE points to is in a table it does not contain, and the
        // columns are named in that table's headers.
        if (!allTables.length && root !== document && root.closest(TABLES)) allTables = [root.closest(TABLES)];
        var allThTexts = [];
        allTables.forEach(function(t) {
            Array.from(t.querySelectorAll(HEADERS)).forEach(function(th) {
                allThTexts.push(th.innerText.toLowerCase().trim());
            });
        });

        // A row's cells as a grid: th and td alike, a colspan taking its columns.
        var rowCells = function(row) {
            return Array.from(row.children).filter(function(c) {
                return c.matches('td, th, [role="cell"], [role="gridcell"], [role="columnheader"], [role="rowheader"]');
            });
        };
        var columnOf = function(cell) {
            var col = 0;
            var row = cell.parentElement;
            if (!row) return 0;
            var cs = rowCells(row);
            for (var i = 0; i < cs.length && cs[i] !== cell; i++) col += cs[i].colSpan || 1;
            return col;
        };
        var cellAtColumn = function(row, col) {
            var at = 0;
            var cs = rowCells(row);
            for (var i = 0; i < cs.length; i++) {
                var span = cs[i].colSpan || 1;
                if (col >= at && col < at + span) return cs[i];
                at += span;
            }
            return null;
        };

        // Split target words into column-words (found in headers) and row-words (the rest)
        var classifyWords = function(words) {
            var colWords = [];
            var rowWords = [];
            for (var i = 0; i < words.length; i++) {
                var w = words[i];
                var isCol = allThTexts.some(function(th) { return wordMatch(th, w); });
                if (isCol) { colWords.push(w); } else { rowWords.push(w); }
            }
            return { col: colWords, row: rowWords };
        };

        // Strategy 1: Search table rows for word matches
        if (target) {
            var targetWords = target.split(/\s+/).filter(function(w) { return w.length > 2; });
            var classified = classifyWords(targetWords);
            // Use row-words for row matching; fall back to all targetWords if no row-words
            var searchWords = classified.row.length > 0 ? classified.row : targetWords;

            var rows = deepAll('tr, [role="row"]');
            var bestRow = null;
            var maxMatches = 0;
            var bestLen = Infinity;
            for (var ri = 0; ri < rows.length; ri++) {
                var rText = rows[ri].innerText.toLowerCase();
                // Skip header rows when we have row-specific search words
                var isHeader = rows[ri].querySelectorAll(HEADERS).length > 0 && rows[ri].querySelectorAll(CELLS).length === 0;
                if (isHeader && classified.row.length > 0) continue;
                var matches = 0;
                if (searchWords.length === 0) {
                    if (wordMatch(rText, target)) matches = 1;
                } else {
                    for (var wi = 0; wi < searchWords.length; wi++) {
                        if (wordMatch(rText, searchWords[wi])) matches++;
                    }
                }
                if (matches > maxMatches) {
                    maxMatches = matches;
                    bestLen = rText.length;
                    bestRow = rows[ri];
                } else if (matches === maxMatches && maxMatches > 0) {
                    if (rText.length < bestLen) { bestLen = rText.length; bestRow = rows[ri]; }
                }
            }
            // A row INSIDE pointed to is the row; the target names its column.
            if (root !== document && root.matches('tr, [role="row"]')) bestRow = root;
            if (bestRow) {
                var cells = Array.from(bestRow.querySelectorAll('td'));
                if (cells.length === 0) cells = Array.from(bestRow.querySelectorAll('[role="cell"], [role="gridcell"]'));
                if (cells.length > 1) {
                    // Try column header matching using column-words
                    var colSearchWords = classified.col.length > 0 ? classified.col : hintWords;
                    if (colSearchWords.length > 0) {
                        var table = bestRow.closest(TABLES);
                        if (table) {
                            // A column's header: in a row of headers, not the
                            // header a body row starts with. Its column is its
                            // place in its own row, colspans counted — not its
                            // place among all of the table's <th>, which a row
                            // header or a header over two columns shifted.
                            var ths = Array.from(table.querySelectorAll(HEADERS)).filter(function(th) {
                                var row = th.closest('tr, [role="row"]');
                                return row && row !== bestRow && row.querySelectorAll(CELLS).length === 0;
                            });
                            for (var hw = 0; hw < colSearchWords.length; hw++) {
                                for (var ti = 0; ti < ths.length; ti++) {
                                    if (wordMatch(ths[ti].innerText.toLowerCase(), colSearchWords[hw])) {
                                        var cell = cellAtColumn(bestRow, columnOf(ths[ti]));
                                        if (cell && !cell.matches(HEADERS)) return cell.innerText.trim();
                                    }
                                }
                            }
                        }
                    }
                    // Try hint-based cell matching
                    if (hint) {
                        var hintIdx = -1;
                        for (var hi = 0; hi < cells.length; hi++) {
                            if (cells[hi].innerText.toLowerCase().includes(hint)) { hintIdx = hi; break; }
                        }
                        if (hintIdx >= 0 && hintIdx + 1 < cells.length) return cells[hintIdx + 1].innerText.trim();
                        for (var hi2 = 0; hi2 < cells.length; hi2++) {
                            if (cells[hi2].innerText.toLowerCase().includes(hint)) return cells[hi2].innerText.trim();
                        }
                    }
                    // Try numeric/currency cell
                    for (var ci = 0; ci < cells.length; ci++) {
                        var ct = cells[ci].innerText.trim();
                        if (/[$\u20ac\u00a3%\u20b4]/.test(ct) || ct.includes('Rs.') || !isNaN(parseFloat(ct))) return ct;
                    }
                    return cells[cells.length - 1].innerText.trim();
                }
                if (cells.length === 1) return cells[0].innerText.trim();
                return bestRow.innerText.trim();
            }
        }
        // Strategy 2: hint-only with column resolution
        if (hintWords.length > 0) {
            var rows2 = deepAll('tr');
            for (var r2i = 0; r2i < rows2.length; r2i++) {
                var row = rows2[r2i];
                var cells2 = Array.from(row.querySelectorAll('td'));
                if (cells2.length < 2) continue;
                var rowText = cells2.map(function(c) { return c.innerText.toLowerCase(); }).join(' ');
                var table2 = row.closest('table');
                var ths2 = table2 ? Array.from(table2.querySelectorAll('th')) : [];
                var colWords = hintWords.filter(function(w) { return ths2.some(function(th) { return th.innerText.toLowerCase().includes(w); }); });
                var rowWords = hintWords.filter(function(w) { return colWords.indexOf(w) < 0; });
                if (rowWords.length > 0 && rowWords.every(function(w) { return rowText.includes(w); })) {
                    if (colWords.length > 0) {
                        var colIdx2 = -1;
                        for (var ti2 = 0; ti2 < ths2.length; ti2++) {
                            if (colWords.some(function(w) { return ths2[ti2].innerText.toLowerCase().includes(w); })) { colIdx2 = ti2; break; }
                        }
                        if (colIdx2 >= 0 && colIdx2 < cells2.length) return cells2[colIdx2].innerText.trim();
                    }
                    for (var ci2 = 0; ci2 < cells2.length; ci2++) {
                        var ct2 = cells2[ci2].innerText.trim();
                        if (/[$\u20ac\u00a3%\u20b4]/.test(ct2) || !isNaN(parseFloat(ct2))) return ct2;
                    }
                    return cells2[cells2.length - 1].innerText.trim();
                }
            }
        }
        // Strategy 2b: an element captioned by the target — "Order 1234",
        // <dt>Total</dt>. Ahead of the broad search, which takes the first
        // element that merely contains the word: 'Order' found the heading
        // "Order summary" above "Order 1234". The shortest caption wins.
        if (wanted) {
            var captioned = null, captionedLen = Infinity;
            var candidates = deepAll(ALL_TAGS);
            for (var cj = 0; cj < candidates.length; cj++) {
                var el = candidates[cj];
                if ((el.textContent || '').length > wanted.length + 200) continue;
                var t = (el.innerText || '').trim();
                if (!t || t.toLowerCase().indexOf(wanted) !== 0) continue;
                var v = besideCaption(el, t);
                if (v === null) v = afterCaption(t);
                if (v !== null && t.length < captionedLen) {
                    captioned = v;
                    captionedLen = t.length;
                }
            }
            if (captioned !== null) return captioned;
        }
        // Strategy 2c: a number written just before the target — "19 results.",
        // "1000 results - showing 1 to 20." on books.toscrape, "Showing 1 to 20
        // of 1,000 books". The broad search below took the element's last short
        // child for the value, and gave 20 for 1000. The shortest text wins.
        if (wanted) {
            var esc = wanted.replace(/[.*+?^${}()|[\]\\]/g, '\\$&').replace(/ /g, '\\s+');
            var counted = new RegExp('(?:^|[^\\p{L}\\p{N}.,])(\\d[\\d.,]*)\\s+' + esc + '(?![\\p{L}\\p{N}])', 'iu');
            var count = null, countLen = Infinity;
            var holders = deepAll(ALL_TAGS + ', form');
            for (var ck = 0; ck < holders.length; ck++) {
                var h = holders[ck];
                if ((h.textContent || '').length > wanted.length + 200) continue;
                var ht = (h.innerText || '').replace(/\s+/g, ' ').trim();
                var m = ht.match(counted);
                if (m && ht.length < countLen) {
                    count = m[1].replace(/[.,]+$/, '');
                    countLen = ht.length;
                }
            }
            if (count !== null) return count;
        }
        // Strategy 3: broad text search
        if (target) {
            var allEls = deepAll(ALL_TAGS);
            for (var ei = 0; ei < allEls.length; ei++) {
                var txt = (allEls[ei].innerText || '').trim().toLowerCase();
                if (!txt || txt.length > 200) continue;

                var matchAllWords = true;
                if (targetWords.length === 0) matchAllWords = false;
                for (var wi = 0; wi < targetWords.length; wi++) {
                    if (!txt.includes(targetWords[wi])) {
                        matchAllWords = false;
                        break;
                    }
                }

                if (txt === target || txt.includes(target) || matchAllWords) {
                    var kids = allEls[ei].querySelectorAll(ALL_TAGS);
                    var leafKids = Array.from(kids).filter(function(k) {
                        var kt = (k.innerText || '').trim().toLowerCase();
                        if (!kt) return false;
                        var kw = true;
                        for (var ki = 0; ki < targetWords.length; ki++) {
                           if (!kt.includes(targetWords[ki])) kw = false;
                        }
                        return kt.includes(target) || kw;
                    });
                    if (leafKids.length > 0) return textOrField(leafKids[leafKids.length - 1]);

                    // If the target matched the parent but no children had the target words,
                    // perhaps a child holds the value we want (like "3.3%").
                    // Return the text of the LAST child if it exists, otherwise the parent's text.
                    if (kids.length > 0) {
                        var lastChildText = (kids[kids.length - 1].innerText || '').trim();
                        if (lastChildText && lastChildText.length < 50) return lastChildText;
                    }

                    return textOrField(allEls[ei]);
                }
            }
        }
        return '';
    };

    if (!scope) return extractFrom(document);

    // NEAR, INSIDE and ON. The runtime resolved the container or row and the
    // anchor on the page's snapshot; the region is a landmark. What is not
    // where they point is not the answer, so nothing here falls back to the
    // whole page: EXTRACT 'Price' NEAR 'Manul Plush' read the first price on
    // the page, and INSIDE a container that does not exist passed.
    var byXPath = function (xp) {
        return document.evaluate(xp, document, null, XPathResult.FIRST_ORDERED_NODE_TYPE, null).singleNodeValue;
    };
    var roots = scope.roots || [];
    var bases = roots.map(byXPath).filter(Boolean);
    if (roots.length && !bases.length) return '';
    var REGIONS = {
        header: 'header, nav, [role="banner"], [role="navigation"]',
        footer: 'footer, [role="contentinfo"]'
    };
    var regionSel = REGIONS[scope.region || ''];
    if (regionSel) {
        bases = bases.length
            ? bases.filter(function (b) { return b.closest(regionSel); })
            : Array.from(document.querySelectorAll(regionSel));
        if (!bases.length) return '';
    } else if (!bases.length) {
        bases = [document];
    }
    // NEAR: the nearest box around the anchor that holds the target, from
    // the anchor outwards, inside each base.
    var tries = bases;
    if (scope.near) {
        var anchor = byXPath(scope.near);
        if (!anchor) return '';
        tries = [];
        bases.forEach(function (base) {
            if (base !== document && !base.contains(anchor)) return;
            for (var n = anchor; n; n = n.parentElement) {
                tries.push(n);
                if (n === base) break;
            }
        });
    }
    for (var ti = 0; ti < tries.length; ti++) {
        var got = extractFrom(tries[ti]);
        if (got !== '') return got;
    }
    return '';
}
