# CLAUDE.md

Working notes for this repository. Behavioural coding guidance lives in
[`core/CLAUDE.md`](core/CLAUDE.md); this file is about *Manul specifically*.

## What this is

One engine, written once, in Go. Everything else drives it.

```
core/            The engine. The only implementation of scoring, DSL and CDP.
spec/            Contracts + the stdio session protocol. Source of truth.
bindings/python/ Thin client: ships the binary, speaks the protocol.
conformance/     Fixtures every path must agree on. (not started)
```

The repository exists because the engine was previously written twice, in Go and
Python, and they drifted: eight of nine shared contracts had diverged by the time
they were merged. **Do not reintroduce a second implementation.** If a binding
needs behaviour the engine lacks, add a protocol command in `core/` — never a
local implementation in the binding.

Neither predecessor is in the working tree, and nothing outside this paragraph
refers to them. Their history is still an ancestor of `main`, so a file can be
read back without a network round-trip: `git show 5e0c5db:legacy/python/...`
(`5e0c5db` grafted it in; `c894906` is the final upstream Python commit).

## Commands

```bash
cd core && go build ./... && go test -short ./...      # engine
cd core && gofmt -l . && go vet ./...                  # both are CI gates
cd bindings/python && python -m pytest tests/ -q       # binding (no Chrome needed)
```

The Python tests run against a fake engine that speaks the protocol, so they
need neither Chrome nor a compiled binary and finish in about a second.

What needs a real browser is in `core/e2e`, behind a build tag:

```bash
cd core && go test -tags e2e -timeout 30m ./e2e/         # Chrome and Firefox, whichever are installed
cd core && MANUL_E2E_BROWSERS=firefox go test -tags e2e ./e2e/
```

It builds `manul`, serves `e2e/testdata/site` from two local origins and runs
every hunt in `e2e/testdata/hunts` through the CLI; CI runs it on both browsers.
Both browsers take eight to ten minutes, which is go test's default limit for a
test binary: without `-timeout` the run is killed partway, every test so far
passed, as 0.2.1's first CI run was. A single browser fits in it.
A hunt that must fail says so with `# expect-fail: <text>`, and one whose PRINT
output matters with `# expect-output: <text>`. `# config: {…}` gives it a
`manul.config.json` of its own, and `# only: chromium` keeps it to one browser.
Every hunt there was checked to
fail on the engine before its fix — a fixture the old engine passes proves
nothing. A bug found on a live site gets its smallest local page here.

## Invariants

**stdout is the protocol.** In `manul serve`, stdout carries NDJSON and nothing
else. Every log goes to stderr. One stray `fmt.Println` breaks every client.

**Contracts describe shipped behaviour.** `spec/contracts/*.md` are not design
documents. Changing what the engine does means changing the contract in the same
commit. Each file embeds a JSON block that must stay parseable — check it.

**Bindings own process lifecycle and typing, nothing else.** No scoring, no DSL
parsing, no CDP framing, no probe JavaScript.

**Two protocols, one engine.** Chromium is driven over CDP (`pkg/cdp`), Firefox
over WebDriver BiDi (`pkg/bidi`) — Firefox removed CDP in version 141, so this
is not a preference. Everything above the transport is shared, and the in-page
JavaScript lives in `pkg/pagejs` precisely so the two backends cannot grow
their own dialects of FILL or CHECK. A behaviour that belongs to the page goes
there; only framing belongs in `pkg/cdp` or `pkg/bidi`.

**MCP is a protocol front too, and a program of its own.** `manul-mcp`
(`cmd/manul-mcp`, `pkg/mcp`) serves six tools; like `serve` it decides nothing
about scoring, the DSL or the browser, and stdout is its protocol. It carries
no engine: each browser session is a `manul serve --stdio` child that it
speaks the session protocol to (`pkg/mcp/engine.go`), as the bindings do, and
it renders the answers with `pkg/outcome`, a leaf that `pkg/agent` aliases.
That is the point of it — an organisation's policy may block an MCP server,
and it took the engine built into it along — so `cmd/manul-mcp`'s tests fail
when it is built with any package of the repository but `pkg/mcp`,
`pkg/outcome` and `pkg/utils`, and when `manul` is built with `pkg/mcp`.
What the MCP server needs from the engine is a protocol command or argument,
never an import; `manul mcp` only says where the server went. Its tests
hold `tools/list` to the tools block of `MANUL_MCP_CONTRACT.md`, so a tool
changed in one and not the other fails `go test`. `suite_guide` returns
`pkg/mcp/suite_guide.md`, compiled in: how to build a test suite, with a
whole example project whose files are fenced with their paths. The unit tests
parse every one of them and check its config keys; `e2e` runs the project
against `examples/quickstart/site`. Changing the DSL, the CLI or the config in
a way the guide describes fails one of those, which is the point.

