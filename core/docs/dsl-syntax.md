# DSL Syntax Reference

> *The complete `.hunt` language. Plain English. No selectors.*

A `.hunt` file is a sequence of commands, metadata headers, and structural blocks. Commands are **case-insensitive**. Indentation (4 spaces) denotes block nesting under control-flow headers.

---

## File Structure

```hunt
@context: Suite description for reports
@title: short-suite-name
@var: {username} = standard_user
@var: {password} = secret_sauce
@tags: smoke, login
@script: {helpers} = mypackage.helpers
@import: Login from 'shared/auth.hunt'

[SETUP]
    CALL GO {helpers}.seed_db
    SET {token} = placeholder
[END SETUP]

STEP 1: Navigate and login
    NAVIGATE to https://www.saucedemo.com/
    USE Login
    VERIFY that 'Products' is present

[TEARDOWN]
    CALL GO {helpers}.cleanup_db
[END TEARDOWN]

DONE.
```

### Directives

| Directive | Syntax | Scope |
|-----------|--------|-------|
| `@context:` | `@context: description text` | Report metadata |
| `@title:` | `@title: suite_name` | Report title, default step block label |
| `@var:` | `@var: {name} = value` | Mission-level variable (LevelMission) |
| `@tags:` | `@tags: tag1, tag2` | File-level tags (filterable with `--tags`) |
| `@script:` | `@script: {alias} = dotted.go.path` | Alias for `CALL GO` rewrite |
| `@import:` | `@import: Name from 'file.hunt'` | Import reusable step blocks |
| `@data:` | `@data: data.json` | External data file reference |
| `@schedule:` | `@schedule: daily` | Scheduling metadata |
| `@export:` | `@export: var1, var2` | Export variables across hunts |

### Import Variants

```hunt
@import: Login from 'shared/auth.hunt'
@import: Login as QuickLogin from 'shared/auth.hunt'
@import: * from 'shared/setup.hunt'
```

Imported blocks are referenced via `USE BlockName` or `CALL BlockName`.

The path is relative to the importing file, or absolute. An `@var:` in the
imported file is a default: it sits at the import level, the lowest, so the
importing hunt's own `@var:`, a data row or a global overrides it.

---

## Navigation

```hunt
NAVIGATE to 'https://example.com'
NAVIGATE to https://example.com/path
SCROLL DOWN
SCROLL UP
SCROLL DOWN inside the 'Product List'
```

| Command | Description |
|---------|-------------|
| `NAVIGATE to <url>` | Load URL and wait for readyState complete |
| `SCROLL DOWN` | Scroll page down by ~500px |
| `SCROLL UP` | Scroll page up by ~500px |
| `SCROLL DOWN inside the '<container>'` | Scroll within a container element |

`SCROLL` takes no `NEAR`, `ON` or `row with`: such a line is an error when the hunt is read.

### Tabs

A tab that a step opens — a `target="_blank"` link, `window.open` — is followed
on its own: the next step runs there. When it closes itself, as a sign-in popup
does, the engine goes back to the tab that opened it. `SWITCH TO TAB` is for
going back to a tab that is still open.

```hunt
CLICK the 'Open the product' link
CLICK the 'Add to cart' button
SWITCH TO TAB 1
SWITCH TO TAB 'Checkout'
```

Here the product opens in a new tab and *Add to cart* is clicked in it;
`SWITCH TO TAB 1` returns to the tab the hunt began on, and
`SWITCH TO TAB 'Checkout'` to the first open tab with "Checkout" in its title or URL.

In an app you attached to (`--cdp`), a title also finds a page the hunt did not
open: a second window, or a view embedded in the first. An Electron app's
`WebContentsView` is a page of its own, so a hunt goes into it to check it or
take its picture, and back:

```hunt
SWITCH TO TAB 'Shop'
VERIFY that 'Your cart is empty' is present
SCREENSHOT 'shop'
SWITCH TO TAB 1
```

