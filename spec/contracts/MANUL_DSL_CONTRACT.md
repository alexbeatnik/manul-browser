# Manul Browser — DSL Contract

> **Machine-readable contract for every `.hunt` DSL command recognised by the engine parser.**
> Generated from the Go source code of Manul Browser.
> Consumed by Manul Studio and other downstream tooling.
>
> **Host calls.** `CALL GO`, `CALL PYTHON` and `CALL HOST` are three spellings
> of one command. The handler never lives in the engine — it lives in whatever
> host registered it, which is Go when the engine is embedded and Python when it
> is driven through the binding. `.hunt` files written for the standalone Python
> engine keep working unchanged; `CALL HOST` is the language-neutral spelling for
> new scripts.
>
> **Frames.** Elements inside an `<iframe>` are found, acted on and verified
> like any other, with nothing to switch into: the snapshot, text VERIFY,
> WAIT FOR and EXTRACT read every iframe of the page, nested ones included,
> same-origin or not — a payment form, an embedded player, a live example —
> and frames held in open shadow roots too. A cross-site frame Chromium runs
> in a process of its own is attached as a session of its own; Firefox gets
> every pointer action over a cross-origin frame sent to that frame's own
> context, and every key to the frame that holds the focus, since a click it
> dispatches from the top never arrives there. A frame with no size (a
> tracking pixel, a hidden widget) is left out, and so is one that does not
> answer within 2 seconds. Frames in closed shadow roots cannot be reached.
> UPLOAD works in a field inside any of them: the node is resolved, and the
> files set, in the frame's own context.
>
> **Waiting for a target.** An action whose target is not on the page yet —
> products fetched after load, a form that appears after a click — is not
> failed at the first look. CLICK, DOUBLE CLICK, RIGHT CLICK, FILL, TYPE,
> SELECT, CHECK, UNCHECK, HOVER, DRAG, UPLOAD, EXTRACT, PRESS … ON and
> SCROLL … inside look again every 250ms, on a fresh snapshot, until the
> target is there or `timeout` (default 5s) has passed, and only then fail
> with failure_reason not_found. Only a target that is not there is retried —
> including an ambiguous one, since the engine refuses only weak, nearly tied
> best guesses, which is what a page shows while the real target is still on
> its way (YouTube's 'All' tab lost to "Allow…") — and only while the step has
> changed nothing: once it has typed, clicked, chosen, scrolled or pressed, it
> is never run a second time, whatever its failure says. So a target that is not on the page
> costs `timeout` before the step fails; WAIT FOR is still the way to wait for
> something other than a target to act on.
>
> **Tabs.** A tab that the current page opens — a link with `target="_blank"`,
> `rel="noopener"` included, or `window.open` — is where the next step runs:
> before each step the engine looks for a tab the page opened since the last
> one, follows it, and waits for it to leave `about:blank` (at most 3 seconds)
> and load. When the tab it is on has been closed, as a sign-in popup closes
> itself, the next step runs on the tab that opened it (or, if that one is
> closed too, the last tab still open), and the step that closed it does not
> wait out `nav_timeout` for it to come back. Tabs open before the hunt began
> are never followed, though SWITCH TO TAB can go to one by its title. A tab a page opens a moment after the click — from a
> timer — is followed too, by a step that waits: VERIFY and WAIT FOR look for
> new tabs on every poll, and an action whose target is not found yet looks
> again on every retry. SWITCH TO TAB goes back to a tab that is still open. A
> tab that is followed is a new page: MOCK rules given on the old one do not
> apply in it.
>
> Every verb listed here is executable. `pkg/runtime` carries a guard test that
> walks each declared `CommandType` and fails on "not yet implemented", because
> a verb that parses and appears in this contract but has no runtime case is a
> silent mistake until a user hits it.

```json
{
  "version": "0.2.4",
  "generatedFrom": "pkg/dsl :: classify_step(), detect_mode(), parse_contextual_hint(); pkg/runtime :: run_mission(); cmd/manul :: parse_hunt_file(); pkg/runtime :: _ActionsMixin; pkg/scorer :: DOMScorer contextual proximity rules; pkg/dom :: SNAPSHOT_JS geometry export; pkg/dsl :: parse_import_directive(), resolve_imports(), expand_use_directives()",
  "casePolicy": {
    "canonical": "ALL_UPPERCASE",
    "runtime": "case-insensitive",
    "note": "All DSL keywords are case-insensitive at runtime. classify_step() converts step text to uppercase before pattern matching; detect_mode() converts to lowercase for verb detection. Any mix of cases is accepted (e.g. 'navigate', 'Navigate', 'NAVIGATE' all work). The canonical form shown in labels and examples is ALL UPPERCASE."
  },
  "quoting": {
    "rule": "A target, value or text is written in single or double quotes. An opening quote has no letter or digit just before it, and a closing quote none just after it, so an apostrophe between letters belongs to the text: CLICK the 'It's Only the Himalayas' link targets \"It's Only the Himalayas\", FILL 'Ім'я' field with 'O'Brien' fills \"Ім'я\" with \"O'Brien\". A label whose apostrophe is followed by a space or ends a word, such as 'The Boys' Club', is written in double quotes. Empty quotes, '' or \"\", are an empty text: FILL 'Email' field with '' NEAR 'Billing' fills the Email field near Billing with nothing; until 0.2.0 it typed ' NEAR 'Billing."
  },
  "readToTheEnd": {
    "rule": "An action, a VERIFY and a condition are read to their end. Words outside the quotes that the engine does not know are an error when the hunt is read, before any step runs, naming the line and the words.",
    "note": "Beside a quoted text may stand the, a, an and words for the kind of thing it is: text, label, title, heading, message, button, link, tab, menuitem, option, element, icon, image, field, input, textbox, textarea, search, email, password, dropdown, select, combobox, listbox, checkbox, radio, toggle, switch, menu, item, list, row, cell, column, table, card, section, form, dialog, modal, popup, window, panel, banner, paragraph, box, area, file, picker. Before the text of an action or a VERIFY also on, over, for, called, named, labelled, titled, with, says, text of and value of (the radio button for 'Card'); after it, and after the label of a place, one word more may name the thing (the 'Pro' plan), but none that says how often, which, where or what else. A condition has no such word after its text, and WAIT FOR none. So CLICK 'Remove' in the footer, CLICK the second 'Edit' button, CLICK 'Add' twice, FILL 'Email' field with 'a@b.c' and press Enter, WAIT UNTIL 'Loading' is hidden, SCROLL DOWN to 'Contacts', EXTRACT the price of 'Mug' into {p}, NEAR 'Bob' in the cart and INSIDE 'Orders' row 'Bob' are errors: NEAR, ON HEADER, ON FOOTER and INSIDE '…' [row with '…'] say where a thing is, and the next action is a line of its own. A target without quotes is one word: CLICK Submit button is read, CLICK Sign in is an error. The target of EXTRACT, the one after CHECK … FOR, the ends of a DRAG and the text of a qualifier may be longer, and a FILL value without quotes is the rest of the line. What TYPE types, what SELECT chooses and what WAIT FOR waits for stand in quotes. DRAG has to name both its ends, DRAG 'A' and drop it into 'B'. Until 0.2.3 all of this was left out and the step passed: the first example clicked a button elsewhere on the page, CLICK Sign in clicked 'Sign up', TYPE hello into 'Email' typed Email, and WAIT UNTIL 'Loading' is hidden was over while it was shown."
  },
  "elementTypeHint": {
    "rule": "optional_but_recommended",
    "note": "Element type hints (button, link, field, dropdown, checkbox, radio, element, input) placed outside quotes after the target name are optional. The word after a qualifier's label (NEAR 'Newsletter' checkbox) is that label's and not the target's. Including them provides a strong heuristic signal that boosts scoring accuracy. Examples: CLICK the 'Login' button (with hint) vs CLICK the 'Login' (without hint — still works). Text inside a link or a button counts as that link or button: CLICK the 'First test' link takes the heading of a card that is one big link over the page's own heading with the same words. A heading or a paragraph that is in neither, and does not look clickable, gives way to a link or button that carries the whole name among other words; it is clicked only when there is none (since 0.2.3).",
    "validHints": ["button", "link", "field", "dropdown", "checkbox", "radio", "element", "input"]
  },
  "commands": [
    {
      "id": "navigate",
      "label": "NAVIGATE",
      "uiText": "NAVIGATE to ''",
      "snippet": "NAVIGATE to ${1:url}",
      "regex": "\\bNAVIGATE\\b",
      "description": "Navigates the browser to a specific URL and waits for the page to finish loading, for at most nav_timeout (30s by default). A navigation the browser could not make — a host that does not resolve, a refused connection — fails the step with the browser's own error, on both backends. So does one the browser cancelled and that left the page as it was: an app's own view that refuses the address, a server that answers 204 with no page. One that became a download passes. On Chromium, when the page went somewhere else by itself meanwhile, that page is waited for; Firefox fails the step. Until 0.2.2 a cancelled one passed on Chromium (net::ERR_ABORTED), and the steps after it ran on the old page. A plain http:// URL is loaded as given: Chromium is launched with its HTTPS-First and HTTPS-Upgrades features off, which from Chrome 154 otherwise refuse an http-only site with net::ERR_BLOCKED_BY_CLIENT. When the time runs out, a document that has already been parsed is carried on with and a warning logged: it is a usable page held up by a resource that may never arrive. One that has not been parsed fails the step with a navigation timeout. NAVIGATE to '<page name>' goes to the address pages/ gives that name — a key that is a whole address, a plain path under its site, or the site itself for its Domain name; for a page file, its first @url on each site that is not a pattern — when pages/ has a page of that name; anything else is an address, as it always was. A name pages/ gives several addresses (the same page on localhost and on staging) goes to the one on the site open now, and fails the step when that does not decide it. A quoted target with a space in it that pages/ does not name fails with failure_reason not_found. A page file's page with no address to go to fails saying why: no @url, patterns only, an @url that is not an address ({app}/#/stats: a path, {site} and a path, or a whole address), or another page that has its address; until 0.2.1 the reason given was always a JSON fragment, in a pages/ that had none.",
      "category": "navigation"
    },
    {
      "id": "open_app",
      "label": "OPEN APP",
      "uiText": "OPEN APP",
      "snippet": "OPEN APP",
      "regex": "\\bOPEN\\s+APP\\b",
      "description": "Attaches to an Electron/Desktop app window instead of navigating to a URL. Use as the first step for executable_path targets.",
      "category": "navigation"
    },
    {
      "id": "switch_tab",
      "label": "SWITCH TO TAB",
      "uiText": "SWITCH TO TAB 1",
      "snippet": "SWITCH TO TAB ${1:1}",
      "regex": "\\bSWITCH\\s+(?:TO\\s+)?TAB\\s",
      "description": "Makes another open tab the one the next steps run on, and brings it to the front. The argument is a position — 1 is the tab the hunt began on, then each tab a step opened, in the order they were opened, counting open tabs only — or quoted text, which picks the first open tab whose title or URL contains it, ignoring case. SWITCH TAB is the same verb. Positions count only the tab the hunt began on and the tabs it has followed or gone to. Since 0.2.3 text that none of those has is looked for in the browser's other pages too: a second window of the app the run attached to, or a view embedded in its first (an Electron WebContentsView), which is a page of its own to the browser. The page the hunt goes to is counted from then on. When several of those pages match the step fails and names them, since the browser lists them in no fixed order. A hunt in a browser context of its own, as every hunt has unless the run is attached (--cdp), uses --user-data-dir or passes --isolate=false, has no other pages. A data: URL is the whole page, so only its part before the comma is matched and logged. A position past the last open tab, text no tab has, or an argument that is neither fails the step. Following a newly opened tab needs no SWITCH; going back to one that is still open does. The tabs a hunt followed are closed with its page, and a tab that closed is let go of at once; until 0.2.0 each one's connection stayed open as long as the engine, and a session or daemon that ran many hunts gathered them.",
      "category": "navigation"
    },
    {
      "id": "click",
      "label": "CLICK",
      "uiText": "CLICK the ''",
      "snippet": "CLICK the '${1:target}'${2: button}",
      "regex": null,
      "description": "Clicks a resolved element. Detected by the 'click' verb (case-insensitive). Element type hint (button, link, element) after the target is optional but recommended for scoring accuracy. The click is dispatched at the centre of the element, the pointer moved there first, so it would go to whatever is on top of it there. An element not wholly in view, in the viewport and in every scrolling box around it, is first scrolled to the middle of the viewport, and the click waits a frame so the page has had the scroll event; since 0.1.9 one already in view is not scrolled at all. A person does not scroll to click what they can see, and a menu that closes when anything scrolls closed as the click opened it. An element in view whose centre something covers is centred, which takes it from under a sticky header at the edge of the viewport. When that is not the element, something inside it, something it is inside, or the <label> it belongs to, the engine waits up to about 1.5s for it to clear and then fails the step naming what is in the way (for example an open date picker or a modal backdrop) — nothing is clicked. Where the press lands is checked as well: when it goes to another element — the page moved between measuring the element and clicking it, as a line removed above it moves everything up — every event of that press is stopped before the page's own handlers see it, and the element is measured and clicked again where it is now, at most 3 times; then the step fails, naming what the press went to, with nothing clicked. An element that is gone from the document by the time of the press replaced itself under the pointer, and the press goes through. DOUBLE CLICK and RIGHT CLICK are checked the same way. After the click the engine waits for any navigation it set off: it marks the document first, and if the page starts to leave it (beforeunload) waits, for at most nav_timeout, until another document has replaced it and finished loading. Until then the old document still reports readyState 'complete', so the next step would run on a page that is about to go. In the same document the engine waits for the fetch and XMLHttpRequest requests the click started — those begun while it was being made, and any begun after the address changed — for at most 5s, and then for the DOM to be still for 200 ms, for at most 1s, never past nav_timeout. So a single-page app's route is waited for whether the address changes at once (YouTube's search) or when the server answers (Rozetka's), and so is a click that only asks the server (Add to cart); a request that ends in a navigation is followed into the new document. A click is given 50 ms to start something — a form submits from a task of its own, a framework sends its request after it renders — and one that has started no request and gone nowhere by then is not waited for. No action sleeps a fixed time after it acts: CLICK slept 500 ms and FILL, TYPE, PRESS, HOVER, SELECT, DOUBLE CLICK, RIGHT CLICK and NAVIGATE 300 ms each, three quarters of a suite's time on a page that answers at once. What a step looks for after an action is waited for by that step, as any target is. The requests are counted by a script the engine adds to every page it opens, before the page's own scripts, so an app that keeps the fetch it found at start-up is counted too. A click the page never receives fails the step too: the element's document counts the pointer events it gets during the click, and when none arrives — browser UI above the page took it, such as a password manager's prompt after a sign-in in a browser manul attached to — the click is made once more, which cannot act twice since the page saw nothing, and a second miss fails the step with failure_reason action_failed. A document that navigated, or a disabled control, is not counted as a miss. Interaction mode: clickable. A target that names a dropdown or one of its options by number ('Option 1') is the option with those words, never one that only begins with them: until 0.2.3 'Option 1' chose 'Option 10' on a page without an 'Option 1'.",
      "category": "interaction",
      "interactionMode": "clickable"
    },
    {
      "id": "double_click",
      "label": "DOUBLE CLICK",
      "uiText": "DOUBLE CLICK the ''",
      "snippet": "DOUBLE CLICK the '${1:target}'",
      "regex": null,
      "description": "Double-clicks a resolved element. Detected by the 'double' + 'click' verbs (case-insensitive). A covered target fails the step, as for CLICK, and so does a double click the page never receives. The snapshot cache is dropped afterwards, so the next step sees what the double click opened, and what it set off — a navigation, the fetch and XMLHttpRequest requests it started — is waited for as after a CLICK; it waited for nothing, and an EXTRACT after a double click that asked the server read the old value. Interaction mode: clickable.",
      "category": "interaction",
      "interactionMode": "clickable"
    },
    {
      "id": "check",
      "label": "CHECK",
      "uiText": "CHECK the checkbox for ''",
      "snippet": "CHECK the checkbox for '${1:target}'",
      "regex": null,
      "description": "Checks a checkbox element. Detected by the 'check' verb (case-insensitive). The target may be the box itself, its <label>, or a caption beside it in the same cell, row or block, or text in the same element as the box (<div><input type=checkbox> Agree to the <a>Terms</a></div>). Afterwards the state is read off the control that was acted on; only if the page cannot report it is the box looked up again by name, and a retry never touches a checkbox that does not carry the target. Several boxes whose captions are bare text in one element (<input type=checkbox> checkbox 1<br><input type=checkbox> checkbox 2) are told apart by the text after each box, up to the next box or line break — that text is the box's own label when it has no <label>, so such a box is found by its caption whether or not anything around it is; when the target names an element holding several boxes and none is captioned with it, the step fails with failure_reason not_found instead of acting on the first. An element with role=\"switch\" is a box as role=\"checkbox\" is; until 0.2.0 it was not, and CHECK 'Email alerts' on a switch checked the nearest real box instead. An element whose role is checkbox, radio or switch is acted on itself, never a box beside it; until 0.2.1 one in a row or a <div> beside a real box ticked that box, and the step passed naming the switch. Interaction mode: clickable. Ticking a box is waited for as a CLICK is: a filter that asks the server for its list, or submits its form, has done so before the next step. A box a later step changes stays as that step left it: until 0.2.3 every CLICK after a CHECK or UNCHECK silently put the box back, so 'Clear all' cleared nothing. A box in an iframe is ticked there; until 0.2.3 one told apart by the text after it could be looked up in the page around the iframe.",
      "category": "interaction",
      "interactionMode": "clickable"
    },
    {
      "id": "uncheck",
      "label": "UNCHECK",
      "uiText": "UNCHECK the checkbox for ''",
      "snippet": "UNCHECK the checkbox for '${1:target}'",
      "regex": null,
      "description": "Unchecks a checkbox element. Detected by the 'uncheck' verb (case-insensitive). Resolved and verified as CHECK is. Interaction mode: clickable.",
      "category": "interaction",
      "interactionMode": "clickable"
    },
    {
      "id": "fill",
      "label": "FILL",
      "uiText": "FILL '' field with ''",
      "snippet": "FILL '${1:target}' field with '${2:value}'",
      "regex": null,
      "description": "Types text into a resolved input/textarea element. Detected by the 'fill' verb (case-insensitive). Element type hint (field, input) is optional but recommended. The element typed into must be a field that takes text (an input, textarea, editable element, or a <select>): a caption, heading or table header that matches the target is how the field beside or below it is found, and a step that resolves to no field fails with failure_reason not_found instead of passing with the value written nowhere. A text field the target names that is disabled fails the step with failure_reason action_failed and says so, rather than resolving to some text that mentions it. An <input> or <textarea> is scrolled to the middle of its scrolling boxes first, and if something else is still on top of its centre after about 1.5s the step fails naming it and nothing is typed. Interaction mode: input. When the element resolved is not itself a field but holds one — a wrapper with role=\"textbox\" — the value goes into the first field inside it that takes text: hidden inputs, checkboxes, radios, buttons and file inputs are passed over; until 0.2.0 the first <input> of any type was, and a hidden one before the visible field took the value. An editor is an editing host however contenteditable makes it — \"\", \"true\" or \"plaintext-only\" (isContentEditable, its parent not); only \"true\" counted until 0.1.9. An <input> of type number, date, time, month, week or datetime-local takes only a value in its own format, whatever the page shows: a date as 2026-12-31. One it cannot read fails the step with failure_reason action_failed, naming the format, and the field keeps what it held; until 0.2.3 the field was left empty and the step passed.",
      "category": "interaction",
      "interactionMode": "input"
    },
    {
      "id": "type",
      "label": "TYPE",
      "uiText": "TYPE '' into ''",
      "snippet": "TYPE '${1:value}' into '${2:target}'",
      "regex": null,
      "description": "Types text into a resolved element. Detected by the 'type' verb (case-insensitive). The element must be a field that takes text, as for FILL. The field has to be named: TYPE 'x' without INTO, or with nothing or an empty name after it, is an error when the hunt is read; until 0.2.3 it typed into whichever field ranked first. Interaction mode: input.",
      "category": "interaction",
      "interactionMode": "input"
    },
    {
      "id": "select",
      "label": "SELECT",
      "uiText": "SELECT '' from the '' dropdown",
      "snippet": "SELECT '${1:option}' from the '${2:target}' dropdown",
      "regex": null,
      "description": "Selects an option from a native <select> or custom dropdown. Detected by the 'select' or 'choose' verbs (case-insensitive). Element type hint (dropdown) is optional but recommended. The list has to be named: SELECT 'x' without FROM, or with nothing or an empty name after it, is an error when the hunt is read; until 0.2.3 it chose in whichever list ranked first. On a native <select> the option is matched against both its label and its value, whitespace-normalised and case-insensitively; the option is set through the native value setter and followed by input and change events, and a change that reloads the page is waited for as after a CLICK. An option that matches nothing fails the step with failure_reason not_found, and the error lists the options the page does have. A custom dropdown follows the same rule: after it is opened, an option no element in the list matches fails the step rather than clicking whatever ranked first. Interaction mode: select. The select is found by the probe's id first, as fields are: a select inside a shadow root, which an XPath from the top document does not reach, offered no options (until 0.1.9). In a custom dropdown the option is looked for until `timeout`, since a list may be drawn from the server's answer (until 0.2.3, once after 300 ms), and what choosing it sets off is waited for as after a CLICK.",
      "category": "interaction",
      "interactionMode": "select"
    },
    {
      "id": "hover",
      "label": "HOVER",
      "uiText": "HOVER over the ''",
      "snippet": "HOVER over the '${1:target}'",
      "regex": null,
      "description": "Hovers over a resolved element. Detected by the 'hover' verb (case-insensitive). After the move the page is asked whether the pointer is over the element (:hover); when the page moved it from under the point, the element is measured again and the pointer moved to where it is now, at most 3 times, after which the step fails. An element gone from the document replaced itself under the pointer and counts as hovered. Interaction mode: hover.",
      "category": "interaction",
      "interactionMode": "hover"
    },
    {
      "id": "drag",
      "label": "DRAG",
      "uiText": "DRAG '' and drop it into ''",
      "snippet": "DRAG '${1:source}' and drop it into '${2:destination}'",
      "regex": null,
      "description": "Drags one element and drops it onto another. Detected by the 'drag' + 'drop' verbs (case-insensitive). A source or destination that nothing on the page matches fails the step with failure_reason not_found. The drag is a pointer drag — press on the source, moves across, release on the target — which is what pointer-event libraries listen to, and on Chromium also starts a native HTML5 drag. Firefox starts none from WebDriver actions, so there a source that is or sits inside an element with draggable=\"true\" is dragged by dispatching the HTML5 drag events in the page instead: dragstart and drag on it, dragenter and dragover on the target, drop only if dragover was cancelled (a target that does not cancel it refuses the drop, as in a browser), then dragend, all sharing one DataTransfer. That substitution is made in the innermost frame under the drag, same-origin or cross-origin, so a draggable inside an iframe is dragged the same way. A drag whose two ends are in different frames fails the step with failure_reason action_failed, saying so, and nothing is pressed: a drag goes from one element to another within one frame. Until 0.2.0 it was attempted and failed with an exception from the page. Before the pointer goes down, the text selection of the source's document is cleared: a drag selects the text it crosses, and on Firefox a press on selected text starts a drag of that text, which took the mouse events — the second tile dragged onto a board never let go. The press is checked as a click's is: one that lands on another element, because the page moved, is stopped before the page sees it — no drag starts — and both ends are measured again, at most 3 times. A drag dispatched as HTML5 events (Firefox, a draggable source) makes no pointer events and is not checked. Interaction mode: drag.",
      "category": "interaction",
      "interactionMode": "drag"
    },
    {
      "id": "scroll",
      "label": "SCROLL DOWN",
      "uiText": "SCROLL DOWN",
      "snippet": "SCROLL DOWN${1: inside the ${2:container}}",
      "regex": "\\bSCROLL\\b",
      "description": "Scrolls the main page down by one viewport height, or scrolls a container to the bottom when 'inside the <container>' is appended. The container is resolved like any other target and may be a {placeholder}; one that is not on the page fails the step with failure_reason not_found rather than scrolling whatever ranked first. A container inside an iframe is scrolled in its own frame; until 0.2.0 the step looked for it in the top document, found nothing there to scroll, and passed. SCROLL INSIDE '<container>' without a direction scrolls the container down; the first word was dropped as a direction, INSIDE with it, and the window scrolled (until 0.1.9). It takes no NEAR, ON HEADER, ON FOOTER or row with '<text>': there is nothing near a place to scroll, and a line that has one is an error when the hunt is read; until 0.2.3 it was left out, and the page or the whole container scrolled.",
      "category": "navigation"
    },
    {
      "id": "wait",
      "label": "WAIT",
      "uiText": "WAIT 2",
      "snippet": "WAIT ${1:seconds}",
      "regex": "\\bWAIT\\b",
      "description": "Hard sleep for N seconds. Only matched when other WAIT variants (WAIT FOR RESPONSE, WAIT FOR element) do not match first. N may be a {placeholder}, which takes the value it has when the step runs — one SET earlier in the hunt, or a data row's (until 0.2.0 the @var: value was written in when the hunt was read); anything that is not a number by then fails it. The snapshot cache is dropped afterwards: what was read before the wait says nothing about the page after it. A time that is negative, infinite or not a number fails the step.",
      "category": "wait"
    },
    {
      "id": "wait_for_element",
      "label": "WAIT FOR element",
      "uiText": "WAIT FOR '' to be visible",
      "snippet": "WAIT FOR '${1:target}' to ${2|be visible,be hidden,disappear|}",
      "regex": "^\\s*(?:\\d+\\.\\s*)?WAIT\\s+FOR\\s+(?P<quote>[\"'])(?P<target>.+?)(?P=quote)\\s+TO\\s+(?:(?:BE\\s+(?P<state_be>VISIBLE|HIDDEN))|(?P<state_disappear>DISAPPEAR))\\s*$",
      "description": "Explicit wait for a quoted element to reach a desired state. States: visible (the default), hidden / disappear, enabled, disabled. Polls every 250ms for up to 15s, or for the configured timeout when that is longer (until 0.2.0 it was 15s whatever the timeout, and with timeout 30000 a CLICK waited 30s for its target while WAIT FOR for the same one gave up after 15) or when it is under the default of 5s, which is set to fail fast (until 0.2.4 a wait went on for 15s with --timeout 2s); a timeout from 5s to 15s, set to be more patient, leaves it at 15s, and so does 0. Each poll invalidates the snapshot cache, so the wait can see the change it is waiting for. A state other than these fails the step at once. Presence is judged at ThresholdAmbiguous — the same bar the rest of the engine uses to call a target resolved — because the scorer always ranks something and 'a top candidate exists' is not 'the target is present'. Only an element that carries the target whole can be the one awaited: as a phrase in its text, label, placeholder, aria-label, title, name, value or test id, or as its id. Sharing a word with the target is not enough, or 'A checkbox' would stay present for as long as any sentence on the page mentioned checkboxes. The text of a form's <output> is an element's as a <span>'s is; until 0.2.1 no element carried it, and WAIT FOR never saw text VERIFY read. NEAR, ON HEADER, ON FOOTER and INSIDE, before the state or after it, say where the element stands: the place is the one a VERIFY that a text is present reads, looked for again on each poll, and an element outside it is not the one awaited. While the place is not on the page no state holds, hidden and disappear included, and a wait that ends so fails naming what is missing. Until 0.2.3 a qualifier before the state was ignored — WAIT FOR 'In stock' NEAR 'Manul Plush' was over as soon as anything on the page was in stock — and one after it was read as part of the state's name.",
      "timeout": "15s, or the configured timeout when it is longer or under 5s",
      "pollInterval": "250ms",
      "category": "wait"
    },
    {
      "id": "wait_for_selector",
      "label": "WAIT FOR SELECTOR",
      "uiText": "WAIT FOR SELECTOR ''",
      "snippet": "WAIT FOR SELECTOR '${1:css-selector}'",
      "regex": "\\bWAIT\\s+FOR\\s+SELECTOR\\b",
      "description": "Explicit wait for a CSS selector to appear in the DOM. Bypasses the scorer entirely — the caller gave an exact selector, so it is honoured literally. Prefer it over WAIT FOR when targeting by tag or class rather than visible text (e.g. 'ytd-video-renderer'). Parsed ahead of the other WAIT FOR forms, which would otherwise swallow it. It waits as long as WAIT FOR: 15s, or the configured timeout when that is longer or under 5s.",
      "timeout": "15s, or the configured timeout when it is longer or under 5s",
      "invalidSelector": "Reported immediately rather than after the timeout: a selector that cannot parse will never match, so waiting out 15s would only delay the message.",
      "category": "wait"
    },
    {
      "id": "wait_for_response",
      "label": "WAIT FOR RESPONSE",
      "uiText": "WAIT FOR RESPONSE \"\"",
      "snippet": "WAIT FOR RESPONSE \"${1:url_pattern}\"",
      "regex": "\\bWAIT\\s+FOR\\s+RESPONSE\\b",
      "description": "Blocks until a network response whose URL ends with the pattern arrives (suffix match, on both the CDP and the BiDi backend), for at most nav_timeout; the step fails when none does. The URL without its query and fragment counts too: '/api/users' matches https://host/api/users?page=2. Until 0.2.0 it did not, and the step waited out nav_timeout for a response that had come; MOCK still matches the whole URL, query included. A response to a request the previous action started counts even when it came back before the step: the action waits for its requests (CLICK, PRESS, SELECT), so a click that fetched at once had its answer before WAIT FOR RESPONSE began, which then waited out nav_timeout. The page records the addresses its last action's fetch and XMLHttpRequest requests were answered from, and the step passes at once on one ending with the pattern. Otherwise only responses that arrive after the step has started are seen, as one started later — from a timer — is. Firefox reports a response only for a request that began while the session was subscribed, so a BiDi page subscribes to network.responseCompleted when it opens rather than when the wait starts.",
      "category": "wait"
    },
    {
      "id": "extract",
      "label": "EXTRACT",
      "uiText": "EXTRACT the '' into {variable}",
      "snippet": "EXTRACT the '${1:target}' into {${2:variable}}",
      "regex": "\\bEXTRACT\\b",
      "description": "Extracts the text content of a resolved element and stores it into a runtime variable for use in subsequent steps. A target that names a form control reads what the control currently holds instead of the text around it — this is how a value written by FILL is read back. The control is named when its label, placeholder, aria-label, title, name, id or test id is the target (case, surrounding whitespace and a trailing ':' or '*' aside), when the text the target matched turns out to be its <label>, or — for a control with no name of its own — when the element just before it is a caption that reads exactly as the target (\"<p>Number</p><input>\", or the table cell beside the one holding the field). An <input> or <textarea> answers with its value, a <select> with the option it shows as selected (the option text, not its value attribute), a contenteditable or role=textbox element with its text. An empty control extracts as an empty string and the step passes; text that is not found, or is empty, still fails the step. Checkboxes, radios, buttons and file inputs are not read this way. What the main document does not have is looked for in each iframe in turn, and the first that answers is read. In a table — <table> with <th>/<td>, or one drawn with ARIA roles (role=table/grid, columnheader, row, cell/gridcell) — a target naming a row and a column ('Chrome CPU') reads that cell. Elsewhere, a target that is a caption gives the value it captions, not the caption: \"Price: $24.50\" extracts as \"$24.50\" for 'Price' (after ':', '=' or a dash, or after a space when what follows starts like a number or an amount: \"Order 1234\", \"Weight 2 kg\"), and an element that is only the caption — a <dt>, <th> or <label>, text ending in ':', or one followed by a <dd> — gives the text of the element after it (<dt>Total</dt><dd>42 items</dd> extracts as \"42 items\"). A target can also be an element's id or test id (data-testid, data-qa, data-test), as 'order-total' names <span id=\"order-total\">$61.20</span>: the element's own text is the value, split from a caption only when the caption is the target itself. An element captioned by the target is preferred over one that merely contains it, the shortest first, so 'Order' reads \"Order 1234\" rather than the heading \"Order summary\". Text that does not read as a caption comes back whole: 'Manul Plush' on a heading \"Manul Plush\", 'Gift' on \"Gift wrap\". A number written just before the target is its value: 'results' on \"19 results.\" is 19, 'books' on \"1000 books - showing 1 to 20.\" is 1000 (the broad search took 20, the element's last number), the shortest such text first. A table cell is read in its header's column: the header's place in its own row of headers, colspans counted, matched with the row's cells, a body row's own <th> counted among them. It was the header's place among all of the table's <th>, which a row header or a header over two columns shifted (until 0.1.9). Tables, rows and captions are looked for in open shadow roots too. NEAR, INSIDE and ON stand before 'into' or after the variable: until 0.2.3 what followed the variable became a part of its name, the whole page was read and the variable was never set, and now anything else there is an error when the hunt is read. They say where to look, and nothing outside it is read (until 0.2.0 they were parsed and not used, and the whole page was read): INSIDE '<container>' reads inside the container, found as an action's INSIDE finds it, and INSIDE '<container>' row with '<text>' reads that row, the target naming its column ('Email' INSIDE 'Users' row with 'John'); NEAR '<anchor>' reads the nearest box around the anchor that holds the target, from the anchor outwards ('Price' NEAR 'Snow Leopard' on a list of product cards is that card's price); ON 'header' reads inside the page's header and nav landmarks (<header>, <nav>, role=banner, role=navigation), ON 'footer' inside its footer (<footer>, role=contentinfo). A container or anchor that is not there fails the step, as does a target not found where they point. A scope that is an element is read in its own frame only. Quotation marks around the text are kept as the page shows them (until 0.2.3 they were dropped).",
      "category": "data"
    },
    {
      "id": "verify",
      "label": "VERIFY",
      "uiText": "VERIFY that '' is present",
      "snippet": "VERIFY that '${1:target}' is ${2|present,NOT present,ENABLED,DISABLED,checked,NOT checked,focused|}",
      "regex": "\\bVERIFY\\b",
      "description": "Asserts that an element or text is present, or that an element is checked, unchecked, visible, hidden, enabled, disabled, selected or focused; NOT before any of them negates it. Fails the mission on mismatch. The whole line is read, VERIFY [SOFTLY] [that] [the] '<text>' [<kind>] is|are [NOT] <state> [NEAR|ON|INSIDE …], and a line that says anything else is an error when the hunt is read, before any step runs, naming the line and the words not understood. The text stands in quotes. Beside it may stand only the words readToTheEnd names: the, a, an and a word for a kind of thing (button, field, text, …), and between it and 'is' one more that names it ('Pro' plan is selected); 'A' in the cart is present is an error. Without 'is' the check is for presence, and only a kind may follow the text; after the state, only qualifiers, read to their end too: INSIDE 'Orders' row 'Bob', with no WITH, is an error, and until 0.2.3 asked any row. Until 0.2.3 what was not understood was left out: 'Error' does not exist and 'Error' isn't present passed on a page that showed 'Error', VERIFY that Nonsense is present passed on every page, and 'is highlighted' passed whenever the text was on the page. Focused is read from the browser: the element that has the keyboard's focus, inside iframes and open shadow roots too, and the option its aria-activedescendant names. The text may name it by its label, its placeholder or any text inside it that is in no control of its own, so a focused dialog does not make its buttons focused. When several elements carry the text, it is enough that one of them has the focus; when the text is the whole of one element's name, or a text of its own inside a card, elements it names only in part do not count — 'Dune' is not focused when 'Dune: Part Two' is — and with NEAR only the nearest one counts. An app that shows its focus with a class instead says which with the focused_selector setting (MANUL_CONFIG_CONTRACT.md): then every element it matches that is shown and not covered is focused, and the browser's own focus is not asked. A failure says what has the focus. Checked and unchecked are asked of a box — a checkbox, a radio, a switch, or what stands for one, as a label does: asked of anything else, or of nothing, the step fails, 'is NOT checked' too (until 0.2.0 a <span>Price</span> was unchecked because it was not checked). State is read off the element whether or not it is disabled — 'is disabled' finds the disabled control, and a read-only checkbox still reports 'is checked'. Text that cannot be seen is not present: what is display:none, visibility:hidden, or transparent — opacity under 0.01, on the element or on any element around it — is left out, so a faded-out notice or a button hidden by opacity:0 makes 'is NOT present' pass. Text shown once and also present transparently elsewhere is still present. So is text drawn at font-size 0, text node by text node — Allo's colour swatches carry the word 'hex' that way — while the children of a container set to size 0 that set a size of their own are shown. A number in the target stands alone: 'Cart: 1' is not present on a page that says 'Cart: 10', nor '1 item' on one that says '21 items'. Two numbers of neighbouring elements are two numbers, though innerText glues them: <span>+10</span><span>0:00 / 35:00</span> reads '+100:00 / 35:00', and both '+10' and '0:00 / 35:00' are present (until 0.2.3 neither was, and 'is NOT present' passed). Neighbouring text nodes of nothing but digits, with no gap between them on the screen, are one number drawn a digit at a time: <b>4</b><b>7</b> is '47', and '4' is not present there. Text is found where a word begins, as the scorer finds it (MANUL_SCORING_CONTRACT.md targetEvidence): 'Рок' is not present on a page that says 'Уроки', nor 'Shop' on one that says 'Workshop'; the end of a match is not held to a word, so 'Work' is present there. Where one element's text begins is a word start too, though innerText puts nothing between neighbouring inline elements ('Deep button' then 'inner clicked' reads 'Deep buttoninner clicked', and 'inner clicked' is present): the visible-text probe marks where a text node begins against a word of the one before it. Scripts written without spaces (Han, kana, Thai and their neighbours) have a word start at every character. Until 0.2.1 the comparison was a substring one, and 'Рок' is NOT present failed on a lesson list (found testing gryf). Text compares the way it reads: case-insensitively, with every run of whitespace, line breaks and no-break spaces included, counted as one space on both sides, so two spans shown on one line as 'Shopping cart (1)' match although the page's innerText breaks them apart. A text check that could not read the page at all fails rather than concluding the text is absent. The text read includes that of every shadow root however deeply nested, a top-level child of each at a time, so text drawn by web components (archive.org, Lit and Stencil apps) is seen, and so is the text of every <iframe>, nested ones included. A cross-origin iframe's text is read as well. A text check polls for up to the step timeout until it is satisfied: 'is present' until the text appears, 'is NOT present' until it is gone — so a negated check passes on the first look when the text is absent, and waits for text that is still disappearing. NEAR, ON and INSIDE say which control's state is asked, in VERIFY SOFTLY too; until 0.2.3 they were ignored for a state, and the best match on the whole page answered. After 'present' they say where the text is looked for, in VERIFY SOFTLY too, and it is read there as it is on the page, the iframes standing there included; until 0.2.3 they were taken and not applied, and the text was looked for on the whole page. INSIDE '<container>' reads the container an action's INSIDE takes, without the container's own aria-label or title; INSIDE '<container>' row with '<text>' reads the innermost table row around the text that says anything more. ON HEADER and ON FOOTER read the landmarks EXTRACT reads, on the page and in its iframes, and not what merely stands at the top or the bottom; any other region is an error when the hunt is read, but for ON THE PAGE, which is the whole page. NEAR '<anchor>' reads the item the anchor is in: the smallest box around it that says anything more and is one of several of its kind — a table row, a list entry, an article, or a box with a sibling that has the same tags where this one has the anchor, as cards and form rows made of <div>s do — or the dialog around it. Where the anchor is in no such box, what is within 500 pixels of it is read. So 'Paid' is not present NEAR 'Bob' when it stands in the row above. The container, the row's text and the anchor each have to carry their label whole and be on the page: while one is not, neither 'is present' nor 'is NOT present' holds, and at the timeout the step fails naming it ('near anchor not found: \"Bob\"'). A failure says where the text was looked for and, for 'is present', what was read there.",
      "category": "assertion"
    },
    {
      "id": "verify_text_strict",
      "label": "VERIFY strict text",
      "uiText": "VERIFY '' element has text ''",
      "snippet": "VERIFY '${1:element_name}' ${2|button,field,element,input|} has text '${3:Expected Text}'",
      "regex": "^\\s*(?:\\d+\\.\\s*)?VERIFY\\s+(?P<target_quote>[\"'])(?P<target>.+?)(?P=target_quote)\\s+(?P<element_type>button|field|element|input)\\s+HAS\\s+TEXT\\s+(?P<expected_quote>[\"'])(?P<expected>.*?)(?P=expected_quote)\\s*\\.?\\s*$",
      "description": "Strict text verification. Resolves the element via heuristics, reads locator.inner_text().strip(), and asserts exact equality against the expected text. When the element resolved is a caption whose text is the target itself (case, spacing and a trailing ':' or '*' aside) — a row's <th>, a <label>, or text ending in ':' — the text compared is the value it captions, the element just after it: 'Price (incl. tax)' on <th>Price (incl. tax)</th><td>£45.17</td> has text '£45.17', and 'Shipping' on <span>Shipping:</span> <span>Free</span> has text 'Free'. A field after it answers with its value. A <th> followed by another <th> heads a column and captions nothing beside it, so its own text is compared. A <dt> captions the <dd> after it: 'Total' on <dt>Total</dt><dd>42 items</dd> has text '42 items'. <dt> and <dd> are snapshot elements, as <th> and <td> are.",
      "category": "assertion"
    },
    {
      "id": "verify_placeholder_strict",
      "label": "VERIFY strict placeholder",
      "uiText": "VERIFY '' field has placeholder ''",
      "snippet": "VERIFY '${1:element_name}' ${2|button,field,element,input|} has placeholder '${3:Expected Placeholder}'",
      "regex": "^\\s*(?:\\d+\\.\\s*)?VERIFY\\s+(?P<target_quote>[\"'])(?P<target>.+?)(?P=target_quote)\\s+(?P<element_type>button|field|element|input)\\s+HAS\\s+PLACEHOLDER\\s+(?P<expected_quote>[\"'])(?P<expected>.*?)(?P=expected_quote)\\s*\\.?\\s*$",
      "description": "Strict placeholder verification. Resolves the element via heuristics, reads its placeholder attribute, and asserts exact equality against the expected placeholder. As with the value form, a <label> is never the element resolved and a disabled field is.",
      "category": "assertion"
    },
    {
      "id": "verify_value_strict",
      "label": "VERIFY strict value",
      "uiText": "VERIFY '' field has value ''",
      "snippet": "VERIFY '${1:element_name}' ${2|button,field,element,input|} has value '${3:Expected Value}'",
      "regex": "^\\s*(?:\\d+\\.\\s*)?VERIFY\\s+(?P<target_quote>[\"'])(?P<target>.+?)(?P=target_quote)\\s+(?P<element_type>button|field|element|input)\\s+HAS\\s+VALUE\\s+(?P<expected_quote>[\"'])(?P<expected>.*?)(?P=expected_quote)\\s*\\.?\\s*$",
      "description": "Strict value verification. Resolves the element via heuristics, reads its current value via locator.input_value() with a value-attribute fallback, normalizes missing values to an empty string, and asserts exact equality against the expected value. A <label> is never the element resolved — it has no value, only the field's name — and a disabled field is resolved like any other. When what matches the target best is a caption with no value of its own (<p>Number</p><input>, an <h3> over a <select>), the field beside it is read, found as FILL and SELECT find it. The field is what comes before HAS, quoted or not: VERIFY Email has value \"a@b.com\" checks the Email field. Until 0.1.9 the first quoted text of the line was taken, which there is the expected value. A field the target names comes before one found beside a caption: <label><span>Навушники</span><select> reads the list, where the span ranked first and the only text field on the page was read (until 0.2.1). NEAR, ON and INSIDE pick the field as they pick an action's target, before HAS or after a quoted value; until 0.2.1 they were part of the expected value ('M-Track Solo' NEAR 'Точність такту' was all of it). After an unquoted value everything is the value.",
      "category": "assertion"
    },
    {
      "id": "verify_page",
      "label": "VERIFY PAGE",
      "uiText": "VERIFY that the page is ''",
      "snippet": "VERIFY that the page is ${1|NOT ,|}'${2:page name}'",
      "regex": "^VERIFY\\s+(?:THAT\\s+)?(?:THE\\s+)?PAGE\\s+IS\\s+(NOT\\s+)?['\"]",
      "description": "Asserts which page is open: VERIFY [that] [the] page is [NOT] '<name>'. The name is the one pages/ gives the address (MANUL_CONFIG_CONTRACT.md pagesRegistry), or the page's title, compared case-insensitively with runs of whitespace as one space; an Auto: placeholder is not a name. For a page a page file describes with @expect:, the page must also show every @expect text and, when the file has @url:, be at that address; a failure then names the text that is missing. It looks again until the step timeout, as a text VERIFY does, because a single-page app's route may still be on its way. A failure says what the page is: its name in pages/, its title and its address. The line ends at the name: anything after it but a full stop — NEAR, ON or INSIDE, or 'Home', and '…' is present — is an error when the hunt is read, naming the line and the words. Until 0.2.3 it was not read, and the page is 'Basket' or 'Home', as well as 'Basket' NEAR 'Nobody', passed wherever Basket was open. Parsed ahead of the text forms, which would look for the name as text on the page. A dry run (what-if) counts it as a system step.",
      "category": "assertion"
    },
    {
      "id": "verify_softly",
      "label": "VERIFY SOFTLY",
      "uiText": "VERIFY SOFTLY that '' is present",
      "snippet": "VERIFY SOFTLY that '${1:target}' is ${2|present,NOT present,ENABLED,DISABLED,checked,NOT checked,focused|}",
      "regex": "\\bVERIFY\\s+SOFTLY\\b",
      "description": "Non-fatal assertion. Same as VERIFY but does not stop execution on failure. Failures are collected as soft errors with 'warning' status. One look at the page, no retry loop: the text form checks the page text, the state form (checked, unchecked, visible, hidden, enabled, disabled, selected, focused) reads that state off the resolved element, a line that is not understood is the same error as VERIFY's when the hunt is read, and the field form (VERIFY SOFTLY '<target>' has text|value|placeholder '<expected>') reads the field as VERIFY's does. Until 0.2.0 the field form was taken for the hard check, and its failure stopped the hunt. Checked and unchecked on something that is not a box is a soft error, negated or not.",
      "category": "assertion"
    },
    {
      "id": "verify_visual",
      "label": "VERIFY VISUAL",
      "uiText": "VERIFY VISUAL ''",
      "snippet": "VERIFY VISUAL '${1:element}'",
      "regex": "\\bVERIFY\\s+VISUAL\\b",
      "description": "Compares how the named element looks against a saved baseline image. The element is resolved like any other target (a name nothing on the page matches fails with not_found), scrolled into view, and cropped out of a viewport screenshot. The baseline is visual_baselines/<element-name>_<hash of the step text>.png beside the .hunt file (the working directory when the hunt has no file); the first run saves it and passes. Later runs fail when the size differs or when more than 1% of pixels differ. A baseline is kept per browser, since Chromium and Firefox do not render alike (a Chrome baseline differed from Firefox's rendering in half its pixels): Chromium's is <element-name>_<hash>.png, the name it always had, and Firefox's <element-name>_<hash>_firefox.png, saved by its own first run. NEAR, ON HEADER, ON FOOTER and INSIDE choose the element as they do for an action, and one that names what is not on the page fails the step; until 0.2.3 they were ignored, and a baseline saved by such a step may show another element with the name. The page says which browser it is in, so a browser attached to over its endpoint is told apart as well.",
      "category": "assertion"
    },
    {
      "id": "press_enter",
      "label": "PRESS ENTER",
      "uiText": "PRESS ENTER",
      "snippet": "PRESS ENTER",
      "regex": "^\\s*(?:\\d+\\.\\s*)?PRESS\\s+ENTER\\b",
      "description": "Presses the Enter key on the currently focused element. Useful for submitting forms after filling a field.",
      "category": "keyboard"
    },
    {
      "id": "press",
      "label": "PRESS",
      "uiText": "PRESS Escape",
      "snippet": "PRESS ${1:Key}${2: ${3:3} TIMES}${4: on '${5:target}'}",
      "regex": "^\\s*(?:\\d+\\.\\s*)?PRESS\\b",
      "description": "Presses any key or key combination globally (e.g. PRESS Escape, PRESS Control+A), or on a specific resolved element when 'on <target>' is appended. A chord holds its modifiers (Control/Ctrl, Alt/Option, Meta/Cmd, Shift) around the last key. With 'on <target>' the target is focused first — a field if one matches, otherwise anything clickable — and a target nothing matches fails the step instead of pressing the key wherever focus happens to be. After the target may stand NEAR, ON HEADER, ON FOOTER or INSIDE, which choose it as they do for an action (PRESS Tab ON 'Amount' INSIDE 'Orders' row with 'Bob'); until 0.2.3 they were ignored. A key is one character, or a name of KeyboardEvent.key in any case (Enter, ArrowDown, F5, MediaPlayPause), or one of the short forms Return, Esc, Space, Spacebar, Del, Up, Down, Left, Right, Page Up and Page Down; it may come from a {variable}. Any other name fails the step, naming the key, with nothing focused or pressed: until 0.2.3 Chromium gave the page a keydown with an empty key and the step passed. PRESS <key> N TIMES presses it N times, N a number or a {variable}, and waits for the page after each press as after a PRESS of its own, which is REPEAT N TIMES with one step in it. PRESS <key> THEN <key> presses one after the other with nothing waited for between them, and waits after the last; more THENs may follow, and any key may have its N TIMES. 'on <target>' may stand after any of the keys, and the target is focused once, before the first. The whole line is read before anything is focused or pressed. Until 0.2.3 'ArrowDown 3 TIMES' and 'Enter THEN Escape' were taken for the name of a key, and on Chromium passed with nothing pressed. With the tv_keys setting (MANUL_CONFIG_CONTRACT.md) the buttons of a TV's remote are keys too, and reach the page with the keyCode the TV sends; a key that is no such button is a keyboard's. Firefox presses characters, Enter, Tab, Escape, Backspace, Delete, Insert, the arrows, Home, End, PageUp, PageDown and F1 to F12, and the step fails there for any other name. A key that sets off a navigation, such as Enter in a form field, is waited for as after a CLICK.",
      "category": "keyboard"
    },
    {
      "id": "right_click",
      "label": "RIGHT CLICK",
      "uiText": "RIGHT CLICK ''",
      "snippet": "RIGHT CLICK '${1:target}'",
      "regex": "\\bRIGHT\\s+CLICK\\b",
      "description": "Right-clicks a resolved element to open a context menu. A covered target fails the step, as for CLICK, and so does a right click the page never receives. The snapshot cache is dropped afterwards, so the next step can target an item of the menu it opened, and what it set off is waited for as after a CLICK.",
      "category": "interaction"
    },
    {
      "id": "upload",
      "label": "UPLOAD",
      "uiText": "UPLOAD '' to ''",
      "snippet": "UPLOAD '${1:file_path}' to '${2:target}'",
      "regex": "\\bUPLOAD\\b",
      "description": "Uploads a file to a file-input element. Both file path and target must be quoted. Path resolved relative to the .hunt file directory, then CWD, and handed to the browser as an absolute path. A path that names no file fails the step before the browser is asked.",
      "category": "interaction"
    },
    {
      "id": "mock",
      "label": "MOCK",
      "uiText": "MOCK GET \"\" with ''",
      "snippet": "MOCK ${1|GET,POST,PUT,PATCH,DELETE|} \"${2:url_pattern}\" with '${3:mock_file}'",
      "regex": "\\bMOCK\\s+(?:GET|POST|PUT|PATCH|DELETE)\\b",
      "description": "Answers matching network requests from a local file instead of from the network, by request interception: the Fetch domain over CDP, network intercepts over WebDriver BiDi. The pattern is matched against the end of the request URL, query string included, and '*' stands for any run of characters — \"/api/users\" answers https://host/v1/api/users, \"/api/users*\" also answers it with a query string. Any request is covered, whatever makes it: a navigation, fetch, XMLHttpRequest, an image. A rule holds for the rest of the hunt, across navigations, and ends with it: the next hunt of a run, on the same tab, sees the network again, on both browsers (on Firefox the intercept stayed on the tab, and a hunt after a mocked one read the mock). A later MOCK for the same method and pattern replaces it. The response has status 200 and a Content-Type of application/json for a .json file and text/plain otherwise. A cross-origin request gets the CORS headers it needs, and its preflight is answered too. The HTTP cache is bypassed from the first MOCK on, since a cached response is never requested. The mock file is resolved relative to the .hunt file directory, then CWD. Supported HTTP methods: GET, POST, PUT, PATCH, DELETE.",
      "category": "network"
    },
    {
      "id": "call_host",
      "label": "CALL HOST",
      "uiText": "CALL HOST package.function",
      "snippet": "CALL HOST ${1:package}.${2:function}${3: with args: \"${4:arg}\"}${5: into {${6:variable}}}",
      "regex": "\\bCALL\\s+(?:HOST|GO|PYTHON)\\b",
      "aliases": ["CALL GO", "CALL PYTHON"],
      "description": "Invokes a handler registered by the host inline. In Go the handler is registered via the embedding API (RegisterGoCall); through a language binding it is a function in the client process, reached by a reverse call over the session protocol. Supports positional arguments ('with args:' sugar), optional 'into {var}' / 'to {var}' capture, and @script alias rewriting for CALL HOST {alias}.func syntax. CALL GO and CALL PYTHON are accepted spellings of the same command and parse identically.",
      "resultBinding": "An object return becomes runtime variables; a scalar goes into 'into {var}'; null sets nothing.",
      "category": "host"
    },
    {
      "id": "set_var",
      "label": "SET",
      "uiText": "SET {variable} = value",
      "snippet": "SET {${1:variable}} = ${2:value}",
      "regex": "^\\s*(?:\\d+\\.\\s*)?SET\\b",
      "description": "Sets a runtime variable mid-flight. Both {braced} and bare key forms accepted. Quoted values are auto-unquoted. Available for {placeholder} substitution in all subsequent steps.",
      "category": "data"
    },
    {
      "id": "print",
      "label": "PRINT",
      "uiText": "PRINT \"message {variable}\"",
      "snippet": "PRINT \"${1:message}\"",
      "regex": "^\\s*(?:\\d+\\.\\s*)?PRINT\\b",
      "description": "Logs a message to the run output, with {placeholder} variables substituted and a single layer of surrounding quotes stripped. No element resolution. (CmdPrint).",
      "category": "utility"
    },
    {
      "id": "screenshot",
      "label": "SCREENSHOT",
      "uiText": "SCREENSHOT [\"name\"]",
      "snippet": "SCREENSHOT \"${1:name}\"",
      "regex": "^\\s*(?:\\d+\\.\\s*)?SCREENSHOT\\b",
      "description": "Captures a PNG of the visible part of the page the step runs on into screenshots/<name>.png under the CWD (auto-named when no label is given). One page is captured, not the window: an Electron app's embedded view (WebContentsView) is a page of its own to the browser, and its place in the picture is blank. SWITCH TO TAB '<the view's title>' before the step takes the view's.",
      "category": "utility"
    },
    {
      "id": "highlight",
      "label": "HIGHLIGHT",
      "uiText": "HIGHLIGHT the ''",
      "snippet": "HIGHLIGHT the '${1:target}'",
      "regex": "\\bHIGHLIGHT\\b",
      "description": "Flashes a border around a resolved element for two seconds. Purely diagnostic — it changes nothing on the page. A target that does not resolve is an error rather than a silent no-op, since a highlight nobody can see is not worth passing. NEAR, ON HEADER, ON FOOTER and INSIDE choose the element as they do for an action; until 0.2.3 they were ignored.",
      "category": "utility"
    },
    {
      "id": "full_scan",
      "label": "FULL SCAN",
      "uiText": "FULL SCAN",
      "snippet": "FULL SCAN",
      "regex": "\\bFULL\\s+SCAN\\b",
      "description": "Scans the current page and prints every interactive control as Markdown tables grouped by landmark ancestor, one '## group' heading per landmark with a role/label/tag/editable/locator table. Console only, no file output. Groups are emitted in sorted order so two scans of the same page diff cleanly. Markdown rather than JSON because the audience is a person reading a terminal or a model reading a prompt.",
      "category": "utility"
    },
    {
      "id": "scan_page",
      "label": "SCAN PAGE",
      "uiText": "SCAN PAGE",
      "snippet": "SCAN PAGE${1: into {${2:filename}}}",
      "regex": "\\bSCAN\\s+PAGE\\b",
      "description": "Scans the current page and prints a draft .hunt to the console, optionally writing it to a file with 'into {filename}' or 'to {filename}' — relative to the working directory, with any missing directories created. Complements the `scan` CLI subcommand, which needs a URL: these verbs work on a page you can only reach by driving there — behind a login, or three steps into a flow.",
      "category": "utility"
    },
    {
      "id": "debug",
      "label": "DEBUG",
      "uiText": "DEBUG",
      "snippet": "DEBUG",
      "regex": "\\b(?:DEBUG|PAUSE)\\b",
      "description": "Pauses execution at this step. In interactive terminal mode (--debug), prompts the user; in pipe mode (--break-lines), emits the debug pause protocol marker. PAUSE is accepted as an alias.",
      "category": "utility"
    },
    {
      "id": "debug_vars",
      "label": "DEBUG VARS",
      "uiText": "DEBUG VARS",
      "snippet": "DEBUG VARS",
      "regex": "\\bDEBUG\\s+VARS\\b",
      "description": "Prints the current state of all runtime variables to the console for diagnostic purposes.",
      "category": "utility"
    },
    {
      "id": "done",
      "label": "DONE",
      "uiText": "DONE.",
      "snippet": "DONE.",
      "regex": "\\bDONE\\b",
      "description": "Explicitly ends the mission. Any steps after DONE are not executed.",
      "category": "control_flow"
    },
    {
      "id": "logical_step",
      "label": "STEP",
      "uiText": "STEP 1: Description",
      "snippet": "STEP ${1:N}: ${2:Description}",
      "regex": "^\\s*(?:\\d+\\.\\s*)?STEP\\s*\\d*\\s*:",
      "description": "Declares a hierarchical STEP block. All action lines following this header belong to this block until the next STEP header. The number is optional. Used for HTML report accordions and console grouping.",
      "category": "structure"
    },
    {
      "id": "use_import",
      "label": "USE",
      "uiText": "USE Login",
      "snippet": "USE ${1:BlockName}",
      "regex": "^\\s*(?:\\d+\\.\\s*)?USE\\b",
      "description": "Expands an imported STEP block inline at parse time. The block must have been imported via @import:. Aliased names (from 'as' clause) are supported. Case-insensitive matching. The name may be quoted, as a label is: USE 'Login' is USE Login (until 0.2.0 the quotes were part of the name, and no block was found). USE <page>.<block> runs a block of the page file in pages/ whose @page: is <page>, with no @import: see @page:. A page or block that is not there fails the parse with a message naming it. A USE inside an imported block names a block of the file it was imported from — one of that file's own, or one that file imports, its own winning a shared name — and only a name that file does not have is left to the importing hunt (until 0.2.0 every USE inside one was resolved in the importing hunt: a block imported through another import was lost, and a hunt's own block of the same name ran instead).",
      "category": "structure"
    },
    {
      "id": "if_block",
      "label": "IF",
      "uiText": "IF button 'Save' exists:",
      "snippet": "IF ${1:condition}:\n        ${2:action}",
      "regex": "^\\s*(?:\\d+\\.\\s*)?IF\\b.+:\\s*$",
      "description": "Block-style conditional branching. Body lines are indented by 4 extra spaces. Supports ELIF and ELSE branches, in the mission body and inside [SETUP] / [TEARDOWN] alike. Nesting supported. Conditions: element exists, text present, [the] page is [not] '<name>' (as VERIFY that the page is asks it, at one look), variable comparison/contains/truthy; their keywords are case-insensitive ('is NOT present') and read outside the quotes, so a label or a compared value may contain them. The target may be in single or double quotes and may be a {placeholder}. 'not exists', 'does not exist' and doesn't exist are the same negation, with either apostrophe (until 0.2.3 doesn’t exist, with the printed one, was exists). An element counts as existing only when it carries the target itself, not merely because it ranked first, and a disabled element exists (until 0.2.0 it did not). NEAR, ON HEADER, ON FOOTER and INSIDE '<container>' [row with '<text>'] say where a text or an element is looked for, after what is asked or before it ('X' is present NEAR 'Y', 'X' NEAR 'Y' exists): the place is the one a VERIFY that a text is present reads (see VERIFY), looked at once, as every condition is. With one of them 'is present' compares the text shown there as that VERIFY does, and 'exists' takes the elements that stand there, those of an iframe there included. While the container, the row's text, the anchor or the region is not on the page the condition is false whichever way it asks, 'is NOT present' and 'not exists' too, and the log names what is missing: nothing is known of a place that is not there, and a WHILE ends. An unknown region, an empty label (NEAR ''), a condition with no quoted text before its qualifier and anything after the page is '<name>' fail the reading of the hunt, naming the line; until 0.2.3 IF the page is 'Basket' and 'Zed' is present asked for the page alone. A condition asks one thing: one that goes on after its first question, with and, or, but, a comma or a second question outside the quotes ('A' is present and 'B' is present, 'A' or 'B' exists, 'A' is present and {x} != 'y', {x} == 'a' and {y} == 'b'), fails the reading of the hunt too, naming the words not read. Until 0.2.3 the rest was left out, or taken for a part of the value compared with: the third of these always held and the last never did. A value without quotes may hold the words, {pair} == salt and pepper or {pair} == {x} and {y}, as long as no question follows them. An IF inside an IF asks for both, an ELIF for either. A question about the page is read whole: words for the kind of thing before or after the quoted text (the, a, an and a word such as button, field, text, row or dialog), what is asked, and the qualifiers, whose label one word may follow to name the place. Anything else outside the quotes fails the reading of the hunt, naming the words: not 'A' exists, 'A' never exists, no 'A' is present, 'A' is present in the cart, 'A' exists 3 times, 'A' is visible, 'A' is present NEAR 'B' in the cart, 'A' is present == true. Until 0.2.3 they were left out, so the first three held when A was there; for a NOT the error gives the form that is read. A NOT beside what a comparison compares (not {x} == 'a', {x} not contains 'a', {x} == not 'a') is an error too; it was a part of the value. Until 0.2.3 the qualifiers were not read: IF 'Late' is present NEAR 'Nobody' ran its body wherever the page said Late. A comparison is <a> == <b>, <a> != <b> or <a> CONTAINS <b>, the operator in any case (until 0.2.0 only a lower-case 'contains' was one, and 'CONTAINS' made the condition a true bare variable); either side may be quoted, a {placeholder} or a $name. A condition is kept as written and its placeholders take their values when it is asked, @var: values among them: until 0.2.0 they were written in when the hunt was read, and IF {role} == 'admin' became admin == 'admin', a condition of no known form. A bare {var} or $name is true unless it is empty, 'false', '0' or 'null'; a variable followed by anything else (IF {n} > 3) fails the step. An IF or loop ends at the next line indented no deeper than it, at a STEP header so indented, and at every [SETUP], [END SETUP], [TEARDOWN] or [END TEARDOWN] marker: until 0.2.0 an IF of a [SETUP] went on taking the mission's indented lines. The indentation closes the block; an END IF at IF's indentation may follow and changes nothing, as END REPEAT, END FOR and END WHILE may follow theirs. One that closes nothing — its block's lines not indented, or of another kind — fails the reading of the hunt, naming the line. Until 0.2.3 every END line failed when it was reached.",
      "category": "control_flow"
    },
    {
      "id": "elif_block",
      "label": "ELIF",
      "uiText": "ELIF text 'Error' is present:",
      "snippet": "ELIF ${1:condition}:\n        ${2:action}",
      "regex": "^\\s*(?:\\d+\\.\\s*)?ELIF\\b.+:\\s*$",
      "description": "Alternative branch in an IF block. Multiple ELIF branches are allowed. Must follow IF or another ELIF. Cannot appear after ELSE. Its condition is read as IF's is, @var: values and all. An ELIF or ELSE with no IF just before it at its indentation, or after the ELSE, fails the reading of the hunt, naming the line; until 0.2.3 the first failed when it was reached and the second never ran.",
      "category": "control_flow"
    },
    {
      "id": "else_block",
      "label": "ELSE",
      "uiText": "ELSE:",
      "snippet": "ELSE:\n        ${1:action}",
      "regex": "^\\s*(?:\\d+\\.\\s*)?ELSE\\s*:\\s*$",
      "description": "Default branch in an IF block. Only one ELSE is allowed and must be the last branch.",
      "category": "control_flow"
    },
    {
      "id": "repeat_loop",
      "label": "REPEAT",
      "uiText": "REPEAT 3 TIMES:",
      "snippet": "REPEAT ${1:N} TIMES:\n        ${2:action}",
      "regex": "^\\s*(?:\\d+\\.\\s*)?REPEAT\\s+(?:\\d+|\\{\\w+\\})\\s+TIMES(?:\\s+as\\s+\\{\\w+\\})?\\s*:\\s*$",
      "description": "Fixed-count loop. Body lines are indented by 4 extra spaces. The counter variable is {i} unless the header names another with 'REPEAT N TIMES as {name}:', and counts from 0. N may be a {placeholder}, which takes the value it has when the loop starts: one SET earlier in the hunt, or a data row's (until 0.2.0 the @var: value was written in when the hunt was read, and REPEAT {n} TIMES after SET {n} = 2 ran 0 times). A count that is not a number by then, or is below zero, fails the step instead of looping zero times. Nesting supported. The counter is the loop's own: after the loop it is what it was before, so an inner loop counting with {i} leaves the outer loop's {i} as it was (until 0.2.0 the outer body read the inner loop's last value), and a loop's {i} is not left behind it.",
      "category": "control_flow"
    },
    {
      "id": "for_each_loop",
      "label": "FOR EACH",
      "uiText": "FOR EACH {item} IN {items}:",
      "snippet": "FOR EACH {${1:var}} IN {${2:collection}}:\n        ${3:action}",
      "regex": "^\\s*(?:\\d+\\.\\s*)?FOR\\s+EACH\\s+\\{?\\w+\\}?\\s+IN\\s+\\{?\\w+\\}?\\s*:\\s*$",
      "description": "Iterate over comma-separated values from a variable. On each iteration the loop variable is set to the next value. Nesting supported. The loop variable is the loop's own, as REPEAT's counter is: after the loop it has the value it had before, or none; until 0.2.0 it kept the last item, over a value of the same name and over an outer loop's. A collection that is not the name of a variable is taken as the list itself, which is also what a collection declared with @var: is by the time the loop runs: @var: values are substituted into the line at parse time, unless the hunt assigns to the name or is data-driven (see @var:).",
      "category": "control_flow"
    },
    {
      "id": "while_loop",
      "label": "WHILE",
      "uiText": "WHILE button 'Next' exists:",
      "snippet": "WHILE ${1:condition}:\n        ${2:action}",
      "regex": "^\\s*(?:\\d+\\.\\s*)?WHILE\\b.+:\\s*$",
      "description": "Repeat while condition is true. Uses same conditions as IF blocks. The condition is evaluated against the page as it is at each pass, not against a cached snapshot. Safety limit: 100 iterations. Nesting supported.",
      "category": "control_flow"
    }
  ],
  "contextualQualifiers": [
    {
      "id": "near",
      "syntax": "<action> NEAR '<anchor>'",
      "regex": "\\bNEAR\\s+(?P<quote>['\"])(?P<anchor>.+?)(?P=quote)",
      "description": "Biases candidate ranking by Euclidean distance to a resolved anchor element. Used for repeated buttons, links, and fields located close to a known label or neighboring control. The anchor is resolved among the page's snapshot elements, which include headings (h1–h6) as well as controls, cells and text blocks, so a product title in an <h3> anchors its own card rather than the list around it. Since 0.1.9 NEAR, ON <region> and INSIDE apply to every action that finds an element — CLICK, DOUBLE and RIGHT CLICK, FILL, TYPE, SELECT, CHECK, UNCHECK, HOVER, EXTRACT, UPLOAD, and since 0.2.3 HIGHLIGHT, VERIFY VISUAL and PRESS … ON '<target>' — in any order, and each one's argument ends where the next begins: its first quoted text, else its words. They were read after CLICK only, so FILL 'Email' with 'a@b.com' NEAR 'Billing' typed \"a@b.com' NEAR 'Billing\" into whichever Email field scored best; and NEAR took the rest of the line, so NEAR 'Row 1' ON main anchored on \"'Row 1' ON main\". After FILL's value they are read when the value is quoted: an unquoted value is all value (with see you on Monday). EXTRACT parsed them in 0.1.9 and did not use them; since 0.2.0 it reads only where they point (see EXTRACT). In a VERIFY that a text is present NEAR is a place and not a preference: the item the anchor is in, or 500 pixels around it (see VERIFY, since 0.2.3); so it is in a condition and in a WAIT FOR. A CLICK on a dropdown or one of its options by name ('Country dropdown', 'Option 2') looks for it on the whole page, and a CLICK with NEAR, ON or INSIDE does not take that way; until 0.2.0 it did, and clicked the page's first dropdown whatever the step said. That way dispatches one click; until 0.2.0 it dispatched two, and a list that opens and closes on a click opened and closed again.",
      "scoring": {
        "kind": "euclidean_distance",
        "proximityWeight": 1.5,
        "distanceThresholdPx": 500
      }
    },
    {
      "id": "on_header",
      "syntax": "<action> ON HEADER",
      "regex": "\\bON\\s+HEADER\\b",
      "description": "Prefers candidates inside header or nav ancestry, or within the top 15% of the viewport. EXTRACT, and a VERIFY that a text is present, read the header and nav landmarks alone, and so does a condition (see IF). HEADER and FOOTER, quoted or not, are the only regions; ON THE PAGE is the whole page, as without it. Any other region (ON main, ON 'sidebar', ON THE HEADER) is an error when the hunt is read, naming the line, on an action, a wait, a VERIFY and a condition alike: until 0.2.3 it was taken for the whole page, and CLICK 'Save' ON main clicked whichever 'Save' ranked first. INSIDE names any other part of the page. When the step's first quoted text comes after ON it is the target and not a region: CLICK the button ON THE 'Login' panel looks for 'Login'.",
      "scoring": {
        "kind": "viewport_region",
        "proximityWeight": 1.5,
        "region": "top_15_percent_or_header_nav"
      }
    },
    {
      "id": "on_footer",
      "syntax": "<action> ON FOOTER",
      "regex": "\\bON\\s+FOOTER\\b",
      "description": "Prefers candidates inside footer ancestry, or within the bottom 15% of the viewport. EXTRACT, and a VERIFY that a text is present, read the footer landmark alone.",
      "scoring": {
        "kind": "viewport_region",
        "proximityWeight": 1.5,
        "region": "bottom_15_percent_or_footer"
      }
    },
    {
      "id": "inside_row",
      "syntax": "<action> INSIDE '<container>' [<kind>] [row with '<text>']",
      "regex": "\\bINSIDE\\s+(?P<q1>['\"])(?P<target>.+?)(?P=q1)\\s+row\\s+with\\s+(?P<q2>['\"])(?P<row>.+?)(?P=q2)",
      "description": "Resolves the container first and keeps only its descendants, then finds the row text among them, climbs to its table row (tr), and restricts candidate scoring to that row before normal action scoring continues. 'INSIDE 'Users' row with 'John'' is therefore the John row of the Users table, even when another table has a John row too. Without 'row with', INSIDE restricts to the container's descendants alone. The container is the best-ranked of the top five matches that has snapshot elements inside it, so a heading that names a section never stands in for the section. A word after the quoted label says what kind of container it is and is not part of the label: INSIDE 'Share the post' dialog is the container labelled 'Share the post', and among the matches one of that kind comes first — for dialog, modal, window or popup a <dialog> or an element with role dialog or alertdialog, otherwise one whose tag or role is the word. A window is named by its aria-label or its text. Since 0.2.3 a <nav>, <form>, <table>, <article>, <aside>, <main>, <ul>, <ol>, <dl>, <menu>, <search>, <fieldset>, <header> or <footer> is a container by its name: its aria-label, the text aria-labelledby points to, its <caption> or its <legend>. It is seen by INSIDE alone and is no candidate, anchor or map entry. One whose whole name is the label, or the label and the word after it (INSIDE 'Login' form for 'Login form'), comes before the ranked matches; a ranked match of the kind the step wrote comes before one of another kind. When an element of the snapshot with the same name holds it, as a section does its list, that element is the container. One whose name only has the label in it comes after the ranked matches, where the step used to fail. Until 0.1.8 the quotes and the word were taken as the label, and INSIDE '<label>' dialog failed with 'inside container not found'. The row is the innermost one around the text; when nothing in it carries the target — the text stands in a small table of its own inside a cell — the row around that one is taken. Until 0.2.3 it was the outermost, which in a layout table is the whole page.",
      "scoring": {
        "kind": "subtree_membership",
        "proximityWeight": 1.5,
        "containerScope": "resolved_row_container"
      }
    }
  ],
  "metadata": [
    {
      "id": "context",
      "label": "@context:",
      "uiText": "@context: description",
      "snippet": "@context: ${1:description}",
      "description": "Strategic context for the mission (documentation / agent hint). Placed at the top of the file."
    },
    {
      "id": "title",
      "label": "@title:",
      "uiText": "@title: Suite Name",
      "snippet": "@title: ${1:Suite Name}",
      "description": "Short display name for the test suite. @blueprint: is accepted as a backward-compatible alias."
    },
    {
      "id": "tags",
      "label": "@tags:",
      "uiText": "@tags: smoke, regression",
      "snippet": "@tags: ${1:tag1, tag2}",
      "description": "Comma-separated run tags for CLI --tags filtering. Files are selected when at least one tag matches."
    },
    {
      "id": "var",
      "label": "@var:",
      "uiText": "@var: {key} = value",
      "snippet": "@var: {${1:key}} = ${2:value}",
      "description": "Declares a variable pre-populated into runtime memory before any step runs. Available as {key} placeholder in all steps. The declarations are the hunt's own: a runtime that runs several hunts — a session's, a worker's — starts each with its own @var: values and its imports', and none of the hunt before's; until 0.2.0 they were kept, and a hunt that declared no {role} ran with the last one's. A value may use variables declared above it; they are resolved once, in file order. The value is written into each line at parse time unless the hunt can change it: a name the hunt assigns to anywhere (SET {key} = …, … into {key}, FOR EACH {key} IN …, REPEAT … as {key}) stays a placeholder that the runtime resolves, starting from the declared value, and in a hunt with @data: every name does, so a column of the data file overrides the declaration of the same name."
    },
    {
      "id": "script",
      "label": "@script:",
      "uiText": "@script: {alias} = scripts.helpers",
      "snippet": "@script: {${1:alias}} = ${2:scripts.helpers}",
      "description": "Declares a file-local Go function alias for later CALL GO usage. Supported forms: module alias (`@script: {auth} = scripts.auth_helpers` -> `CALL GO {auth}.issue_token`) and callable alias (`@script: {issue_token} = scripts.auth_helpers.issue_token` -> `CALL GO {issue_token}`). Alias names must match placeholder identifiers (`^[A-Za-z_]\\w*$`). Targets must be registered Go function references (package.function)."
    },
    {
      "id": "data",
      "label": "@data:",
      "uiText": "@data: data/file.json",
      "snippet": "@data: ${1:path/to/file.json}",
      "description": "Points to a JSON (array-of-objects) or CSV file for data-driven testing, told apart by the extension in any case (users.CSV was refused until 0.2.0). The engine reruns the entire mission for each row, injecting values as {placeholders}. A UTF-8 byte order mark at the start of the file, as Excel writes, is ignored; so is one in a .hunt file and in manul.config.json."
    },
    {
      "id": "schedule",
      "label": "@schedule:",
      "uiText": "@schedule: daily at 09:00",
      "snippet": "@schedule: ${1|every 30 seconds,every 1 minute,every 5 minutes,every 15 minutes,every 1 hour,daily at 09:00,every monday|}",
      "description": "Declares a schedule for daemon mode (manul daemon). Supported: every N seconds/minutes/hours, every minute/hour, daily at HH:MM, every <weekday>, every <weekday> at HH:MM. HH is 0–23 and MM 0–59 in both forms; any other time is an error, which it was not for a weekday until 0.1.9. N is 1 or more: 'every 0 minutes' is an error, and until 0.2.0 it ran every Sunday at midnight."
    },
    {
      "id": "import",
      "label": "@import:",
      "uiText": "@import: Login, Logout from lib/auth.hunt",
      "snippet": "@import: ${1:BlockName} from ${2:source.hunt}",
      "description": "Imports named STEP blocks from another .hunt file. Supports named imports (@import: Login, Logout from lib.hunt), wildcard (@import: * from lib.hunt) and aliases (@import: Login as AuthLogin from lib.hunt). The source is a path relative to the importing file's directory, or an absolute path. Imported blocks are available for USE directives. @var: declarations from the source file, and from whatever it imports in turn, are inherited at LEVEL_IMPORT (lowest priority): they stay {placeholders} in the imported steps, so the importing hunt's own @var:, a data row or a global overrides them. When two imports declare the same name, the first keeps it. A count (REPEAT {n} TIMES, WAIT {n}) is no exception since 0.2.0: it was written in from the source file's own value."
    },
    {
      "id": "export",
      "label": "@export:",
      "uiText": "@export: Login, Logout",
      "snippet": "@export: ${1:BlockName}",
      "description": "Declares which STEP blocks are importable by other .hunt files. Multiple @export: lines are allowed. @export: * makes all blocks available. When no @export: is declared and a wildcard @import: * is used, all blocks are available (open by default)."
    },
    {
      "id": "page",
      "label": "@page:",
      "uiText": "@page: Login",
      "snippet": "@page: ${1:Page name}\n@url: ${2:/path.html}\n@expect: '${3:text the page shows}'",
      "description": "Makes a .hunt file in pages/ (under the working directory, beside the registry's JSON fragments) a page file: a page object. @page: is the page's name; @url: its addresses — each a path, also written {site}/path, for any site, or a whole address for a site of its own, several per line or on several lines; a route after the '#' (#/sound) is part of the address, and a path names it on any site with a scheme and a host, gryf://app too (until 0.2.1 the route was dropped and {site} meant http and https) — which join the pages/ registry, so NAVIGATE to '<name>', VERIFY that the page is '<name>', IF the page is and every step's page_name know it (a JSON fragment naming the same address has the last word). A '*' in the path of one stands for any text within one segment, and makes it a pattern that matches the whole path: /catalogue/*/index.html names every book of books.toscrape, /catalogue/page-*.html every page of its catalogue but not /catalogue/a/b.html. An address is more specific than a pattern that matches it. NAVIGATE to '<name>' goes to the first @url on each site that is not a pattern, the one on the site open now; the others only name the page. Until 0.2.1 it was the first of the file, and the same page at gryf://app and at localhost was gone to on gryf:// from localhost. A page whose @url are all patterns, or that has none, has no address to go to, and NAVIGATE to it fails the step and says so; @expect: is text the page shows when it is open, one quoted text or several per line and several lines allowed. VERIFY that the page is and IF the page is then also require the page to be at @url, when there is one, and to show every @expect text, so views of a single-page app that share an address are told apart by @expect. The file's STEP blocks are the page's actions: any hunt runs one with USE <page>.<block> and no @import; a block that USEs another of its own page's blocks by its short name finds it. Its @var: values are defaults (the import level). A file in pages/ without @page: is not a page file. Since 0.1.9 a page file's @import is read, relative to the page file: the blocks it imports are the page's, <page>.<block> like its own (its own win a shared name), so two pages that each import an Open run their own, and the imported files' @var: values are defaults as the page's are; and a page's block may USE another page's block (Login.SignIn using Common.Open), which is looked up in turn. @expect: takes each quoted text once: a bare word before the quote that it also held was taken for the quote, and the quote read twice."
    }
  ],
  "hookBlocks": [
    {
      "id": "setup",
      "label": "[SETUP]",
      "openTag": "[SETUP]",
      "closeTag": "[END SETUP]",
      "snippet": "[SETUP]\n    PRINT \"${1:Preparing setup}\"\n    CALL GO ${2:module}.${3:function}${4: with args: \"${5:arg}\"}${6: into {${7:variable}}}\n[END SETUP]",
      "description": "Block of PRINT and CALL GO lines executed BEFORE the browser launches. If any line fails, the mission is marked as broken and browser steps are skipped. Teardown still runs when setup fails. Target functions must be synchronous. Its steps report step_block '[SETUP]' (in 0.2.0 and before, none)."
    },
    {
      "id": "teardown",
      "label": "[TEARDOWN]",
      "openTag": "[TEARDOWN]",
      "closeTag": "[END TEARDOWN]",
      "snippet": "[TEARDOWN]\n    PRINT \"${1:Cleaning up}\"\n    CALL GO ${2:module}.${3:function}${4: with args: \"${5:arg}\"}\n[END TEARDOWN]",
      "description": "Cleanup block executed after the mission body in a finally block. It runs whether [SETUP] and the mission passed or failed — a setup that got halfway still has something to clean up. Failure is logged but does not override the mission result: its steps are in the results and not counted in total, passed or failed (until 0.2.0 a failed cleanup failed a passed hunt). A run that was cancelled still runs it, on a context of its own bounded to a minute; until 0.2.0 it ran on the cancelled one, and every step of it failed without running. Its steps report step_block '[TEARDOWN]'; in 0.2.0 and before they reported the STEP before the block, which placed a failed cleanup in a STEP of a hunt that passed."
    }
  ],
  "interactionModes": [
    {
      "id": "drag",
      "triggers": ["drag", "drop"],
      "triggerRule": "Both 'drag' AND 'drop' must be present as word-boundary tokens.",
      "description": "Drag-and-drop interaction via CDP Input mouse events."
    },
    {
      "id": "select",
      "triggers": ["select", "choose"],
      "triggerRule": "Either 'select' OR 'choose' present as a word-boundary token.",
      "description": "Native <select> or custom dropdown selection. Falls back to click for non-<select> elements."
    },
    {
      "id": "input",
      "triggers": ["type", "fill", "enter"],
      "triggerRule": "Any of 'type', 'fill', or 'enter' present as a word-boundary token.",
      "description": "Text input with auto-clear before typing."
    },
    {
      "id": "clickable",
      "triggers": ["click", "double", "check", "uncheck"],
      "triggerRule": "Any of 'click', 'double', 'check', or 'uncheck' present as a word-boundary token.",
      "description": "Click, double-click, or checkbox toggle."
    },
    {
      "id": "hover",
      "triggers": ["hover"],
      "triggerRule": "'hover' present as a word-boundary token.",
      "description": "Hover over a resolved element."
    },
    {
      "id": "locate",
      "triggers": [],
      "triggerRule": "Fallback when no other mode is detected.",
      "description": "Highlights the element without performing any action."
    }
  ],
  "dialogs": {
    "policy": "accept",
    "note": "A JavaScript dialog the page opens — alert, confirm, prompt, beforeunload — is accepted by the engine at once, on both backends: confirm answers OK, prompt answers with its default text. There is no verb for it and no step waits on it. A dialog blocks the page, so one left unanswered would stall every step after it."
  },
  "focus": {
    "note": "The page is treated as focused whether or not its window is. Focusing a field — which FILL and TYPE do — runs the page's focus handlers there and then, so a widget that opens on focus (a date picker, an autocomplete list) is open after the step and may cover what the next one aims at."
  },
  "comments": {
    "lineComment": "#",
    "rule": "Any line whose trimmed text starts with '#' is ignored. After a step on the same line, '#' starts a comment when it stands alone — whitespace before it and after it — outside quotes: PRESS Tab ON 'Username'  # the login field. A '#' inside quotes, in a URL fragment (https://example.com/#/login), in a colour or CSS id (#fff, #main), or ending the line with nothing after it (PRESS #) is step text."
  },
  "indentation": {
    "rule": "4-space indent for action lines under STEP headers and lines inside hook blocks. STEP headers, metadata lines, hook block markers, top-level comments, and DONE. are flush-left (zero indentation)."
  }
}
```