**A declared verb must be executable.** `pkg/runtime` carries a guard test that
walks every `CommandType` and fails on "not yet implemented". `WAIT FOR` and
`HIGHLIGHT` both shipped declared-but-dead; that is what the guard is for.

## Traps that have already cost time

**`EvalJS` is not uniform.** Numbers, booleans and objects come back as JSON;
**strings come back as bare, unquoted bytes**. `json.Unmarshal` on a string
result fails. Swallowing that error turns every string the page produced into
`null`. Use `decodeEvalResult` in `pkg/serve`, or compare the raw bytes.

**The scorer always ranks something.** "A top candidate exists" is not "the
target is present" — a nonsense label still returns a best guess. Anything
asking *is this on the page* must compare against `ThresholdAmbiguous`, the bar
the rest of the engine uses. Without it, a wait for a missing element passes on
the first poll.

The threshold is not enough on its own once a type hint is involved: the hint
and the tag together score 0.30 with no text in common, so "the 'Delete' button"
clears the bar against any button. Anything about to *act* on a winner asks
`scorer.MatchesQuery` first — the one question a score cannot answer.

**Reverse calls are strictly nested.** While the engine waits for a handler's
reply it serves only `page.eval` and `page.url`. Anything else would re-enter
the step currently executing, so it is refused rather than deadlocking. A
handler must not call `session.map()`.

**A JavaScript dialog blocks the page, and nothing was listening.** `alert()`
stops the page's only thread until something answers it. Over CDP Chrome only
announces a dialog to a client that enabled the Page domain, so the click that
opened one never returned and neither did any step after it — no error, no
timeout. Firefox dismissed dialogs on its own, which hid this there and made
`confirm` answer Cancel. Both now accept: `cdp.AcceptDialogs` on every page
connection, `unhandledPromptBehavior` in `session.new`.

**A headless Chrome page is not focused.** `element.focus()` moves
`activeElement` and fires nothing; the first real mouse press then focuses the
page and every owed focus handler runs in the middle of that click. A date
picker opened under the cursor and took the click meant for the button beneath
it. `cdp.EmulateFocus` is what makes focus happen when the engine asks for it.

**Chrome accepts a relative upload path and then stops answering.**
`DOM.setFileInputFiles` with `avatar.png` succeeds; the *next* command, whatever
it is, never returns, and the process then resists being killed. Firefox refuses
the path outright. `resolveUploadPath` makes it absolute before any browser
sees it.

**Chrome reports a failed navigation as a success.** `Page.navigate` answers
without error for a host that does not resolve; the failure is the `errorText`
field of the reply, and the tab is left on `chrome-error://`. Firefox fails the
command itself. `cdp.Navigate` reads the field so both do.

**`net::ERR_ABORTED` is not always a download.** It was let pass as one. An
Electron view that refuses an address answers the same, and so does a 204;
`isDownload` in the reply tells them apart, and the document still being the
marked one tells a cancelled navigation from one another took over.

**The first page a browser lists changes.** Once an Electron app has opened a
second view, `/json/list` has it first in one run and second in the next. A
run took the first page for each hunt file, so in two runs of four it moved
to the other page halfway through the suite — and, with the trap above, its
`NAVIGATE` passed there. It looked like a reconnect to the wrong target; there
is no reconnect. `runSequential` keeps the tab id (`openTab`). For the same
reason SWITCH TO TAB fails when two pages the hunt did not open have the title
(`reachTab`), and does not take the first. A page in a browser context of its
own (`isolated`) is not shown the browser's other pages at all.

**Chrome refuses plain http on a fresh profile.** From Chrome 154 the
HTTPS-First balanced mode turns itself on, and an http-only site answers
`Page.navigate` with `net::ERR_BLOCKED_BY_CLIENT` — every `NAVIGATE` to such a
site failed. `chromeArgs` disables `HttpsFirstBalancedModeAutoEnable` and
`HttpsUpgrades` in the one `--disable-features` switch Chrome honours.

**A press without a move is not a click a page expects.** CDP's
`mousePressed` at a new point delivers `mouseenter` mid-press; a link that
replaces itself on hover took the press and lost the release, and nothing was
clicked, on Chromium only. Every CDP click moves the pointer first, as BiDi's
action sequence always did.

**Every displayed frame is entered, cross-origin ones too.** The snapshot,
text VERIFY and EXTRACT read every iframe of the page; `rt.pageFor(el)`
addresses an element's own frame, and coordinates it returns are the
top-level viewport's. What bit on the way:

- CDP announces existing execution contexts *while answering*
  `Runtime.enable`, and existing iframes while answering
  `Target.setAutoAttach`, so `FrameTracker` subscribes first and `settle`s
  before the first snapshot.
- Context 0 means "the default one" to `Runtime.evaluate`, so a frame without
  a context silently evaluated in the main document; `EvalJSInFrame` refuses.
- A cross-site iframe is an OOPIF: the page's session has no frame and no
  context for it. It is a flat session (`sessionId` on the one socket), and
  its context ids start at 1 like the page's — the tracker keys contexts by
  session. The page's session reports the frame as detached with reason
  `swap` when it moves out; that is not a removal.
- A cross-origin frame cannot place itself (`frameElement` is null), so it is
  measured from its parent: `DOM.getFrameOwner` on CDP, `contentWindow` on
  BiDi, which serializes to the frame's context id. `PlaceFrames` does all of
  a page's frames at once; one at a time cost seconds per step on a page with
  ads.
- Firefox does not deliver a top-level click into a cross-site frame — the
  step passed with nothing clicked. Sent to the frame's own context with its
  own coordinates, it arrives; `BiDiPage.routePoint` does that for every
  pointer action, and `routeFocus` for keys. Chrome routes input itself.
- MDN keeps its frames in a shadow root, where `querySelectorAll` and
  `elementFromPoint` do not look; the pagejs frame helpers walk open shadow
  roots.
- A node reference (CDP `objectId`, BiDi `sharedId`) belongs to the context it
  was taken in, so UPLOAD into a frame resolves the field there and sets the
  files on that frame's session or context.
- From the top, `elementFromPoint` over a same-origin frame is the `<iframe>`
  itself, so Firefox's HTML5-drag substitution never saw the draggable in
  it. The drag check descends into any frame (`routeAnyFrame`); the pointer
  only into cross-origin ones, which is all it needs.

**Firefox starts no HTML5 drag from WebDriver actions.** A pointer drag over
`draggable="true"` fired nothing the page listens for, however slowly it moved,
and DRAG passed with nothing moved; Chromium's mouse events do start one. The
BiDi backend dispatches the drag events itself for such a source
(`pagejs.HTML5DragAt`) and keeps the pointer for everything else.

**A click goes to coordinates, not to an element.** Whatever is on top at that
point receives it, and the step used to pass. `clickPoint` asks the page first
(`pagejs.CoveredBy`) and fails the step if something else would get the click.
What it cannot see is browser UI above the page: in a browser the engine did
not launch, the password manager's prompt after a sign-in took the clicks, and
CLICK passed with nothing clicked. `pointerAction` counts the pointer events
the element's document receives (a capture listener on window, not on the
element, which may replace itself under the pointer); none means a second try,
then a failed step.

What is at the point may also change between measuring it and pressing
there. The quickstart's slow page drops a line a second after it loads, and
once the fixed pauses were gone a click on 'Save settings' landed where the
button had been, about one run in four, and passed. The pointer watch is
armed with the element: a press whose target is not it (nor inside it,
around it, or its label) is stopped in the page, every event of it, and the
click is measured again and made where the element is now. A press on an
element no longer in the document goes through: that is the link that
replaces itself on hover. `moved.html` moves its button as the pointer
arrives.

**A click on what is in view must not scroll.** Every click centred its
element first, `scrollIntoView({block: 'center'})`, which scrolls whenever the
element is not already in the middle. The scroll event comes at the next
frame, and on Firefox, on a page as heavy as Freetter's, that was often after
the click. Freetter's menus close when anything scrolls, as most do, so the
account and the attach menus closed as they opened, and the next step found
nothing in them: five of 23 hunts, a different five each run.
`pagejs.ElementCenter` scrolls only what is not wholly in view (the viewport
and every scrolling box around it; in a frame, always), and after a scroll
waits a frame. An element in view whose centre is covered is centred by
`uncoveredCenter`, for a sticky header at the viewport's edge
(`sticky_cover.html`). `menu_scroll.html` fails if anything scrolls. In a fixture's script, a global
named `status` is `window.status`, a string: `status.textContent = …` does
nothing, and the hunt fails on every engine.

**A window covers the page, and the page under it still has buttons.**
Testing Freetter, a window (`<div role="dialog" aria-modal="true">`) over a
page made `inert` had a 'Поділитися' button, and so did the page; the step
chose the page's, and the click was covered by the window's backdrop, NEAR
text in the window or not. The snapshot probe and the map's scan now leave
out what a person cannot reach: anything in an `[inert]` subtree, and while a
modal is open, anything outside it that something covers — outside a native
modal `<dialog>` everything. Outside but on top stays: a component's menu
rendered at the end of `<body>`. `modal.html` has all three kinds of window.