| Command | Description |
|---------|-------------|
| `SWITCH TO TAB <n>` | Run the next steps on open tab *n*: 1 is the hunt's first tab, then tabs in the order they were opened |
| `SWITCH TO TAB '<text>'` | Run the next steps on the first open tab whose title or URL contains *text*, or else on the one other page of the attached browser that does |

---

## Interaction

### Click

```hunt
Click the 'Login' button
Click the 'Sign up' link
Click 'Submit' element
DOUBLE CLICK the 'Copy Text' button
RIGHT CLICK the 'Context Menu' element
```

Every action is read to its end. Beside the quoted text may stand words for the
kind of thing it is (`the 'Login' button`, `the radio button for 'Card'`), and
after it one more that names it (`the 'Pro' plan`). Any other word is an error
when the hunt is read, and names what was not understood:

| Not read | Write |
|----------|-------|
| `CLICK 'Remove' in the footer` | `CLICK 'Remove' ON FOOTER`, `INSIDE '…'` or `NEAR '…'` |
| `CLICK the second 'Edit' button` | `CLICK the 'Edit' button INSIDE 'Users' row with 'Bob'` |
| `CLICK Sign in` | `CLICK 'Sign in'`: without quotes a name is one word |
| `CLICK 'Add' twice` | two steps, or `REPEAT 2 TIMES:` |
| `FILL 'Email' with 'x' and press Enter` | `PRESS Enter` in a line of its own |
| `TYPE hello into 'Email'` | `TYPE 'hello' into 'Email'` |
| `TYPE 'hello'`, `SELECT 'Kyiv'` | `TYPE 'hello' into 'Email'`, `SELECT 'Kyiv' from 'City'` |
| `WAIT UNTIL 'Loading' is hidden` | `WAIT FOR 'Loading' to be hidden` |
| `SCROLL DOWN to 'Contacts'` | nothing: an action scrolls to its target itself |
| `DRAG 'A' to 'B'` | `DRAG 'A' and drop it into 'B'` |

### Fill & Type

```hunt
Fill 'Email' field with 'user@example.com'
Fill 'Password' field with '{password}'
Type 'hello world' into the 'Search' field
```

- `FILL` sets the value directly via CDP `DOM.setInputValue`
- A date, time or number field takes only its own format, whatever the page shows: `2026-12-31`. One it does not take fails the step
- `TYPE` simulates keystrokes via `Input.dispatchKeyEvent`

### Select

```hunt
Select 'Option A' from the 'Category' dropdown
Select 'United States' from the 'Country' select
```

Handles both native `<select>` elements and custom dropdowns (clicks container, finds option by text, waiting for it up to `timeout`).

### Check / Uncheck

```hunt
Check the checkbox for 'Remember me'
Uncheck the checkbox for 'Subscribe'
Check the 'Terms' checkbox
```

Compound hints like `radio button` and `toggle switch` are resolved to the correct semantic type.

### Hover

```hunt
Hover over the 'Profile' menu
Hover the 'Tooltip' element
```

### Drag & Drop

```hunt
Drag the element 'Card A' and drop it into 'Column B'
Drag 'Source' and drop it into 'Target'
```

### Upload

```hunt
Upload '/path/to/file.png' to 'Avatar Upload'
Upload '/path/to.pdf' to 'Attachment' field
```

### Keyboard

```hunt
PRESS Enter
PRESS Escape
PRESS Control+A
PRESS Tab ON 'Username'
PRESS ArrowDown 3 TIMES
PRESS Enter THEN Escape
PRESS ArrowDown {rows} TIMES THEN Enter
```

| Key | Support |
|-----|---------|
| `Enter`, `Tab`, `Escape`, `Backspace`, `Delete` | Full |
| `ArrowUp`, `ArrowDown`, `ArrowLeft`, `ArrowRight` | Full |
| `Home`, `End`, `PageUp`, `PageDown`, `Space` | Full |
| `Control+A`, `Control+C`, `Control+V` | Modifier combos |
| `F1`–`F12` | Full |

Any other name of `KeyboardEvent.key` — `MediaPlayPause`, `ColorF0Red` — is pressed on Chromium; Firefox has no way to press it, and the step fails. A name that is no key's fails the step on both, with nothing pressed.

`N TIMES` presses the key N times and waits for the page after each press, as a `PRESS` in a `REPEAT` does. `THEN` presses the next key at once and waits only after the last one, for a page that must stand two keys in quick succession.

With `"tv_keys": "samsung"` in `manul.config.json` the buttons of a Samsung TV's remote are keys too: `PRESS MediaPlayPause`, `PRESS ColorF0Red`, `PRESS Back`. They have the names of Samsung's Remote Control guide and reach the page with the `keyCode` the TV sends (10252, 403, 10009), by which an app for the TV knows them. Chromium only.

The `ON '<target>'` qualifier focuses the element before dispatching the key — once, before the first of several. `NEAR`, `ON HEADER`, `ON FOOTER` and `INSIDE` after the target say which one: `PRESS Tab ON 'Amount' INSIDE 'Orders' row with 'Bob'`.

---

## Contextual Qualifiers

Qualifiers restrict the candidate set **before** scoring runs. They are composable.

### NEAR

```hunt
Click 'Add to cart' button NEAR 'Sauce Labs Fleece Jacket'
Fill 'Quantity' field with '2' NEAR 'Product Name'
```

`NEAR` resolves the anchor text first, then boosts candidates within Euclidean pixel distance of the anchor. The proximity channel weight is `1.50` (vs `0.10` base DOM ancestry).

### ON HEADER / ON FOOTER

```hunt
Click the 'Logo' link ON HEADER
Click the 'Terms' link ON FOOTER
```

Restricts candidates to elements geometrically within the header/footer region or structurally inside `<header>` / `<footer>` / `<nav>` ancestors.

These are the only two regions. `ON main`, `ON 'sidebar'` or `ON THE HEADER` is an error when the hunt is read; `INSIDE` names any other part of the page. `ON THE PAGE` is the whole page. In `Click the button ON THE 'Login' panel` the label after `ON` is the target, because no other quoted text comes before it.

### INSIDE

```hunt
Click the 'Delete' button INSIDE 'Actions'
Click the 'Edit' button INSIDE 'Users' row with 'John Doe'
Click the 'Cancel' button INSIDE 'Share the post' dialog
```

- `INSIDE 'Container'` — restricts to descendants of the container element
- `INSIDE 'Container' row with 'Text'` — finds the container, then the row containing the text (the innermost one, when tables are nested), then descendants of that row
- `INSIDE 'Container' dialog` — a word after the label says what kind of container it is (`dialog`, `table`, `form`, `section`, …) and a container of that kind is preferred; a window is named by its `aria-label` or its text

A `<nav>`, `<form>`, `<table>`, `<article>`, `<aside>`, `<main>`, `<ul>`, `<ol>`, `<dl>`, `<menu>`, `<search>`, `<fieldset>`, `<header>` or `<footer>` is found by its name: its `aria-label`, the text `aria-labelledby` points to, its `<caption>` or its `<legend>`. A heading inside a form does not name it; `aria-labelledby` does. One whose whole name is the label comes before a box that only has the label in its text, and `INSIDE 'Login' form` finds a form named "Login form" too. Where a section and a list in it have one name, the container is the section. Only `INSIDE` sees these: `CLICK 'Login'` and `NEAR 'Login'` never take the form.

A window that is open is where a step looks: while an `aria-modal` window or a modal `<dialog>` is open, the page under it is not searched unless what is there is on top, and nothing in an `inert` part of the page ever is. A step needs no `INSIDE` to tell the window's 'Share' from the page's.

---

## Assertions

### VERIFY

```hunt
VERIFY that 'Welcome' is present
VERIFY that 'Error' is NOT present
VERIFY that 'Spinner' is hidden
VERIFY that 'Modal' is visible
```

Hard assertion. Failure stops the hunt. Uses a polled visible-text probe with `DefaultTimeout` deadline.