**A command the browser never answers was waited for for ever.** A call
whose context had no deadline waited as long as the browser took, and a hung
Chrome kept `manul run` silent for seven minutes with `timeout` 8000 in the
config — that bounds the wait for an element, not a command. Every CDP and
BiDi call without a deadline of its own now waits `response_timeout` (30 s)
and fails with `cdp.ErrNoAnswer` / `bidi.ErrNoAnswer`; once one has, the
connection is quiet and the next calls on it wait a second until the browser
says anything, and a step stops polling (`browser.Unanswered`). Without the
quiet rule, the reads, screenshot and close after the failed step each waited
the whole timeout again. `hang.html` runs a script for ever.

The HTTP endpoint is a command too. `/json/version` and `/json/list` went
through `http.DefaultClient`, which has no timeout, on the run's context,
which has no deadline: a Chrome that took the connection and never answered
held a run for two and a half hours, and Ctrl+C then reported thirty failed
hunts that had never started. `cdp.getJSON` waits `response_timeout`; a run
launches an unanswering browser once more, then ends, and counts what it did
not reach as not run.

**A qualifier belongs to every action, and ends where the next begins.**
`parseQualifiers` ran after CLICK alone, so `FILL 'Email' with 'x' NEAR
'Billing'` put `x' NEAR 'Billing` in the value and NEAR on nothing; and NEAR
took the rest of the line, ON and all. Every action that finds an element
now passes its text through it, and a target or value ends at
`qualifierStart`. An unquoted FILL value is all value: `with see you on
Monday` must not become ON Monday. A qualifier may also come after the last
thing a line names: `EXTRACT 'Price' into {p} NEAR 'X'` set a variable called
"p} NEAR 'X'". A command that has no use for one refuses it (`checkScroll`).

**A connection shared by many lives as long as the browser, not as long as
the first caller.** `bidi.Dial` ties the socket to the context it was given,
which is right for a socket one caller owns. Firefox's is shared by every
page of the browser (`sharedConn`), and it was dialled with the context of
whoever asked first — `LaunchFirefox`'s, which bounds only the launch, or one
call's timeout — so that context ending closed it for all of them.
`bidi.ConnectShared` dials within the context and lives past it.

**A write to a socket the browser closed says nothing about the browser.**
After an attached Chrome restarted, the next CDP call wrote to the old socket
and failed with "cdp write: … use of closed network connection", which
manul-mcp's recovery did not recognise, so every step after failed the same
way. A failed write is now "cdp connection closed" (and "bidi …"), the words
everything that recovers from a lost browser listens for.

**A page that is leaving still says `complete`.** After a click, a sort
dropdown's change or Enter in a form, the old document keeps
`readyState === "complete"` until the new one's response arrives, so polling
readyState returns at once and the next step runs on the page that is going.
On a slow server FILL then typed into it and passed. `armNavigationWatch`
before the action and `settleNavigation` after it watch `beforeunload` instead,
which fires before the request is sent.

**A single-page app moves without leaving.** On YouTube, Enter in the search
box changes the address with `pushState` and asks the server for the results:
no new document, no `beforeunload`, `complete` throughout. The DOM did not
change at all for the 600 ms the request took, so waiting for it to go quiet
returns on the old page; the map after the step showed the search suggestions
and no results. Rozetka was the other way round: the request first, and the
address only when it answered, so the step returned on the old address; and
Add to cart leaves the address alone and still changes the total.
`settleNavigation` (`pkg/runtime/route.go`) waits for the `fetch`/XHR
requests the action started — those begun between `ArmNavigationWatch` and
`CloseActionWindow`, and any after the address moved, so a background poll
does not count — at most 5s, and then for 200 ms without a DOM change, at
most 1s. An action that started none and went nowhere waits for nothing. The
count (`pagejs.RequestWatchFunction`) is a preload script on every page,
`Page.addScriptToEvaluateOnNewDocument` and `script.addPreloadScript`: an
app that keeps the `fetch` it found at start-up, as ofetch does, never calls
one replaced later, and installed at the first step the count saw nothing.