The text stands in quotes, and after it comes `is` (or `are`), `NOT` if need be, and `present` or a state. A line that says anything else is an error when the hunt is read, naming the words it does not understand: `VERIFY that 'Error' does not exist`, `VERIFY that 'Error' isn't present`, `VERIFY that 'A' and 'B' are present`, `VERIFY that Welcome is present`. A word for the kind of thing may stand beside the text: `VERIFY that the 'Save' button is enabled`. A place is said with a qualifier: `VERIFY that 'A' in the cart is present` and `INSIDE 'Orders' row 'Bob'`, without `with`, are errors too.

`NEAR`, `ON HEADER`, `ON FOOTER` and `INSIDE` say where the text is looked for, and nothing outside it is read:

```hunt
VERIFY that 'Paid' is present INSIDE 'Orders' row with 'Alice'
VERIFY that 'Paid' is NOT present NEAR 'Bob'
VERIFY that 'Cart: 2' is present ON HEADER
```

- `INSIDE` reads the container, or the table row in it, that an action would look in.
- `NEAR` reads the item the anchor is in: its table row, its list entry, its card, its form row, the dialog around it. Where it is in none, it reads what is within 500 pixels of it. The row above is not near, however close it is.
- `ON HEADER` reads `<header>` and `<nav>`, `ON FOOTER` reads `<footer>`, and what has their ARIA roles.

What a qualifier names has to be on the page, for `is NOT present` too: `'Paid' is NOT present NEAR 'Bob'` fails with `near anchor not found` when there is no Bob. A failure says what text was read there.

### VERIFY SOFTLY

```hunt
VERIFY SOFTLY that 'Optional Banner' is present
VERIFY SOFTLY that 'Legacy Text' is NOT present
```

Non-fatal. Logs a warning but execution continues. Single-shot (no retry loop).
The state forms work too — `VERIFY SOFTLY that 'Submit' is disabled` reads the
button's state, once.

### VERIFY VISUAL

```hunt
VERIFY VISUAL 'Company logo'
VERIFY VISUAL the 'Revenue chart' element
VERIFY VISUAL 'Badge' INSIDE 'Basket'
```

Compares how the element looks with a saved baseline image. The first run has
nothing to compare with: it saves `visual_baselines/<name>_<hash>.png` next to
the `.hunt` file and passes. Later runs fail if the element changed size or if
more than 1% of its pixels differ. Commit the baselines — they are the expected
result — and delete one to accept a new look. A baseline is kept per browser,
since Chromium and Firefox do not render alike: Chromium's is
`<name>_<hash>.png`, Firefox's `<name>_<hash>_firefox.png`, and each browser's
first run saves its own.

### VERIFY FIELD

```hunt
Verify 'Email' field has value 'user@example.com'
Verify 'Heading' field has text 'Dashboard'
Verify 'Search' field has placeholder 'Type to search...'
```

Full element resolution + state verification. Supports `text`, `value`, `placeholder` kinds.

### Element State Verification

```hunt
VERIFY that 'Terms' is checked
VERIFY that 'Newsletter' is unchecked
VERIFY that 'Submit' is enabled
VERIFY that 'Submit' is disabled
VERIFY that 'Modal' is visible
VERIFY that 'Toast' is hidden
VERIFY that 'Option B' is selected
VERIFY that 'Email' is focused
```

States: `checked`, `unchecked`, `enabled`, `disabled`, `visible`, `hidden`, `selected`, `focused`. Any other word there is an error when the hunt is read. `NEAR`, `ON` and `INSIDE` say which control is asked: `VERIFY that 'Save it' is checked NEAR 'Billing'`.

`focused` is where the keyboard is: the element the browser has focused, in an iframe or a web component too, or the option a combobox stands on. A failure says what has the focus instead. An app that shows its focus with a class, as apps for a TV do, names it in `manul.config.json`: `"focused_selector": ".focus"`. Every element it matches is then focused, unless it is hidden or something covers it.

---

## Data & Variables

### @var Declaration

```hunt
@var: {base_url} = https://example.com
@var: {timeout} = 30
```

`@var:` values are stored at **LevelMission** scope. They shadow globals and are shadowed by step/row variables.

### SET

```hunt
SET {discount} = 10%
SET {full_name} = '{first_name} {last_name}'
```

`SET` writes to **LevelStep** scope.

### EXTRACT

```hunt
EXTRACT the 'Price' into {total}
EXTRACT the 'Username' into {current_user}
```

Reads the element's text/value and stores it in **LevelRow** scope.

NEAR, INSIDE and ON say where to look, and nothing outside it is read:

```hunt
EXTRACT 'Price' NEAR 'Snow Leopard' into {price}
EXTRACT 'Email' INSIDE 'Users' row with 'John' into {email}
EXTRACT 'Version' ON 'footer' into {version}
EXTRACT 'Price' into {price} NEAR 'Snow Leopard'
```

They stand before `into` or after the variable; anything else after it is an
error when the hunt is read.

### PRINT

```hunt
PRINT 'Current total: {total}'
PRINT 'Debug: user={current_user}, role={role}'
```

Outputs to the semantic logger at `ActionDetail` level.

### Variable Substitution

Variables are interpolated at **runtime** using the precedence chain:

```
Row > Step > Mission > Global > Import
```

Syntax: `{var_name}`, `${var_name}`, or `$var_name`.

---

## Waiting

```hunt
WAIT 2
WAIT 1.5
Wait for 'Spinner' to be hidden
Wait for 'Results' to be visible
Wait for 'Toast' to disappear
WAIT FOR RESPONSE "api/users"
```

| Command | Behavior |
|---------|----------|
| `WAIT <seconds>` | Pause execution |
| `WAIT FOR '<target>' to be <state>` | Poll element state until deadline |
| `WAIT FOR RESPONSE "<pattern>"` | Block until network response matches URL suffix |

States for `WAIT FOR`: `visible`, `hidden`, `disappear`, `enabled`, `disabled`.
It waits up to 15s: longer when `timeout` is longer, and only as long as
`timeout` when that is under its default of 5s.

`NEAR`, `ON HEADER`, `ON FOOTER` and `INSIDE` say where the element stands, before
the state or after it, and read the same place as in `VERIFY`:

```hunt
WAIT FOR 'In stock' NEAR 'Manul Plush'
WAIT FOR 'Loading' to disappear INSIDE 'Orders'
```

While what a qualifier names is not on the page the wait goes on, `to disappear`
too, and in the end fails naming what is missing.

Actions wait for their target on their own. A CLICK, FILL, SELECT, CHECK,
HOVER, DRAG, UPLOAD or EXTRACT whose target is not on the page yet — products
loaded by AJAX, a form that appears after a click — looks again every 250ms
until it is there or `timeout` (default 5s) has passed. So no `WAIT FOR` is
needed in front of an action on something that is still arriving; it is for
waiting on something *else*, such as a spinner going away while the old
content is still on the page.

---

## Control Flow

### IF / ELIF / ELSE

```hunt
IF 'Dashboard' is present:
    Click the 'Logout' button
ELIF {role} == 'admin':
    Click the 'Admin Panel' link
ELSE:
    Click the 'Login' button
```

The indentation closes a block. An `END IF`, `END REPEAT`, `END FOR` or
`END WHILE` at its indentation is optional; one that closes nothing, and an
`ELSE` with no `IF`, is an error when the hunt is read.

Conditions supported:
- Element presence: `'<target>' is present`, `'<target>' is NOT present`
- Element existence: `button '<target>' exists`, `field '<target>' not exists`
- Variable equality: `{var} == 'value'`, `{var} != 'value'`
- Variable containment: `{var} contains 'substring'` (`CONTAINS` in any case)
- Truthy check: `{var}` (bare variable, true if non-empty and not `"false"`/`"0"`/`"null"`)

`NEAR`, `ON HEADER`, `ON FOOTER` and `INSIDE` say where a text or an element is looked for, as they do in `VERIFY`:

```hunt
IF 'Paid' is present INSIDE 'Orders' row with 'Bob':
    PRINT 'Bob has paid'
WHILE button 'Remove' exists INSIDE 'Basket':
    Click the 'Remove' button INSIDE 'Basket'
```

A condition asks one thing. `IF 'A' is present and 'B' is present:` is an error when the hunt is read, and so are one with `or` and `IF {x} == 'a' and {y} == 'b':`. Ask for both with an `IF` inside the `IF`, for either with an `ELIF`.