**What the parser does not know, it must refuse.** `VERIFY that 'Error' does
not exist` lost the words it did not know and passed on a page that showed
"Error"; `VERIFY that Welcome is present`, with no quotes, looked for an empty
text and passed everywhere; `PRESS ArowDown` took anything for a key's name, and
Chromium answers a name it does not know with a keydown whose key is empty, and
no error. A VERIFY is read whole when the hunt is read (`checkVerifyLine`), a
key before anything is focused (`browser.KnownKey`), since it may come from a
variable. Firefox refuses an unknown key itself. A new form of VERIFY goes into
`checkVerifyLine` too, or it is an error.

**Several elements carry one name, and one of them has the focus.** `is focused`
asks the page what has the focus (`pagejs.Focused`) and then whether the target
names it; ranking the target first and asking whether the winner is focused
fails on the second of three 'Edit' buttons. Two ways to pass wrongly had to be
shut: a focused dialog carries the text of every button in it, and 'Dune' is
in "Dune: Part Two" as well as in "Dune 2 h 35 min", whose title is a `<b>` and
so no element of the snapshot (`rankFocused`). With `focused_selector` the class
alone decides, and it is often left behind: on the page under a card, in a menu
that is closed (`focus_class.html`). What is not shown or is covered does not
count.

**A fixed pause is paid on every page.** CLICK slept 500 ms before its
settle and FILL, PRESS, HOVER, SELECT, NAVIGATE and the other pointer actions
300 ms each, whether the page did anything or not; `CDPPage.Navigate` waited
another 500 ms for `readyState` to leave "complete", which a page that loads
at once never does. On a local site that was three quarters of a suite's
time, and Manul ran three times longer than the same suite on Playwright
(`examples/speed-bench`: 128 s against 41 s; 32 s without the pauses). What an action sets off is waited for by
`settleNavigation`, which gives it `actionGrace` (50 ms) to start; what the
next step looks for is waited for by that step. A pause added "for the page
to react" is waste on every page that already has.

**An element's properties are whatever it says they are.** The snapshot
read `el.selected || …`, `el.checked`, `el.disabled` and `el.value` as if every
element were a native control. YouTube's tabs keep the index of the selected
tab in `selected`; after a click on 'Videos' it was 1, the probe sent
`is_selected: 1`, the whole snapshot failed to decode, and every step on the
page failed with "cannot unmarshal number … of type bool". The probe now sends
`=== true` for flags and strings for `value`, `type` and `id`, and
`ParseProbeResult` decodes element by element, so one that still does not fit
costs only itself.

**A map has no order.** The `pages/` registry walked its patterns with
`range` over a map, so two keys that both matched an address named it at
random: `/login/sso` was "Login" 156 times in 200 and "Single sign-on" 44.
`lookup` now takes the longest matching key, and the first in byte order of
keys as long. Any "best of" over a Go map needs a tie-break that is not the
iteration order.

**A failure message is advice a model follows.** `DescribeForLLM` told the
model that a label "was probably made up" and to "NOT retry", and that a target
it could not find was "too vague". On Comfy the label had come from map and the
page changed it; on YouTube 'All' was a precise label, only absent. Both
messages sent the model the wrong way. They now say what happened (nothing was
done), what usually causes it (the page changed since map; something is not
open yet; the text is not on the page as written) and which page is open. The
runtime's raw errors stay as they are — `core/AGENTS.md` keeps them stable for
consumers that match on them — and the wording lives only in `pkg/agent`.

**A word inside another word is not a match.** Every comparison of a query
with text was `strings.Contains`, so on YouTube `CLICK the 'All' tab`, on a
page with no such tab, clicked the search box — it held "… in a small town" —
and passed. `containsWord` in `pkg/scorer` finds the query where a word
begins, which keeps the forms a word grows into ('Product' → "Products",
'товар' → "товари") and drops the ones it hides in. Han, kana and the
Southeast Asian scripts have no spaces and so no word starts; there any
character begins one. A test that passed because "a" was inside "change" had
to be told what it was really checking.