A condition is read to its end. A word for the kind of thing may stand beside the quoted text (`the 'Save' button exists`, `dialog 'Cookies' is present`); any other word is an error when the hunt is read, and names what was not understood: `'A' is present in the cart`, `'A' exists 3 times`, `'A' is present == true`. A NOT belongs to what is asked: write `'A' not exists` and `'A' is NOT present`, not `not 'A' exists` or `'A' never exists`, and `{x} != 'a'`, not `not {x} == 'a'`.

A condition does not wait. While what a qualifier names is not on the page the condition is false whichever way it asks: with no Bob, neither `'Paid' is present NEAR 'Bob'` nor `'Paid' is NOT present NEAR 'Bob'` holds, and `ELSE` runs. The log says what was missing.

Either side of a comparison may be quoted, a `{placeholder}` or a `$name`.
Placeholders take the values they have when the condition is asked, `@var:`
values among them. A variable followed by an operator not listed here
(`{n} > 3`) fails the step.

### WHILE

```hunt
WHILE 'Next' is present:
    Click the 'Next' button
```

Capped at 100 iterations to prevent infinite loops.

### REPEAT

```hunt
REPEAT 3 TIMES:
    Click the 'Add Item' button

REPEAT 5 TIMES as {i}:
    PRINT 'Iteration {i}'
```

Default loop variable is `{i}`. It belongs to the loop: after the loop it is
what it was before, so nested loops may both count with `{i}`. The count may be
a `{placeholder}`, read when the loop starts — after a `SET`, or from a data
row. A count below zero fails the step.

### FOR EACH

```hunt
FOR EACH {item} IN {items}:
    Fill 'Search' field with '{item}'
    Click the 'Search' button
```

The collection variable is split on commas. `{items}` might be set to `"apple,banana,cherry"`.

---

## Hooks

### SETUP

```hunt
[SETUP]
    CALL GO helpers.seed_db
    SET {token} = abc123
[END SETUP]
```

Runs **before** the mission body. If setup fails, the mission aborts (fail-fast). Variables set during setup persist into the mission.

### TEARDOWN

```hunt
[TEARDOWN]
    CALL GO helpers.cleanup_db
    PRINT 'Teardown complete'
[END TEARDOWN]
```

Runs **always**, even if setup or the mission fails, and after Ctrl+C (for at most a minute). Its failure is logged and does not fail a hunt that passed: its steps are in the report and not counted. Variables set during teardown persist until the hunt ends.

---

## Extensions

### CALL GO

```hunt
CALL GO mypackage.helpers.generate_token "admin" into {token}
CALL GO math.add 5 10 to {result}
CALL GO {helpers}.echo "hello" with args: 'a' 'b' into {out}
```

Invokes a registered Go handler. Supports `@script:` aliases, positional arguments, and `into` / `to` result binding.

### USE / CALL (Step Blocks)

```hunt
USE LoginBlock
CALL LoginBlock
```

Inlines an imported step block at parse time. `USE` and `CALL` are aliases.

---

## Debugging

### PAUSE

```hunt
STEP 5:
    PAUSE
    Click the 'Confirm' button
```

Enters the interactive debugger. In TTY mode, presents a terminal prompt. In pipe mode (stdin not a TTY), emits `\x00MANUL_DEBUG_PAUSE\x00` markers.

### DEBUG VARS

```hunt
DEBUG VARS
```

Prints all variables across all scopes (ROW, STEP, MISSION, GLOBAL, IMPORT).

### Interactive Debugger Commands

When paused (`--debug` or `PAUSE`):

| Command | Action |
|---------|--------|
| `next` / Enter | Execute current step, pause at next |
| `continue` | Free-run until next breakpoint |
| `debug-stop` | Clear all breakpoints, free-run to end |
| `explain` / `explain-next` | Score candidates and print breakdown |
| `explain-next {"step":"..."}` | Score an overridden step text |
| `highlight <xpath>` | Magenta outline on specific element |
| `abort` | Stop hunt execution |

---

## Structural Commands