The end of a match matters too: 'All' scored 0.21 against "Allow cookies" and
the same against "Allergy info", a tie above the bar at which ties are refused,
so the cookie banner got the click. A match may end inside a word only when
the query's last word has four letters or more — a stem: 'Product' →
"Products", 'Work' → "Workshop" — and a number never runs on into a longer one.
VERIFY takes the start rule and the number one, not the end rule: 'Рок' is
not in «Уроки», 'Work' is in "Workshop". Its page text is innerText, which
glues neighbouring inline elements ("Deep button" + "inner clicked" = "Deep
buttoninner clicked"), and the frame hunts failed the moment it required a
word start on that text alone. The visible-text probe marks (`\x01`) where
one text node begins against a word of the one before it, and `pageShows`
counts a mark as a word start and reads the text without them; anything
that shows the page text strips them (`glueMark`).

Numbers are glued the same way: a '+10' beside a clock reads "+100:00 / 35:00",
and the digit rule did not look at the mark, so '0:00 / 35:00' was not on the
page and its `is NOT present` passed. Looking at it is not enough. The probe
marks every place where the glued word stands, and a pager's `1` and `2` side
by side would part each "12" on the page: 'Cart: 1' on "Cart: 12". A mark
between two digits goes only where the text around it is the same too, and not
between digits drawn one to an element with no gap (`glued_numbers.html`).

**The same words are not the same name.** Word overlap counted the words of a
query wherever they stood, so "Order change log" scored for 'Change order' what
"Change order now" did, and document order gave the click to the first. In a
label it was worse: the phrase scored 0.5 and its words anywhere 0.6.
`orderFactor` puts the phrase first, then words with others between them, then
another order. Another order still matches — 'CPU of Chrome' finds "Chrome
CPU" — and `scorer.Reordered` makes the run say so, because a name mistyped
that way looks the same (found testing Gryf).

**A text that is present somewhere is not present there.** `VERIFY that
'Paid' is present INSIDE 'Orders' row with 'Bob'` was parsed, its INSIDE dropped,
and Alice's row passed it; NEAR and ON the same. `verifyText`
(`pkg/runtime/verify_where.go`) resolves the container, the row and the anchor
on the snapshot and hands their registry ids to `scoped_text_probe.js`, which
reads that place with the visible-text probe — one reader, so opacity, glue marks
and shadow roots count the same. NEAR for a text cannot be a distance alone: the
row above is as near as the row's own cells. It is the item the anchor is in,
and 500 px only where there is none. A place that is missing is a third answer,
not "absent": `is NOT present NEAR 'Nobody'` must not pass. A condition reads the
same place (`readPlace`), and is false both ways when it is missing; WAIT FOR
reads it too, and goes on waiting. What takes one element — an action, PRESS …
ON, HIGHLIGHT, VERIFY VISUAL — is `qualified` instead, NEAR a preference there.

**A container is not a candidate.** `INSIDE 'Path'` did not find `<nav
aria-label="Path">`: the snapshot has no `<nav>`, `<form>`, `<table>` or list,
and adding them as elements would let a `<main>` compete for every click and
NEAR. The probe sends the named ones marked `is_container`, `loadSnapshot` takes
them out into `rt.containers`, and `pickContainer` alone looks there. One named
by the whole label comes first; a part of a name comes last, because a box with
the label in its text is as good a match (`inside_landmarks.html`).

**An empty query matches everything.** Pass 3 ranks the controls beside a
caption with `""`, and `strings.Contains(x, "")` is true — every labelled field
got the label bonus, and the zip-code field beat the quantity box under 'Qty.'.
A scorer that compares the query against an attribute returns 0 for an empty
query.

**A table's header is a caption, not a label.** The snapshot gives a cell the
other cells of its row as its label, which is how a `<td>` is found by its row.
In a header row that labelled every `<th>` with the others, a label counts as
exact text, and 'Title' resolved to the 'Stock' header beside it; a `<th>` now
skips the other headers of its row. A row's `<th>` captions the cell after it:
on books.toscrape, `VERIFY 'Price (incl. tax)' field has text '£45.17'` read
the header's own text. `pagejs.ValueBesideCaption` reads the value beside a
caption, as EXTRACT does. `<dt>` is not in the snapshot at all.

**A heading says the same words as the link to it.** Krok's lesson cards are
one big `<a>` with an `<h3>`, and the page's `<h1>` carried the same title:
two exact matches, neither of them an `<a>`, so the `link` hint scored both 0,
document order took the `<h1>`, and the step passed with nothing opened. The
probe sends `within` (the link or button an element is in) and
`is_plain_text` (a heading or `<p>` nothing suggests can be clicked):
`controlRank` breaks the tie, and a plain heading asked for as a link or a
button is scored down, so a form titled "Sign in" loses to its button
"Sign in →". The bonus is a tie-break and not a score on purpose: a `<span>`
in a button that scores within 0.02 of it is collapsed into one candidate,
and the span is kept.

**A placeholder is not always the same placeholder.** Comfy's search box has
no label, and the page types example searches into its placeholder a letter
at a time. The map named it 'Пошук товарів'; by the FILL that used the name
the placeholder said 'павер', nothing matched, and the step failed telling the
agent the label was made up. Both probes — the snapshot's and the map's scan,
which are different scripts — record every placeholder they see on the
element (`el.__manulPh`), and `scorePlaceholder` matches any of them. A fixture
for this needs the map to see a hint that no later one contains: typed
letter by letter, 'po' is still inside 'power b', and the old scorer passed.

**A new tab is listed before it has a page.** A `target="_blank"` click
returns with the tab already listed (Chrome's `openerId`, Firefox's
`originalOpener`) but still on `about:blank`, so following it at once took a
snapshot of nothing; `waitForNewTab` waits for it to leave. A popup that closes
itself fails every evaluation afterwards, which `settleNavigation` took for a
page in transit and waited out `nav_timeout` on — it asks `TabClosed` first.
Tabs are found by listing, not by events, so none of the subscribe-order traps
below apply.

**A retried step must not act twice.** An action whose target is not on the
page yet runs again until `timeout` (`pkg/runtime/wait.go`), and that is safe
only while it has changed nothing. `rt.acted` is set at every point where a
step types, clicks, chooses, scrolls or presses; a new mutation without it is
a step that can run twice — `TestWait_AStepThatHasActedIsNotRunAgain` typed
8 times without the flag.

**`innerText` keeps transparent text.** It leaves out `display:none` and
`visibility:hidden`, not `opacity:0`, and opacity is not inherited: the text
inside a faded-out block has an opacity of 1 of its own. So `VERIFY … is NOT
present` failed on text nobody could see. `visible_text_probe.js` finds the
topmost transparent elements (under 0.01, the snapshot's bar) and takes each
one's text out of the page text once — once, so the same words shown
elsewhere stay present. A test that recognises a probe by a fragment of its
code breaks when the probe changes; compare with the probe itself.

Font-size 0 hides text too, and innerText keeps it as well. Allo writes "hex"
into each colour swatch at size 0 and Comfy repeats a rating inside a star at
size 0, so the map listed 'hex' five times and '4.9 4.9 218'. `shownText`, in
both the map's scan (`pkg/scan`) and the snapshot probe, drops such text
node by node — by element it would also drop the children of a container set
to size 0 to pack inline-blocks, which set a size of their own and show.

**Each engine picks its own language.** Headless Chrome asks for en-US,
Firefox for the system's language, so the same hunt met YouTube in English on
one and Ukrainian on the other. `LaunchOptions.Locale` (default en-US, config
`locale`) sets both: `--lang`/`--accept-lang` and `intl.accept_languages`.

**The hunts of a run shared a tab.** Every hunt of a run got a page of its
own, on the browser's one tab and one profile: a cookie or localStorage one
left was there for the next, with one worker on both browsers and with two on
Firefox, where one worker can be given both hunts. A test passed or failed by
the order it ran in. Now each run of a hunt — each row, each retry — opens an
`IsolatedPage`: `Target.createBrowserContext` on CDP, `browser.createUserContext`
on BiDi, disposed with the page. The browser-level connection that made a CDP
context is kept with the page and the context is made with `disposeOnDetach`,
so an engine that dies takes its contexts with it. Not in an attached browser,
nor on a profile the run was given: those are the person's.

**An action that waits for its requests hides them from the step after.**
Since a CLICK waits for the fetch it starts, `WAIT FOR RESPONSE` straight
after a click that fetches at once listened for an answer that had already
come, and waited out `nav_timeout`: the node demo's catalogue hunt failed
from then on. The request watch keeps the addresses its action's requests
were answered from (`pagejs.ResponseSeen`), and the wait asks the page first.

**A script evaluated in a page lives as long as that document.** `manul
record` evaluated its recorder once and read the events back from the page
at the end, so a followed link lost everything, the events before it
included. What must see every document goes in before the first one and
sends as it happens: `browser.Messenger` is a CDP binding
(`Runtime.addBinding` plus `Page.addScriptToEvaluateOnNewDocument`) or a BiDi
preload script given a channel (`script.message`). Chrome reports a
binding's calls only to a client that enabled Runtime; without it the
recording was empty on Chromium and full on Firefox.

**Snapshot caching hides change.** The cache makes resolution cheap within a
step. Any polling loop must call `invalidateSnapshot()` each iteration or it
will never see what it is waiting for.

**Firefox is not a CDP browser, whatever `--remote-debugging-port` suggests.**
The flag survives; it starts the BiDi agent. `/json/version` and `/json/list`
are gone with the rest of CDP, so endpoint discovery reads the startup banner
on **stderr** instead — and that banner names a bare origin
(`ws://127.0.0.1:9222`) while the WebSocket upgrade only succeeds at
`/session`. `bidi.NormalizeWebSocketURL` is what closes that gap; without it
the handshake fails with nothing but `bad handshake` to go on.

**Firefox starts with focus in the address bar, and BiDi cannot move it.** Until
focus is in the page, `document.hasFocus()` is false and the page gets no
`focus`, `blur`, `focusin` or `focusout` at all — fields still fill, but
anything that reacts to focus does not. Activating the tab, a pointer click,
`window.focus()` and `focusmanager.testmode` were all tried and none helps. A
tab *created* over BiDi does start with focus in its content, which is why
`LaunchFirefox` swaps the startup tab for one (`focusContent`).

**One BiDi session per Firefox.** `session.new` on a second socket fails
rather than opening a second view, so every page of one endpoint shares a
single connection (`sharedConn` in `pkg/browser/bidi_backend.go`) and
identifies itself by browsing-context id. Consequently `BiDiPage.Close` does
**not** close the socket — doing so would cut off every sibling page,
including the caller's own tab during a background `Lookup`. It is also why
every launch asked for port 9222 was a trap: a second Firefox — a hunt run
while `manul mcp --browser firefox` had one open — reached the first one's
agent on that port and was refused ("Maximum number of active sessions").
`LaunchFirefox` passes port 0 and reads the port Firefox took from its banner.
The same refusal means something else after a `session.new` that went
unanswered: a Firefox too busy to answer in `response_timeout` makes the
session all the same and refuses every later one. `sharedConn` remembers the
silence and calls that refusal `ErrNoAnswer`, so a run launches the browser
again; it dropped the hunt as not run.
For the same reason a page's own state on the browser outlives the page
unless `Close` takes it away: a run gives each hunt a page of its own on the
same tab, and the intercept a MOCK added stayed there, answering from its
rules, so every hunt after a mocked one read the mock. `BiDiPage.Close`
removes its intercept; over CDP the page's own connection closing did that.

**A drag selects the text it crosses.** On Firefox a press on selected text
starts a drag of the text, which takes the mouse events: after one tile had
been dragged across the board, the second never let go. DRAG clears the
selection first; `board.html` drags two tiles in a row.

**BiDi sends no events until asked.** `Conn.Subscribe` only opens a local
channel; without `session.subscribe` for the event name, nothing arrives.
Subscribe locally *first*, then ask the browser — the other order drops
anything that happens in between, which for `WAIT FOR RESPONSE` means waiting
out the timeout for a response that already came. Network events have a
further catch: Firefox reports a response only for a request that *began*
while subscribed. The request a wait is for was sent by the step before it, so
a subscription made by the wait never heard back — every `WAIT FOR RESPONSE`
on Firefox timed out. A BiDi page subscribes to `network.responseCompleted`
when it opens (`newBiDiPage`), and the wait only listens.

## Local environment

The suite is green on Windows. It was not for a long time — twelve tests failed,
and both causes turned out to be in the tests rather than the engine:

- eleven in `pkg/config` called `os.Chdir` into their own `t.TempDir()`. Windows
  refuses to delete a directory that is a process's working directory, so the
  cleanup failed after the assertions had already passed. `t.Chdir` restores the
  old directory on cleanup, and its cleanup runs before `TempDir`'s because
  cleanups are LIFO. Linux allows deleting the working directory, which is why
  this was invisible there;
- `TestCollectScheduledHunts_Subdirectories` in `pkg/daemon` asserted on the
  literal `"sub/nested.hunt"`. `filepath.Walk` produces `sub\nested.hunt` here.
  The production code was right the whole time.

If either pattern reappears, it will fail on Windows and pass in CI.

The repository **is** gofmt-clean, and CI fails if it stops being. It used to
look otherwise: `core.autocrlf=true` gives this machine a CRLF working tree
against an LF index, gofmt counts CR as content, and so `gofmt -l` named 115
files while only 19 were actually unformatted. `.gitattributes` now pins `*.go`
to `eol=lf`, which makes the local check agree with the runner. If you still see
a wall of unformatted files, your checkout predates that file — re-checkout, or
compare against the index with `git show :path/to/file.go | gofmt -d`.

## Conventions

- Go ≥ 1.26, single dependency (`gorilla/websocket`). Keep it that way.
- There is no fake for either protocol — the unit tests drive a mock
  WebSocket server, which proves framing, not behaviour. Behaviour is what
  `core/e2e` is for; a single hunt can also be run by hand with `manul run
  x.hunt --browser firefox --headless`.
- The engine version lives in `cmd/manul/main.go` as `version`, without a `v`
  prefix, and must match the contracts.
- `.hunt` verbs are matched by keyword, not strict grammar. New verbs go in the
  `parseCommand` switch **before** any prefix that would swallow them — that is
  why `WAIT FOR SELECTOR` is checked ahead of `WAIT FOR`.