| Command | Purpose |
|---------|---------|
| `STEP N: Label` | Logical grouping label (no execution effect) |
| `USE <Block>` | Inline imported step block |
| `CALL <Block>` | Alias for `USE` |
| `DONE.` | Terminates file; subsequent lines ignored |

---

## Complete Command Reference

| Command | Category | Example |
|---------|----------|---------|
| `NAVIGATE` | Navigation | `NAVIGATE to 'https://example.com'` |
| `SWITCH TO TAB` | Navigation | `SWITCH TO TAB 1` |
| `CLICK` | Interaction | `Click the 'Submit' button` |
| `DOUBLE CLICK` | Interaction | `DOUBLE CLICK the 'Copy' button` |
| `RIGHT CLICK` | Interaction | `RIGHT CLICK the 'Menu' element` |
| `FILL` | Interaction | `Fill 'Email' field with 'user@example.com'` |
| `TYPE` | Interaction | `Type 'hello' into the 'Search' field` |
| `SELECT` | Interaction | `Select 'Option A' from the 'Category' dropdown` |
| `CHECK` | Interaction | `Check the checkbox for 'Terms'` |
| `UNCHECK` | Interaction | `Uncheck the checkbox for 'Subscribe'` |
| `HOVER` | Interaction | `Hover over the 'Profile' menu` |
| `DRAG` | Interaction | `Drag 'Source' and drop it into 'Target'` |
| `UPLOAD` | Interaction | `Upload '/path.png' to 'Avatar'` |
| `PRESS` | Keyboard | `PRESS Control+A`, `PRESS ArrowDown 3 TIMES`, `PRESS Enter THEN Escape` |
| `SCROLL` | Navigation | `SCROLL DOWN inside the 'List'` |
| `WAIT` | Timing | `WAIT 2` |
| `WAIT FOR` | Timing | `Wait for 'Spinner' to be hidden` |
| `WAIT FOR RESPONSE` | Network | `WAIT FOR RESPONSE "api/users"` |
| `VERIFY` | Assertion | `VERIFY that 'Welcome' is present` |
| `VERIFY SOFTLY` | Assertion | `VERIFY SOFTLY that 'Banner' is present` |
| `VERIFY VISUAL` | Assertion | `VERIFY VISUAL 'Company logo'` |
| `VERIFY FIELD` | Assertion | `Verify 'Email' has value 'user@example.com'` |
| `EXTRACT` | Data | `EXTRACT the 'Price' into {total}` |
| `SET` | Data | `SET {name} = Alice` |
| `PRINT` | Data | `PRINT 'Done: {name}'` |
| `CALL GO` | Extension | `CALL GO helpers.auth into {token}` |
| `USE` / `CALL` | Modular | `USE LoginBlock` |
| `IF` / `ELIF` / `ELSE` | Control | `IF 'X' is present: ...` |
| `WHILE` | Control | `WHILE 'Next' is present: ...` |
| `REPEAT` | Control | `REPEAT 3 TIMES: ...` |
| `FOR EACH` | Control | `FOR EACH {i} IN {items}: ...` |
| `PAUSE` | Debug | `PAUSE` |
| `DEBUG VARS` | Debug | `DEBUG VARS` |

---

## DSL Rules

1. **Every word counts.** An action, a `VERIFY` or a condition with words the engine does not read is an error when the hunt is read, before any step runs.
2. **Case-insensitive.** `NAVIGATE`, `navigate`, and `Navigate` are identical.
3. **Quotes matter.** Target labels go in single quotes: `'Login'`. Values can use single or double quotes.
4. **Indentation is 4 spaces.** Block bodies under `IF`, `WHILE`, `REPEAT`, `FOR EACH`, `STEP` must be indented.
5. **Comments start with `#`.** Inline and line-leading comments are ignored.
6. **`DONE.` terminates parsing.** Nothing after it is read.
7. **Variable interpolation is runtime.** `{var}` is resolved when the command executes, not when it parses (except `@var:` which is parsed into scope).
8. **Setup runs first, teardown runs last.** Teardown executes even if setup or mission fails.
