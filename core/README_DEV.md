<p align="center">
    <img src="images/manul.png" alt="Manul Browser mascot" width="160" />
</p>

# 😼 Manul Browser Engine 0.1.7 — Deterministic Web & Desktop Automation Runtime

> **Developer README.** The user-facing tour lives in [README.md](README.md); this file is the
> engineering manual: project structure, runtime architecture, extension points, configuration,
> testing, and release mechanics.

**Status: Alpha.** Solo-developed, battle-tested against synthetic DOM suites and real sites.
No stability promises; the core claim is transparency — every resolution is explainable.

---

## 📁 Project Structure

```
cmd/manul           CLI entry point → produces the `manul` binary
cmd/manul-mcp       MCP server → `manul-mcp`, built without the engine; runs `manul serve`
pkg/agent           Embedding facade: agent.Session (Launch/Attach/Connect,
                    Read/ReadText/Step/Run/Map, Lookup, PageState)
pkg/outcome         Step/run/read/map results + LLM renderers (aliased by pkg/agent)
pkg/cdp             CDP WebSocket transport + domain wrappers (per-frame contexts)
pkg/browser         Browser/Page interfaces, CDP backend, Chrome process lifecycle
pkg/runtime         DSL execution: probe → filter → score → resolve → act;
                    control flow, ScopedVariables, [SETUP]/[TEARDOWN], registries
pkg/worker          Worker / WorkerPool / PortAllocator (parallel directory runs)
pkg/dom             ElementSnapshot (40 normalized fields)
pkg/heuristics      In-page JS probes (snapshot, visible-text, xpath, extract, page-text)
pkg/scorer          Deterministic 4-channel scorer + contextual qualifiers
pkg/dsl             .hunt parser, imports/@script aliases, command AST
pkg/explain         ExecutionResult / HuntResult / candidate explainability types
pkg/report          Per-hunt HTML report + aggregate index.html + run_history.jsonl
pkg/config          Config struct, JSON file + MANUL_* env + defaults
pkg/pages           Page-name registry (pages/<site>.json, auto-populate)
pkg/scan            manul scan: flat + --full landmark-grouped drafts
pkg/daemon          @schedule: watcher (manul daemon)
pkg/record          manul record: interaction recorder
pkg/utils           Semantic logger (Block/Action/Detail), error types
tools/winres        Version block + manifest for the Windows release builds (.syso)
contracts/          Frozen public-surface contracts (MANUL_*_CONTRACT.md ×8 + extension)
docs/               User documentation
examples/           Sample .hunt files
.claude/skills/     Deep-dive engineering guides (scoring, concurrency, DSL, testing)
```

`AGENTS.md` is the long-form internals map for both humans and AI assistants working in this repo.

---

## 🏛️ Architecture — the engine as a runtime

One deterministic pipeline serves every consumer (CLI runs, agent commands, embedding API):

```
.hunt line ──► pkg/dsl (parse) ──► pkg/runtime (dispatch)
                                        │
                          snapshot probe (pkg/heuristics, JS)
                                        │
                          37-field ElementSnapshot (pkg/dom)
                                        │
                          4-channel scorer (pkg/scorer)
                                        │
                     threshold check ──► CDP action (pkg/cdp Input.*)
                                        │
                     ExecutionResult (pkg/explain) ──► report / StepOutcome
```

- **No LLM in the loop.** Resolution is 100% the deterministic scorer; same page + same step ⇒ same result.
- **Native CDP.** One external dependency (`gorilla/websocket`); trusted `Input.*` events at real
  coordinates; per-frame execution contexts for iframes/OOPIF.
- **True concurrency.** No GIL: `pkg/worker` runs whole hunts in parallel goroutines, one
  `Runtime`+`Page`+`ChromeProcess` per worker (`go test -race`-verified).

---

## ✨ Key Features (dev view)

- Full `.hunt` DSL: control flow (`IF/ELIF/ELSE`, `WHILE`≤100, `REPEAT` with `{i}`, `FOR EACH`),
  contextual qualifiers (`NEAR`, `ON HEADER/FOOTER`, `INSIDE`), waits, strict assertions
  (`VERIFY … has value|text|placeholder`), `MOCK`, `PRINT`, `SCREENSHOT`, `OPEN APP`.
- Agent surface: `manul schema | map | read | run-step` emit compact JSON on stdout (logs → stderr),
  attach to a running browser over `--cdp`
  (`failure_reasons`: `ok, not_found, ambiguous, timeout, verify_failed, action_failed`).
- Embedding API `pkg/agent`: `Connect/Launch/Attach → Session.{Step,Run,Read,ReadText,Map,Lookup,PageState}` +
  prompt-ready renderers (`RenderForLLM`, `DescribeForLLM`, `DescribePageChange`).
- Explainability: `--explain` prints top-5 per-channel rankings; debug wire protocol
  (`MANUL_DEBUG_PAUSE`/`MANUL_EXPLAIN_NEXT` NUL-markers) for non-TTY drivers.

### 🧹 [SETUP] / [TEARDOWN] hooks and inline `CALL GO`

```hunt
@script: {db} = testdata.Seed

[SETUP]
    CALL GO {db}.CreateUser "{email}" into {user_id}
[END SETUP]

STEP 1: …
    CALL GO api.FetchOTP "{email}" into {otp}

[TEARDOWN]
    CALL GO {db}.Cleanup "{email}"
[END TEARDOWN]
```

Handlers are **registered in-process before the run** (no filesystem imports):

```go
runtime.RegisterGoCall("api.FetchOTP", func(ctx context.Context, inv runtime.GoCallInvocation) (any, error) {
    return fetchOTP(inv.Args[0])
})
```

`[SETUP]` failure marks the mission `broken` and skips browser steps; `[TEARDOWN]` always runs
after a successful setup. Returned scalars land in the `into {var}` target; returned maps set
multiple variables.

### 📋 `@var:` declarations and `@script:` aliases

Five-level `ScopedVariables` precedence: **row > step > mission > global > import**.
`@script: {alias} = package.Func` aliases a registered `CALL GO` handler path.

### 🏷️ `@tags:` + `--tags` filter

`@tags: smoke, auth` in the header; `manul --tags smoke dir/` runs only matching hunts
(env: `MANUL_TAGS`).

### 🎛️ Custom Controls & the page registry

```go
runtime.RegisterCustomControl("Checkout Page", "React Datepicker",
    func(ctx context.Context, page browser.Page, inv runtime.CustomControlInvocation) error {
        // inv.ActionType / inv.Value / inv.Variables; drive the widget via page.EvalJS(...)
        return nil
    })
```

Page names come from `pages/<site>.json` (auto-populated `Auto: domain/path` placeholders;
longest-prefix site matching). `"*"` registers an any-page control. Registries are
`sync.RWMutex`-guarded package globals — register at process init, **never** while workers run
(`ResetRuntimeRegistries()` is test-only).

### 🐹 Public Go API (`pkg/agent`)

```go
sess, _ := agent.Connect(ctx, agent.Options{Port: 9222}) // attach or launch+own
defer sess.Close()
out, _ := sess.Step(ctx, "Click the 'Login' button")     // StepOutcome{OK, Reason, Score, Near}
res, _ := sess.Run(ctx, huntScript)                      // RunOutcome + per-step results
```

Failures carry a typed `Reason` and `Near` candidates — branch on values, not error strings.
One `Session` = one page = one goroutine; use `pkg/worker` for parallel suites.

### 🧠 Deterministic resolution — no LLM in the loop

Weights are (`cache 2.0 · semantics 0.60 · text 0.45 ·
attributes 0.25 · proximity 0.10`) and frozen by `contracts/MANUL_SCORING_CONTRACT.md` +
golden-number tests. Don't touch weights without bumping the contract.

---

## 💻 System Requirements

- **Go ≥ 1.26** (build only; the artifact is a single static binary)
- **Google Chrome / Chromium** on `PATH` (or `--executable-path`); CDP is Chromium-only by design
- Linux / macOS / Windows

---

## 🛠️ Installation

### From source (dev mode)

```bash
git clone https://github.com/alexbeatnik/manul-browser.git
cd manul-browser/core
make build            # → ./manul
make install          # → ~/.local/bin/manul
make install-system   # → /usr/local/bin/manul
```

### From the module

```bash
go install github.com/alexbeatnik/manul-browser/core/cmd/manul@latest
go install github.com/alexbeatnik/manul-browser/core/cmd/manul-mcp@latest   # the MCP server, if you want it
```

---

## ⚙️ Configuration (`manul.config.json`)

Read from the CWD; layering (highest → lowest): **CLI flags → `MANUL_*` env → JSON file → `config.Default()`**.

| Key | Default | Env | Description |
|---|---|---|---|
| `headless` | `false` | `MANUL_HEADLESS` | Hide the browser window. |
| `browser` | `"chromium"` | `MANUL_BROWSER` | `chromium` (launch) or `electron` (attach over CDP). |
| `browser_args` | `[]` | `MANUL_BROWSER_ARGS` | Extra Chrome launch flags. |
| `channel` | — | `MANUL_CHANNEL` | Binary channel: `chrome`, `msedge`, `chromium`, … |
| `executable_path` | — | `MANUL_EXECUTABLE_PATH` | Explicit Chrome/Electron binary. |
| `cdp_endpoint` | — | `MANUL_CDP_ENDPOINT` | Attach to a running Chrome instead of launching. |
| `timeout` | `5000` | `MANUL_TIMEOUT` | Action timeout (ms). |
| `nav_timeout` | `30000` | `MANUL_NAV_TIMEOUT` | Navigation timeout (ms). |
| `disable_cache` | `false` | `MANUL_DISABLE_CACHE` (inverse alias: `MANUL_SEMANTIC_CACHE_ENABLED`) | Disable in-session DOM snapshot cache. |
| `workers` | `1` | `MANUL_WORKERS` | Parallel hunt files (worker pool). |
| `retries` | `0` | `MANUL_RETRIES` | Retry failed steps N times. |
| `verify_max_retries` | `15` | `MANUL_VERIFY_MAX_RETRIES` | VERIFY re-poll budget. |
| `screenshot` | `"on-fail"` | `MANUL_SCREENSHOT` | `none` / `on-fail` / `always`. |
| `html_report` | `false` | `MANUL_HTML_REPORT` | Generate HTML report. |
| `explain_mode` | `false` | `MANUL_EXPLAIN` | Per-channel scoring output. |
| `debug_mode` | `false` | `MANUL_DEBUG` | Pause before every step. |
| `break_lines` | `[]` | — | 1-based breakpoint lines (with debug). |
| `tags` | `[]` | `MANUL_TAGS` | Tag filter. |
| `tests_home` | `"tests"` | `MANUL_TESTS_HOME` | Default output dir for new hunts/scans. |

---

## 🖥️ CLI Usage

```bash
manul file.hunt | dir/ | .            # run (implicit `run` subcommand); `-` reads stdin
manul --headless --html-report dir/   # CI mode
manul --tags smoke --retries 2 dir/   # filter + retry
manul --workers 4 dir/                # parallel pool
manul --debug --break-lines 12,20 f.hunt
manul --explain f.hunt
manul --cdp http://127.0.0.1:9222 --target 'url=app.local' f.hunt

manul scan <URL> [--full] [--output draft.hunt]
manul record <URL> [output.hunt]
manul daemon dir/ --headless          # @schedule: watcher
manul pages [list|migrate]
manul controls list

# agent commands (JSON on stdout, logs on stderr)
manul schema
manul map        [--cdp …] [--tab s] [--max-per-group 8] [--include-unlabeled]
manul read 'Lbl' [--cdp …] [--selector css] [--max-chars n]
manul run-step "Click the 'Login' button" [--cdp …] [--compact]
```

Flags may appear before or after positionals (interleaved parsing, same as the Python CLI).
Exit codes: `0` success, non-zero on any failed hunt/step.

---

## 🧪 Tests

```bash
go test ./...                 # full unit + synthetic suite (21 packages)
go test -race ./pkg/worker/   # concurrency contract
go vet ./...
```

Scoring golden numbers live in `pkg/scorer` tests and must stay identical to the Python
engine's (`scoring_math`). Deep-dive guides: [.claude/skills/](.claude/skills/) —
scoring-heuristics, concurrency-rules, adding-dsl-commands, extensions-and-go-calls,
testing-manul-browser, hunt-authoring.

**Adding a DSL command:** parser case in `pkg/dsl/parser.go` (+`CommandType`), dispatch in
`pkg/runtime/runtime.go:executeCommand`, tests in both packages, and — if it's public surface —
the DSL contract + `manul schema` verbs list.

---

## 🔖 Version Bump

`const version` in `cmd/manul/main.go` is the single source of truth (reported by
`manul --version` and the agent schema, **no `v` prefix**). Bump it together with:
the git tag (`v0.1.7` — Go needs the prefix), README badges/notes, and the
`"version"` field in every `contracts/MANUL_*_CONTRACT.md`. Keep it in lockstep with the
binding versions in `bindings/python/manul/__init__.py` and `bindings/node/package.json`,
and with `const version` in `cmd/manul-mcp/main.go`, which ships in the same release.

Pushing the bump to `main` releases everything. `release.yml` builds the binaries,
creates the GitHub Release and tags `core/vX.Y.Z`; `publish.yml` builds the PyPI and npm
packages with `bindings/build-packages.sh`, smoke-tests each on its own platform, and
uploads them. **That upload cannot be undone** — bump the version when the code on `main`
is the code to ship. A push that leaves the version alone publishes nothing.

---

## 📜 Release Notes: 0.2.4

Not released yet.

**Changes a suite may notice**

- Of several elements that have all the words of a name, the one that has
  them as written is taken: the phrase first, then the same words with
  others between them, then another order. They scored the same, and `CLICK
  the 'Change order' button` clicked "Order change log" when it came before
  "Change order now". In a label the phrase scored less than its words
  anywhere, so `FILL 'First name'` could take "First and last name".
- `WAIT FOR` and `WAIT FOR SELECTOR` give up after `timeout` when it is under
  its default of 5 s. They went on for 15 s whatever `--timeout 2s` said.
  A longer `timeout` shortens nothing: with 10 s they wait 15 s, as before.

**Fixes**

- **A name with its words in another order is reported.** `'вісімки Нерівні'`
  still finds "Ритм Нерівні вісімки", as `'CPU of Chrome'` is meant to find
  "Chrome CPU", but the run now warns that the page has it otherwise. A
  mistyped name passed with nothing said.
- **A run of several files that all passed counts them**: `7/7 hunt file(s)
  passed`. Only a run with a failure did.

**Tests**

- E2e hunts `word_order`, `word_order_swapped` and `wait_short_timeout`, and
  `TestRun_SaysHowManyFilesPassed`. Each fails on 0.2.3.

---

## 📜 Release Notes: 0.2.3

Released on 23 December 2026.

**Changes a suite may notice**

- A `NAVIGATE` the browser cancelled, leaving the page as it was, fails on
  Chromium. It passed, and Firefox failed it already. A server that answers
  204 is one; a download still passes.
- `CLICK the '…' link` (or `button`) no longer takes a heading or a paragraph
  when a link or a button carries the whole name among other words.
- The hunts of one attached run (`--cdp`) stay on the page the run began on.
  Each took the first page the browser listed.
- `FILL` fails when a date, time or number field does not take the value:
  `'31.12.2026'` where the field wants `2026-12-31`. The field was left empty
  and the step passed.
- A box ticked by `CHECK` stays as a later step left it. Every `CLICK` after a
  `CHECK` put it back, so 'Clear all' cleared nothing.
- `VERIFY that 'Save it' is checked NEAR 'Billing'` reads the box near
  'Billing'. `NEAR`, `ON` and `INSIDE` were ignored there, and the first
  'Save it' on the page answered.
- `VERIFY that 'Paid' is present INSIDE 'Orders' row with 'Bob'` reads Bob's
  row. After `present` and `NOT present`, `NEAR`, `ON HEADER`, `ON FOOTER` and
  `INSIDE` were ignored and the text was looked for on the whole page, so a
  line that has them may start to fail, and says what it read. `NEAR` reads the
  item its anchor is in — a row, a list entry, a card, a dialog — or, where
  there is none, 500 pixels around it. A container or an anchor that is not on
  the page fails the step, `is NOT present` too. A container is found as an
  action's `INSIDE` finds it.
- `INSIDE` finds a `<nav>`, `<form>`, `<table>`, `<article>`, `<aside>`, `<main>`,
  `<fieldset>`, `<header>`, `<footer>` or a list by its `aria-label`, by what
  `aria-labelledby` points to, or by its `<caption>` or `<legend>`. It failed with
  `inside container not found`, or took a box that had the label somewhere in its
  text. One named by the whole label now comes before such a box, so a step that
  worked in the box may no longer find what stands beside the named container.
  No other command sees these elements, and `map` is as it was.
- `ON` anything but `HEADER`, `FOOTER` or `THE PAGE` is an error when the hunt is
  read, on an action, a `VERIFY` and a condition. It was taken for the whole
  page: `CLICK 'Save' ON main` clicked whichever 'Save' ranked first. The label
  in `CLICK the button ON THE 'Login' panel` is still the target.
- `IF`, `ELIF` and `WHILE` look where `NEAR`, `ON HEADER`, `ON FOOTER` and `INSIDE`
  point. They were ignored: `IF 'Late' is present NEAR 'Nobody'` ran its body
  wherever the page said Late, so a hunt that has them may take another branch.
  While the place is not on the page the condition is false, `is NOT present`
  and `not exists` too, and the log names what is missing.
- `WAIT FOR`, `HIGHLIGHT`, `VERIFY VISUAL` and `PRESS … ON '<target>'` take `NEAR`,
  `ON HEADER`, `ON FOOTER` and `INSIDE`. They were ignored: `WAIT FOR 'In stock'
  NEAR 'Manul Plush'` was over as soon as anything on the page was in stock. A
  wait may have them after its state too, where they were an unknown state. For
  something `to disappear` the place has to be on the page: near an anchor that
  is not there, the wait fails and names it. A `VERIFY VISUAL` that had a
  qualifier may have a baseline of another element with the name; delete it.
- Anything after the name in `VERIFY that the page is '…'`, and in the same
  condition of an `IF`, `ELIF` or `WHILE`, is an error when the hunt is read. It
  was ignored: `the page is 'Basket' or 'Home'` asked for Basket alone, and
  `IF the page is 'Basket' and 'Zed' is present` ran its body with no Zed.
- A condition that asks two things is an error when the hunt is read, and names
  the words it does not read: `IF 'A' is present and 'B' is present`, `'A' exists
  or 'B' exists`, `{x} == 'a' and {y} == 'b'`. Only the first was asked for, and
  of variables neither: all after the operator was one value, so `==` never held
  and `!=` always did. Put an `IF` inside the `IF` for both, an `ELIF` for either.
- Any other word a condition does not know is an error when the hunt is read. It
  was left out: `IF not 'X' exists`, `'X' never exists` and `no 'X' is present`
  ran their body when X was there, `'X' is present in the cart` wherever X was,
  and `'X' is present == true` never did. So was a NOT in a comparison: `{x} not
  contains 'a'` held when it did. The error gives the form that is read, `'X' not
  exists` or `{x} != 'a'`. A word for the kind of thing may still stand beside
  the text, `dialog 'Cookies' is present`; a hunt with another there, as in
  `offer 'X' exists`, has to drop it.
- Any word an action does not know is an error when the hunt is read, and so is
  one in a `VERIFY`, beside its text or its place. It was left out and the step
  passed: `CLICK 'Remove' in the footer` and `CLICK the second 'Remove' button`
  clicked the first on the page, `CLICK Sign in` looked for "Sign" and clicked
  'Sign up', `TYPE hello into 'Email'` typed "Email", `WAIT UNTIL 'X' is hidden`
  was over with X shown, `SCROLL DOWN to 'X'` moved one screen, `DRAG 'A' to 'B'`
  dragged something else, and `VERIFY that 'Paid' is present INSIDE 'Orders' row
  'Bob'` asked any row. The error names the words. Words for the kind of thing
  and one that names it are read as before, `the 'Pro' plan`; a hunt with others
  has to say it with `NEAR`, `ON` or `INSIDE`, or in a line of its own, and to put
  a name of several words in quotes. The hunt-authoring skill had `DRAG … and drop
  onto`, which was never read either.
- `TYPE 'x'` without `into` and `SELECT 'x'` without `from` are errors when the
  hunt is read, and so is an empty name after either. They typed into the field,
  or chose in the list, that ranked first, and passed.
- `IF button 'X' doesn’t exist`, with a printed apostrophe, is the opposite of
  `exists`. It was the same.
- `EXTRACT 'Price' into {price} NEAR 'Manul Plush'` reads that price. What stood
  after the variable became a part of its name: the step read the first price of
  the page and passed, and `{price}` was never set. Anything but `NEAR`, `ON` and
  `INSIDE` there is an error when the hunt is read.
- `SCROLL` with `NEAR`, `ON` or `row with` is an error when the hunt is read. They
  were left out, and the page or the whole container scrolled.
- `EXTRACT` keeps the quotation marks a text has on the page.
- A `VERIFY` that says something the parser does not read is an error when the
  hunt is read, and names the words. They were left out: `VERIFY that 'X' does
  not exist`, `isn't present` and `is shown` passed when 'X' was on the page,
  `'X' and 'Y' are present` looked for 'X' alone, and a text without quotes,
  `VERIFY that Welcome is present`, passed on every page. `exists` and `the page
  contains 'X'` are errors too: write `is present`.
- `PRESS` fails on a name that is no key's, on Chromium as on Firefox:
  `PRESS ArowDown` pressed nothing and passed.
- An `ELSE` or `ELIF` with no `IF` at its indentation, or after the `ELSE`, is
  an error when the hunt is read, before any step runs. The first failed when
  it was reached; the second never ran.
- A report's file name keeps the letters of any script in the title. Every
  report of a Ukrainian suite was `report_untitled_…`.

**New**

- **`SWITCH TO TAB '<title>'` reaches the other pages of an attached
  browser**: an app's second window, or a view embedded in its first. Krok's
  hunts filled a shop inside the app and could neither read it nor take its
  picture, since Electron gives a `WebContentsView` a page of its own. When
  several pages have the title the step fails and names them. A hunt in a
  browser context of its own still sees only its own tabs.
- **`VERIFY that 'X' is focused`** asks where the keyboard is, in iframes and web
  components too, and a failure says what has the focus. An app that shows its
  focus with a class names it: `"focused_selector": ".focus"` in
  `manul.config.json`, or `MANUL_FOCUSED_SELECTOR`.
- **`PRESS ArrowDown 3 TIMES`** presses a key several times and waits for the
  page after each; `{n} TIMES` takes the number from a variable.
- **`PRESS Enter THEN Escape`** presses keys one right after the other and waits
  after the last.
- **The buttons of a Samsung TV's remote**: with `"tv_keys": "samsung"`, or
  `MANUL_TV_KEYS`, `PRESS MediaPlayPause`, `ColorF0Red` or `Back` reaches the page
  with the key code the TV sends. Chromium only.

**Fixes**

Found testing Krok, an Electron app with a practice site in a view of its own.

- **A link asked for is not the heading with the same words.** A lesson's
  card is one big link with an `<h3>`, and the page's `<h1>` said the same:
  both scored 0.906, the `<h1>` came first, and the step passed with nothing
  opened. The snapshot now says which elements are inside a link or a button,
  and those win a tie; a plain heading asked for as a link or a button loses
  to a control that says more than the name ("Sign in →").
- **`--explain` names the element it chose**: `Element: <h3>, inside a link,
  href="#/task/pw-1-1"`.
- **An attached run keeps its page.** Once Krok had opened its practice view,
  the browser could list that one first, and the next hunt file ran in it: two
  runs of its course in four. The log of every hunt says which page it is on.
  A retry after the page was lost opens it again.
- **A cancelled `NAVIGATE` fails.** The practice view refuses the app's own
  addresses with `net::ERR_ABORTED`, which the engine took for a download, so
  the hunt above passed its `NAVIGATE` and failed later, on a text that could
  not be there.
- **A lost connection says why.** The reason the browser gave was dropped and
  the next call reported "use of closed network connection". Two of Krok's
  long runs lost theirs that way, for a reason not found yet.

Found writing the tests of an app for a TV:

- **Two numbers side by side are two numbers.** The page text glues
  neighbouring inline elements, so a '+10' and a clock read
  "+100:00 / 35:00": `VERIFY that '0:00 / 35:00' is present` failed, and
  `is NOT present` passed. Digits drawn one to an element, with no gap, are
  still one number.
- **A `VERIFY` that is not understood is refused**, and so is an unknown key; see
  above. Two spaces before a state (`is  disabled`) hid it as well.
- **`PRESS {key}` presses the key the variable holds.** The name went to the
  browser as written.
- **A key's name is taken in any case**: `f5` and `insert`, as `enter` was.

Found elsewhere:

- **`manul --help` names every flag of run again.** 0.2.1 gave it a text of
  its own that left out seven, `--jsonl`, `--hooks`, `--debug` and
  `--locale` among them. The VS Code extension up to 0.1.4 reads there which
  flags the engine takes, so on 0.2.1 and 0.2.2 it ran hunts without live
  results, hook scripts or the debugger's first pause. Extension 0.1.5 asks
  `manul run --help`. Found updating the extension to 0.2.2.

Found reviewing the code:

- **`CHECK` in an iframe ticks the box in the iframe.** One known only by the
  text after it could be taken from the page around the iframe, at the same
  path.
- **`INSIDE '…' row with '…'` takes the innermost row.** In a table laid out
  inside another it took the outer row, and deleted the first user for any
  name.
- **A type word after a qualifier belongs to the qualifier.** `CLICK 'Edit'
  NEAR 'Newsletter' checkbox` looked for a checkbox called 'Edit'.
- **`CLICK 'Option 1'` does not choose 'Option 10'.**
- **`CHECK`, `UNCHECK` and a drawn dropdown wait for the requests they start**,
  as `CLICK` and a native `<select>` do. `SELECT` looks for a drawn
  dropdown's option until `timeout`; it looked once, after 300 ms.
- **`CLICK '… dropdown'` finds the dropdown beside its caption in an iframe.**
- **`EXTRACT` finds a table's column by a short word that is not Latin**
  ('Ціна').
- **`FILL` types characters outside Go's and JavaScript's common escapes as
  they are**: the flag of England arrived as "U000e0067…".
- **A byte order mark** at the start of a `.hunt`, a CSV, a JSON data file, a
  JSON fragment of `pages/` or `manul.config.json` is ignored. Excel's "CSV
  UTF-8" lost its first column.
- **`read_text` keeps prose it took for noise**: a long line with both an M
  and a Z, and paragraphs in scripts without spaces.
- **Parallel Firefox workers take a free port each.** The port was chosen
  beforehand, and a second run could take it in between.
- **`@schedule: daily at …` keeps its hour when the clocks change.**
- **`manul scan`** drafts controls inside web components and long labels that
  are not Latin, quotes a label with an apostrophe, and closes its browser on
  Ctrl+C.
- **`END IF`, `END REPEAT`, `END FOR` and `END WHILE` are taken.**
  `dsl-for-llms.md` told models to write them, and each failed the hunt as
  "not yet implemented".
- **`WAIT inf`** fails; it never ended.
- **A long title** no longer makes a report name no file system takes.
- **Firefox's log is read to its end** past a line of over 1 MB. It stopped
  there, and a full pipe can stop the browser.
- **A null a hook or a `CALL GO` handler returns** is an empty variable, not
  "<nil>".
- **Node binding**: a write to an engine that has just exited fails the call;
  it ended the caller's process with `EPIPE`.
- **Python binding**: an engine that was refused at start-up is stopped, not
  left running, and a call to one that has died raises `ProtocolError`, not
  `BrokenPipeError`.
- **Page objects**: `should_see` / `shouldSee` read a text with an apostrophe
  whole.

**Build and CI**

- **The workflows run on Node 24 actions.** GitHub retires Node 20 on its
  runners, and every action here but PyPI's ran on it. The GitHub Actions
  examples in `docs/integration.md` and in `suite_guide` name the new
  versions too.
- **The release smoke drives Chrome for Testing, stable.** `setup-chrome` 1
  installed the latest Chromium snapshot. Linux arm64 keeps Playwright's
  Chromium.

**Tests**

- The Node binding's SIGTERM test waits for the engine's pid, not for the
  file the pid goes into: read while still empty, it gave pid 0, which always
  looks alive, and the test failed on CI after 0.2.2.
- `TestUsage_NamesEveryFlagOfRun` holds `manul --help` to run's flags; it
  fails on 0.2.2.
- e2e: `link_card`, `nav_nothing` and, for attached runs,
  `TestRun_AnAttachedRunStaysOnThePageItBeganOn`,
  `TestRun_ARetryAfterALostPageOpensItAgain`,
  `TestRun_AnAttachedRunSwitchesToAnotherPage` and, on both browsers,
  `TestRun_SwitchToTabStaysInTheHuntsOwnContext`. Each fails on 0.2.2.
- e2e: `glued_numbers`, `glued_numbers_not`, `unknown_key`, `key_names`,
  `key_series`, `tv_keys`, `focus`, `focus_xsite`, `focus_wrong`, `focus_class`,
  `focus_class_wrong`, `verify_where`, `verify_where_frames`,
  `verify_where_soft`, `verify_near_items`, `verify_near_nobody`,
  `verify_near_nobody_not`, `verify_inside_wrong` and `verify_no_header`; unit
  tests for the glued page text, the wordings of VERIFY and its qualifiers, the
  focus, the keys and the two settings. Each hunt fails on the
  engine before its change. A hunt may bring its own `# config:` and be `# only:`
  for one browser.
- e2e: `extract_after_into`, `extract_after_into_nobody` and `scroll_near`; unit
  tests for both lines. Each fails on the engine before its change.
- e2e: `condition_where`, `condition_where_frames`, `region_unknown_click`,
  `region_unknown_state` and `region_unknown_condition`, each failing on the
  engine before its change, and `region_phrase`, which holds what must go on
  being read. `wait_where`, `wait_near_nobody`, `target_where`,
  `highlight_near_nobody`, `visual_near_nobody`, `press_near_nobody`,
  `region_unknown_wait`, `page_is_near`, `page_is_near_condition`, `page_is_or`,
  `page_is_and_condition`, `condition_and`, `condition_or`,
  `condition_compare_and`, `condition_not`, `condition_words`,
  `condition_apostrophe`, `click_words`, `click_second`, `click_no_quotes`,
  `type_no_quotes`, `fill_and_more`, `wait_until_is`, `scroll_to`, `drag_to`,
  `verify_row_no_with`, `verify_in_place`, `type_nowhere` and `select_nowhere` fail
  on the engine before its change too.
  `# expect-fail:` also takes the error of reading the hunt. Unit tests for the
  regions on every action, the qualifiers of a condition, a wait, `HIGHLIGHT`,
  `VERIFY VISUAL` and `PRESS … ON`, and the place that is not there.

---

## 📜 Release Notes: 0.2.2

Fixes. Running two real apps' suites on 0.2.1 found the bugs below, and
each fix comes with a test or an e2e hunt that fails on 0.2.1. The Windows
binaries say what they are, for antivirus heuristics.

**Changes a suite may notice**

These are fixes, but they change what a run does or reports:

- VERIFY finds text where a word begins. `VERIFY that 'shop' is present`
  fails on a page that only says "Workshop", and passed until 0.2.1.
- What a closed `<details>` holds is not found by any step. Open it first:
  its `<summary>` is a button.
- NEAR, ON and INSIDE after a quoted value of `VERIFY … has value` pick the
  field. They were part of the expected value.
- `#/` and `#/sound` are two addresses in `pages/`. A key with no route
  still names every screen that no key with a route does.

**Fixes**

- **CHECK and UNCHECK act on the switch itself, not a box beside it.** A
  switch in a row of its own (`<div><span>Bluetooth</span><button
  role="switch">`), or a `<div role="switch">`, next to a real checkbox:
  `CHECK 'Bluetooth'` ticked the checkbox, and the step passed with the
  log naming Bluetooth. 0.2.1's fix for switches covered only a switch
  with no `<div>` around it, and so did its test. The same holds for an
  element with `role="checkbox"` or `role="radio"`. Found running a
  real app's suite on 0.2.1.
- **A failed VERIFY tells an MCP client what it found.** "target 'Wi-Fi'
  expected state checked, actual state unchecked", as the CLI says. Every
  failed VERIFY but a field's was told as "the expected text or state is
  not on the page": also `is NOT present`, which fails because the text is
  there, and a check of which page is open.

Found testing gryf, a single-page app with its own `gryf://` scheme:

- **What a closed `<details>` holds is not on the page.** Chrome and
  Firefox lay it out, at coordinates of their own, so a closed menu in the
  header that held a button of the page's name was chosen over the page's:
  on Chrome CLICK passed with nothing on the page clicked, on Firefox it
  failed out of the viewport. The snapshot and the map leave out an
  element with a box that `checkVisibility()` calls not drawn.
- **map lists a `<summary>` as a button and a range input as a slider**
  (`[slider — FILL]`). The menu's `<summary aria-label>` was missing from
  the map and a slider was a textbox.
- **WAIT FOR sees the text of an `<output>`**, as VERIFY always did.
- **VERIFY … has value reads the field its target names.** A list inside
  its label, the caption in a `<span>`: the span ranked first, and the field
  beside a caption that was read was the page's only text field ('Нота',
  "A3").
- **NEAR, ON and INSIDE pick VERIFY's field.** `VERIFY 'Навушники' field
  has value 'M-Track Solo' NEAR 'Точність такту'` took everything after HAS
  for the expected value.
- **pages/ keeps the route after the '#'.** `{site}/#/` and `{site}/#/sound`
  were one address, and the file read last named both; a path names its
  page on any site with a scheme and a host (`gryf://app`), not only http
  and https; NAVIGATE goes to a page's first address on the site open now.
  A page with no address to go to says why — an `@url` such as
  `{app}/#/stats` that is not an address is named — where it always blamed
  a JSON fragment.
- **run-step takes `--timeout`**, as run does.
- **A Firefox too busy to open its session is launched again.** One that did
  not answer `session.new` within `response_timeout` still made the session
  and refused the next one ("Maximum number of active sessions"), which a run
  did not take for a browser that does not answer: the hunt was not run.
  Found retesting this release on a busy machine.
- **VERIFY finds text where a word begins.** It was a substring search, so
  `'Рок' is NOT present` failed on a list of «Уроки», and 'Shop' was present
  in "Workshop". Where one element's text begins counts as a word start too,
  though innerText glues it to the word before ("Deep button" + "inner
  clicked"); the end of a match is not held to a word, so 'Work' is still in
  "Workshop".

**Build**

- **The Windows binaries carry a version block and a manifest.** Go writes
  neither, and an executable with no version information, no manifest and no
  signature is what antivirus heuristics expect of malware. `tools/winres`
  writes them as `.syso` files, which the release workflow and
  `bindings/build-packages.sh` make just before they build and nothing
  commits. The manifest is the Microsoft linker's default (`asInvoker`), so
  it changes nothing about how the engine runs. `make build` takes
  `-trimpath`, as the release builds do. `docs/installation.md` says how to
  report a false positive.
- **A release is published only after Windows has started its binaries.**
  The build runs on Linux, which can run only the Linux ones, and a manifest
  Windows could not read would stop a program from starting with nothing to
  notice. `release.yml` now unpacks the Windows archives on a Windows runner
  (arm64 best-effort), starts both programs and reads their version block,
  and a job of its own publishes after that, tagging the commit it built
  rather than whatever `main` holds by then.

**Tests**

- e2e hunt: `switch_in_div`, a switch in a row and a `<div>` switch, each
  beside a checkbox; both fail on 0.2.1.
- `tools/winres`: each program is linked for windows/amd64 and
  windows/arm64 with the generated files, and the version block and
  manifest are read back out of the executable.
- `TestDescribeForLLM_SaysWhatAStepReadAndWhatAFieldHolds` covers a state,
  text that should not be there and the page's name.
- e2e hunts `closed_menu`, `output_wait`, `verify_field_select` and
  `word_start`;
  `TestCLI_MapListsAClosedMenusButtonAndNotItsContents`; run-step
  `--timeout` in `TestCLI_AgentCommandsReadTheConfig`. Each fails on 0.2.1.
- `TestSharedConn_ARefusalAfterAnUnansweredSessionIsNoAnswer`.
- Unit: `pkg/runtime/regressions_022_test.go` (VERIFY field beside a
  caption and with NEAR, NAVIGATE on `gryf://` routes and the reason for no
  address), `TestRegistry_ARouteAfterTheHashNamesAPage`, and the VERIFY
  qualifier cases in `pkg/dsl`.

## 📜 Release Notes: 0.2.1

Fixes. An audit of 0.2.0 found the bugs below, and each fix comes with a
test or an e2e hunt that fails on 0.2.0.

**Changes a suite may notice**

These are fixes, but they change what a run does or reports:

- `WAIT FOR` and `WAIT FOR SELECTOR` wait 15 s, or the configured
  `timeout` when it is longer. They gave up after 15 s whatever the
  timeout said, while a CLICK on the same target waited the full timeout.
- A `FOR EACH` variable is gone after the loop, as a `REPEAT` counter is,
  and a value of the same name it covered is back. It used to keep the
  last item.
- A hunt's `@var:` values are its own. A runtime that runs several hunts
  (a session's, a worker's) kept the hunt before's.
- `WAIT FOR RESPONSE '/api/users'` matches `…/api/users?page=2`. MOCK
  still matches the whole URL, query included.
- A target that ends with a role word is matched without it, as before,
  but a role word earlier in the target is part of the name.
  `CLICK 'Link account'` clicked an "Account" button.
- `manul map`, `manul schema` and `manul serve` refuse an argument they
  do not take, instead of ignoring it.
- `manul serve --cdp <url>` attaches to that browser whatever the config
  says, unless `--launch` is given.
- `manul daemon` retries a failed scheduled hunt as `retries` says, as
  `manul run` does. It ran each one once.
- `manul schema` gives the syntax the parser reads for DRAG, DOUBLE CLICK,
  RIGHT CLICK and SCROLL. An agent that followed it wrote steps that
  failed.

**Fixes**

- **A step of `[SETUP]` or `[TEARDOWN]` reports its own block.** Its
  `step_block` is `[SETUP]` or `[TEARDOWN]`. A teardown step used to carry
  the STEP before it, and a setup step none. Since 0.2.0 a failed cleanup
  no longer fails the hunt, so the VS Code extension's Test Explorer,
  which places results by their block, showed STEP 1 failed in a hunt
  that had passed.
- **Steps:**
  - CHECK and UNCHECK act on a `role="switch"`. CHECK 'Email alerts' on a
    switch checked the nearest real checkbox instead.
  - FILL into a wrapper (`role="textbox"` around the field) types into the
    first field in it that takes text. A hidden input before the real one
    took the value.
  - DRAG between two frames fails and says so. It used to fail with an
    exception from the page.
  - SCROLL inside a container in an iframe scrolls it. The step looked in
    the top document, scrolled nothing, and passed.
- **The debugger:**
  - A CLICK that the dropdown shortcut takes pauses under `--debug`. It
    clicked and moved on without pausing. It also waits for what the
    click set off, as any CLICK does, instead of a fixed 300 or 200 ms.
  - Every pause reads one shared stdin reader. A pause that ended without
    a line, such as an abort from the browser, left a reader of its own
    behind; that reader took the next line, and the next pause waited for
    ever.
- **Tabs:** the tabs a hunt followed are closed with its page, and a tab
  that closed is let go of at once. Each kept a connection open for as
  long as the engine ran, and a session or daemon gathered them.
- **The hunt file** is where relative paths are looked for only while the
  hunt runs. After it, a session's steps still looked beside that file.
- **The DSL:**
  - Empty quotes are an empty value. `FILL 'Email' with '' NEAR 'Billing'`
    typed `' NEAR 'Billing` and had no NEAR.
  - `USE 'Login'` with the name quoted finds the block. The quotes were
    part of the name, and the hunt failed to expand.
  - A `@data:` file's extension counts in any case. `users.CSV` was
    refused.
- **pages/:** an address on a site that a wrapped fragment does not name
  goes into a block of its own site, and the fragment's other site blocks
  are written back as they were. The address went into one taken at
  random, and the fragment was rewritten with that block alone: the other
  sites were gone from the disk.
- **Hook scripts:**
  - A script the engine gives up on — no `ready` in time, a cancelled run,
    no exit after its input closed — is killed with its process group, so
    whatever it started goes too. Only its pid was killed.
  - A script whose handshake failed is waited for. It stayed a zombie for
    as long as the engine ran.
- **`manul daemon`:**
  - A `.hunt` file that cannot be read is named on stderr. It left the
    schedule without a word.
  - A browser that does not answer ends the run's remaining rows. Each
    one waited out the browser in turn; the next run launches a new one.
- **`manul record`:**
  - Labels and values are quoted so the steps read back as recorded. A
    value ending in an apostrophe lost it, and a text area's line break
    split the step in two.
  - It opens `file:///page.html` as given, not as
    `https://file:///page.html`.
  - Ctrl+C stops the recording and closes the browser, writing nothing. It
    killed the engine with the browser and its profile still there.
- **Firefox:**
  - Closing a page with a MOCK removes the intercept before it stops
    listening. In the old order, a request the browser blocked in between
    was answered by nobody and hung.
  - Closing a page also takes away its subscriptions and preload script.
    They gathered on the one shared connection, one set per hunt.
- **MOCK:** a rule replaced while a request was being answered could be
  read half-written: a data race.
- **read_text** (`manul read-text`) leaves out text set at font-size 0,
  and takes a hidden word out only where it stands as a word. "Please log
  in to continue" with a hidden "in" elsewhere came out as "Please log to
  continue".
- **`manul scan`:**
  - It drafts only what a person can reach and read, as `map` does: not
    what is inert, behind an open modal, or set at font-size 0.
  - It opens `file:///page.html` as given, not as
    `https://file:///page.html`.
- **The CLI:**
  - `manul --help`, `-help` and `-h` print the help. They were taken for
    a hunt file to run.
  - `manul pages list` lists the pages the registry names. It printed
    nothing.
  - `manul controls list --hooks <file>` lists the custom controls a hook
    script registers. Without a script the list was always empty, and
    there was no way to give one.
  - `manul daemon` refuses an unknown `--browser` before it starts. It
    used to start and fail each hunt at its scheduled time. It now also lets
    go of its Ctrl+C handler when it ends.
- **The contracts:**
  - The debug contract said version 0.2.1, a version no engine had. A
    test now holds every contract's version, the Python package's and the
    Node package's to the engine's.
  - `conformance/README.md` and `spec/protocol.md` say the conformance
    suite has not been written. They called it required.

**Tests**

- `pkg/runtime/regressions_021_test.go`:
  - `TestSetupAndTeardownStepsReportTheirOwnBlock`;
  - `TestDebug_APauseThatEndsWithoutALineLeavesTheNextItsInput`;
  - `TestDebug_ADropdownShortcutPausesFirst`;
  - `TestForEach_TheLoopVariableIsTheLoopsOwn`;
  - `TestRunHunt_AHuntDoesNotInheritTheLastOnesVars`;
  - `TestRunHunt_TheHuntsFileIsForgottenAfterIt`;
  - `TestExplicitWait_IsAtLeastTheConfiguredTimeout`.
- Blocks 5 and 7 of the audit:
  - `TestSchema_EverySyntaxParsesWithEveryPlaceholder`;
  - `TestQualifiers_OnEveryActionAndEachBounded` (two new cases),
    `TestUse_AQuotedNameIsTheBlocksName`;
  - `TestLoadFile_TheExtensionInAnyCase`;
  - `TestRegistry_AutoPopulateKeepsEverySiteOfAWrappedFragment`;
  - `TestAScriptGivenUpOnIsKilledWithItsChildren`,
    `TestAFailedHandshakeLeavesNoZombie`;
  - `TestCollectScheduledHunts_AHuntThatDoesNotParseIsNamed`,
    `TestRunRows_RetriesAFailedRow`,
    `TestRunRows_ABrowserThatDoesNotAnswerEndsTheRun`;
  - `TestBuildHunt_ReadsBackAsRecorded`,
    `TestWaitForEnter_EndsWithTheContext`.
- Other unit tests:
  - `TestTabs_TheRuntimeLetsGoOfTheTabsItFollowed`;
  - `TestVersion_TheContractsAndBindingsCarryTheEngines`;
  - `TestMockTable_AnAnswerDoesNotRaceAReplacedRule`;
  - `TestBiDiPageClose_SendsOnWhatTheInterceptStillBlocked`,
    `TestBiDiPageClose_TakesAwayWhatThePageAdded`;
  - `TestWaitForResponse_MatchesAnAddressWithAQuery`, on CDP and BiDi;
  - `TestWithScheme_KeepsTheSchemeAnAddressHas` (now in `pkg/utils`, for
    scan and record);
  - `TestIsImplicitRun_HelpIsNotARun`,
    `TestListPages_PrintsWhatTheRegistryNames`,
    `TestServeMode_CDPAttachesWhateverTheConfigSays`,
    `TestFlagsOnly_RefusesAPositionalArgument`,
    `TestDaemon_RefusesAnUnknownBrowserAtOnce`,
    `TestControlsList_ListsWhatAHookScriptRegisters`.
- e2e hunts: `switch`, `wrapped_field`, `role_words`,
  `dnd_between_frames`, `scroll_frame`.
- Other e2e tests: `TestCLI_ScanDraftsOnlyWhatAPersonCanReach`, and
  `TestCLI_ReadTextIsTheMCPToolsReadText` now reads
  `hidden_words.html` too.

## 📜 Release Notes: 0.2.0

Fixes. A review of 0.1.9 reproduced 16 bugs, and all 16 are fixed here.
Each fix comes with a test or an e2e hunt that fails on 0.1.9. Most of the
bugs were in the DSL: values written in when a hunt was read instead of
when it runs, blocks that did not end where they should, and checks that
passed on the wrong thing. A suite run on 0.1.9 found three more: a
browser that never answered held the run for two and a half hours, and
two log lines said more than they knew.

**Changes a suite may notice**

These are fixes, but they change what a run does or reports:

- **A failed `[TEARDOWN]` no longer fails a passed hunt.** Its steps are
  still in the results, but they are not counted in `total_steps`, passed
  or failed.
- **`VERIFY … is checked` and `is unchecked` need a box.** On something
  that is not a checkbox, radio or switch, the step fails, `is NOT checked`
  too. `VERIFY 'Price' is unchecked` used to pass on a `<span>`.
- **`VERIFY SOFTLY '<field>' has text|value|placeholder '…'` is soft.**
  It was taken for the hard check, and its failure stopped the hunt.
- **`IF button 'Pay' exists` is true for a disabled button.**
- **A REPEAT counter belongs to its loop.** After the loop, `{i}` is what
  it was before, or unset. A hunt that read `{i}` after a loop got the last
  value and now gets none.
- **`REPEAT -1 TIMES` fails** instead of passing, and so does an IF on a
  variable followed by an operator Manul does not know (`IF {n} > 3`). That
  condition used to be true whenever `{n}` was set.
- **`@schedule: every 0 minutes` is an error.** It ran every Sunday at
  midnight.
- **A CLICK on a dropdown with NEAR, ON or INSIDE finds it as any element
  is found.** The dropdown shortcut took the first dropdown on the page.
- **A hunt that never ran is not a failed one.** The run's error says
  `N/M hunt file(s) failed, K not run`, or `K/M hunt file(s) not run`.
  Hunts that no page could be opened for, and those after Ctrl+C, were
  counted as failures.
- **The log names the browser and says how the element matched.**
  `Launched Google Chrome (…, temporary profile …)` instead of
  `Launched chromium (…, profile )`, and `Exact match` or `Partial match`
  with the score instead of `High confidence match` for anything over
  0.15.

**Fixes**

- **Values are read when the step runs.** `REPEAT {n} TIMES` and `WAIT {n}`
  take a value that SET or a data row gave `{n}`. The `@var:` value was
  written in when the hunt was read, so `SET {n} = 2` then `REPEAT {n}
  TIMES` ran with the old value. An IF or ELIF condition is kept as written
  too: `IF {role} == 'admin'` with `@var: {role} = admin` became
  `admin == 'admin'`, a condition of no known form, and failed.
- **IF comparisons read the way they are written.** `==`, `!=` and
  `CONTAINS` work in any case and with either side quoted, a placeholder
  or a `$name`. `IF {role} CONTAINS 'guest'` was read as a bare variable,
  which is true whenever it is set.
- **Blocks end where they should.** An IF inside `[SETUP]` or `[TEARDOWN]`
  went on taking the mission's indented lines. Each `[SETUP]`,
  `[END SETUP]`, `[TEARDOWN]` and `[END TEARDOWN]` marker now closes every
  open block, and so does a STEP header indented no deeper than the block.
- **An inner REPEAT leaves the outer counter alone.** With both counting
  with `{i}`, the outer loop's body read the inner loop's last value.
- **A USE inside an imported block uses its own file's blocks.** When
  store.hunt's `Buy` used the `Open` that store.hunt imports from
  common.hunt, a hunt importing `Buy` lost `Open` or ran its own.
- **EXTRACT reads where NEAR, INSIDE and ON point.** In 0.1.9 they were
  parsed and not used, and EXTRACT read the whole page. Now
  `EXTRACT 'Price' NEAR 'Snow Leopard'` reads that product's card and
  `EXTRACT 'Email' INSIDE 'Users' row with 'John'` reads John's row.
  `ON 'footer'` reads the footer.
- **A dropdown gets one click.** The dropdown shortcuts dispatched a click
  and then called `click()`, so a list that toggles opened and closed
  again, and an option was clicked twice.
- **A `[TEARDOWN]` runs after Ctrl+C.** It ran on the cancelled context,
  and every step of it failed without running. It now gets a context of
  its own, limited to a minute like the after-all hooks.
- **`close()` in the Python and Node bindings keeps to its timeout.** The
  wait for the engine's reply to `close` came before the timeout started
  and had no limit, so an engine that stopped answering hung `close()`
  for ever.
- **A browser that does not answer is launched again, and then given up
  on.** A Chrome that took the connection and never answered
  `/json/version` held a run for two and a half hours: the requests for
  Chrome's HTTP endpoint had no time limit. They now wait
  `response_timeout` (30 s), as every command does. A browser the run
  launched is then launched again, and if the new one does not answer
  either, the run ends and the hunts left are not run. With `--workers`,
  each worker does the same.
- **`Заявки` on "Заявки 1" is a partial match.** A query that is only the
  start of an element's text scores up to 0.75, and the log called it a
  high-confidence match. It now says `Partial match`, and `Exact match`
  only when the query is the whole text, label, aria-label, placeholder or
  test id.

**Tests**

- Unit:
  - `pkg/runtime/regressions_020_test.go`: REPEAT, IF, SETUP, STEP,
    VERIFY SOFTLY, EXTRACT, checked/unchecked and TEARDOWN;
  - `TestImport_ANestedUseIsBoundInItsOwnFile`;
  - `TestParseSchedule_RefusesAnIntervalOfZero`;
  - `TestDiscovery_ABrowserThatNeverAnswersIsNotWaitedForForEver`;
  - `TestRunSequential_ABrowserThatNeverAnswersIsLaunchedAgainThenNotRun`,
    with the test binary as a browser that never answers;
  - `TestRunSummary_CountsWhatDidNotRunApart`,
    `TestDescribe_NamesTheBrowserAndItsProfile`,
    `TestClick_TheLogSaysWhetherTheMatchWasExact`;
  - Python: `test_close_is_bounded_when_the_engine_never_answers`;
  - Node: "does not wait past its deadline for an engine that never
    answers close".
- e2e: `extract_scope.hunt` and `dropdown_click.hunt`, on Chrome and
  Firefox.

## 📜 Release Notes: 0.1.9

Mostly fixes. Four rounds of review of the engine found 37 things; 33 are
fixed here, each with a test that failed before it. Testing
Freetter found three more: a browser that stops answering now fails the run
instead of hanging it, and a click no longer scrolls what is already in
view. The README now starts with a whole `.hunt` file.

**Changes a suite may notice**

Fixes, but they change what a run does or reports:

- **Step counts are lower.** A step inside IF, REPEAT, WHILE or FOR EACH
  counts once, and the block that ran it no longer counts as a step of its
  own. A step that failed inside a block was two failures.
- **A cancelled run fails.** Ctrl+C, or a session's context ending, between
  two steps used to leave a run that read as a pass.
- **NEAR, ON and INSIDE apply to every action**, not only to clicks.
  `FILL 'Email' with 'a@b.com' NEAR 'Billing'` fills the Email field near
  Billing; it used to fill the first one and type the qualifier into it.
- **No shortcuts for "shadow" and "dropdown".** A target with either word
  in it is found like any other. FILL typed into the first field of the
  first shadow root, and CLICK took the first combobox on the page.
- **A page's imports are the page's.** A block a page file imports is
  `<page>.<block>`, like its own blocks, and comes with its `@var:` values.
  A hunt that used such a block by its bare name after using the page must
  import it itself.
- **`manul run` attaches when the configuration says so** (`browser_mode:
  attach`, `cdp_endpoint`, `MANUL_CDP_ENDPOINT`); it launched a browser of
  its own. The agent commands read the configuration too.
- **A data row starts with its own values only**, in a session as under
  `manul run`.
- **`after_all` runs** after a failed `before_all` and after Ctrl+C.
- **A click scrolls only what is out of view.** An element already in view
  stays where it is; every element used to be scrolled to the middle of the
  viewport first, so a screenshot after a click may show the page where it
  was.

**Fixes**

- **A menu stays open after the click that opens it.** Freetter's menus
  close when anything scrolls, as many do. The engine scrolled every element
  to the middle of the viewport before clicking it, in view or not, and on
  Firefox the scroll event often came after the click: the account and the
  attach menus closed as they opened, and the next step did not find what
  was in them. Five of Freetter's 23 hunts failed on Firefox, a different
  five each run, with 0.1.8 too. An element in view is no longer scrolled,
  and after a scroll the click waits a frame for the page's scroll event.

- **A browser that stops answering fails the run, and says so.** With Chrome
  hung, `manul run` waited more than seven minutes and wrote nothing, with
  `timeout` 8000 in the config: that bounds the wait for an element, and no
  command to the browser was bounded. A command now waits `response_timeout`
  (30 s by default) and the step fails with "the browser did not answer …: it
  has stopped responding"; the rest of the run does not wait it out again. A
  page stuck in a script fails its run in about that long.
- **`manul-mcp` says it reattached** to a browser it was attached to, under
  `--cdp`, `--attach` or `browser_mode: attach`. It said a new one was opened.

**Fixes from a review of the engine**

- **`manul run` attaches where the configuration says.** It read only
  `--cdp`: `cdp_endpoint`, `MANUL_CDP_ENDPOINT` and `browser_mode: attach`
  were ignored, and it launched a browser of its own.
- **Firefox's one connection outlives the context that opened it.** Every
  page of a Firefox shares one WebDriver BiDi socket, and it closed when the
  context of whoever asked for it first ended — the launch's, or one call's
  timeout — for all of them.
- **A group's after hook runs** when its hunt could not get a page; it was
  skipped after the before hook had run.
- **`--headless=false` and `--explain=false`** turn off what the config or
  `MANUL_*` turned on, under `manul run`, `manul serve` and `manul-mcp`; they
  could only turn it on.
- **The agent commands** (`run-step`, `read`, `read-text`, `map`) read
  `manul.config.json` and `MANUL_*`, and without `--cdp` attach to
  `cdp_endpoint`. They ran with the defaults on 127.0.0.1:9222.
- **"N/M hunt file(s) failed"** counts the files that did not parse on both
  sides: one of them and one failed run read "2/1".
- **`manul record <URL> <file>`** writes to that file, as its contract says;
  the second argument was ignored.
- **`--break-lines`** refuses what is not a line number and replaces the
  config's `break_lines` rather than adding to them.
- A page answer that does not decode is an error, not an empty value.
- **NEAR, ON and INSIDE work on every action that finds an element** — FILL,
  TYPE, SELECT, CHECK, UNCHECK, HOVER, EXTRACT, UPLOAD as well as the clicks —
  in any order, each ending where the next begins. They were read after CLICK
  only, and `FILL 'Email' with 'a@b.com' NEAR 'Billing'` typed
  `a@b.com' NEAR 'Billing` into the first Email field.
- **SELECT in a shadow root** finds its select; it offered no options.
- **EXTRACT reads a table cell in its header's column**, colspans and a
  row's own header counted; a row header shifted it by one. Tables inside
  shadow roots are read too.
- **An editor made with `contenteditable=""` or `"plaintext-only"`** is an
  editor, as `"true"` is.
- **Hidden text is taken out of the page as whole words**: a faded "in" cut
  "login" to "log". A document with no body, such as an SVG, is read.
- **A query with two spaces or a tab** matches the label it names; only the
  page's text had its whitespace folded.
- **Page files:** a page's block may USE another page's block, a page file's
  `@import` is read, and `@expect:` takes each quoted text once. What a page
  imports is the page's: two pages that each import an `Open` run their own
  (the first one read ran for both), and the imported `@var:` values come
  with it (`{item}` was left as written).
- `ELIF` and `ELSE IF` take `@var:` values; `VERIFY Email has value "x"`
  checks the Email field; `SCROLL INSIDE 'Sidebar'` scrolls the sidebar.
- A scan whose answer does not decode is an error, not an empty page.
- **A step inside IF, REPEAT, WHILE or FOR EACH counts once.** The block
  was counted as a step too, so a step that failed in a REPEAT was two
  failures. The block's result is still recorded, with `block: true`.
- **A cancelled run is not a pass.** It stopped before its next step, which
  was never recorded, and every step that was had passed.
- **A data row starts with its own values.** A session runs every row on one
  runtime, and a row that gave no role ran with the row before's.
- **`manul run-step --json` runs `USE <block>`**, as the compact output
  does; it failed with `command "USE" not yet implemented`. Both go through
  `runtime.UseBlock` now.
- **After-all hooks run when before-all failed**, under `manul run` as under
  `manul serve`: a setup that got halfway is what the cleanup is for.
- **After-all hooks run after Ctrl+C.** The `--hooks` script was started on
  the run's context and in the engine's process group, so the signal killed
  it before the engine could run its after-all hooks. It now has a group of
  its own, and after-all a context the signal did not cancel (at most a
  minute).
- **`manul record` records every document the page loads.** Its recorder
  was evaluated once in the first one and read back from the document open
  at the end, so a followed link lost everything. It now runs in every
  document (`browser.Messenger`: a CDP binding, a BiDi channel) and sends each
  interaction as it happens.
- **`VERIFY` on a field waits out a page it cannot read yet**, as `VERIFY`
  on text does; it failed at the first snapshot that could not be taken.
- **A word in the target does not choose the element.** FILL of a target
  with "shadow" in it typed into the first text field of the first shadow
  root, whichever it was, and CLICK of one with "dropdown" in it clicked the
  first combobox on the page when no caption matched. The shadow shortcut is
  gone — the snapshot reads open shadow roots — and the dropdown one keeps
  only its caption search.
- **`manul daemon`:** `every monday at 25:00` is an error, as `daily at
  25:00` was; a scheduled run launches the browser with the configured
  `channel`, `executable_path` and `browser_args`, which it left out.
- **The bindings' `manul` command does not run itself.** Installed without
  its engine and with no `MANUL_BINARY`, it took the first `manul` on `PATH`,
  which was itself, and started itself for ever. Python and Node now skip
  their own command there.
- **The HTML report shows its screenshots** wherever the report and the
  screenshots are: it put `../` before the path, which broke an absolute
  path and any report directory but `reports/`.

**New**

- **`response_timeout`** (milliseconds, default 30000,
  `MANUL_RESPONSE_TIMEOUT`).
- The README starts with a whole `.hunt` file, which runs against the
  quickstart's site.

## 📜 Release Notes: 0.1.8

Fixes from testing Freetter, a social network with a Manul suite of twenty
hunts: windows, an attached browser that restarts, and names that did not
say what they were.

**Fixes**

- **A window's buttons, not the page's under it.** While an `aria-modal`
  window or a modal `<dialog>` is open, a step does not look under it: what
  is in an `inert` part of the page is never a candidate, and what is outside
  the window is not while something covers it. With a 'Поділитися' button in
  the window and one on the page, the page's was chosen and the click was
  covered by the backdrop, `NEAR` text in the window or not. `map` lists only
  what can be reached, too.
- **`INSIDE '<label>' dialog`** finds the window by its `aria-label`. The
  quotes and the word `dialog` were taken as the label, and the step failed
  with "inside container not found". A word after the label (`dialog`,
  `table`, `form`, …) now says what kind of container to prefer.
- **`map` names a window "Dialog: …"**, not "Div: …", and names every
  landmark made by its role after the role.
- **An attached browser that restarts is attached to again.** Every step
  after the restart failed with "use of closed network connection"; the
  write to the dead socket now says the connection closed, and `manul-mcp`
  opens the session afresh, as it does for a closed window.

**New**

- **`manul read-text ['<css>']`**: the MCP tool `read_text` under the CLI,
  the whole page's text when no selector is given.
- **`mute_audio`** (default `true`, `MANUL_MUTE_AUDIO`): a launched browser
  plays no sound. `false` turns it back on.

**Changed behaviour**

- The run history is **`reports/run_history.jsonl`**: it is JSON Lines, and
  as `run_history.json` a reader took it for one JSON document. The first run
  moves an existing `run_history.json` to the new name.
- A launched browser is muted unless `mute_audio` is `false`.
- `map` groups made by a role are named by it: a `<div role="navigation">` is
  "Nav: …", a `<div role="region">` "Section: …".

## 📜 Release Notes: 0.1.7

An MCP server, page objects, and a suite that runs faster than the same one
on Playwright. Most of it was found by driving real sites through the MCP
server — YouTube, Rozetka, Comfy, Allo, books.toscrape — and by writing one
test suite on Manul and on Playwright side by side
([`docs/speed.md`](docs/speed.md)).

**New**

- **`manul-mcp`** serves the engine to Claude Desktop, Claude Code and any MCP
  client — a program of its own, which carries no engine and drives `manul
  serve`: six tools (`step`, `map`, `read`, `read_text`, `run_hunt`,
  `suite_guide`) and the `build_test_suite` prompt, which teaches how to build a
  suite that lives in a repository and runs in CI.
- **Run variables:** `--var name=value` and `MANUL_VAR_<name>`, for `manul run`
  and `manul daemon`. `manul run` takes several targets.
- **Page names in the DSL:** `NAVIGATE to 'Login'`, `VERIFY that the page is
  'Login'`, `IF the page is 'Login':`, and `page_name` in every step's result.
- **Page objects:** a `.hunt` file in `pages/` with `@page`, `@url` (several
  addresses, and `*` patterns: `/catalogue/*/index.html`) and `@expect`, whose
  blocks are the page's actions, used as `USE Login.SignIn` with no `@import`.
  `manul.Page` in Python and `Page` in Node.
- **`browser_args`** from the config and `MANUL_BROWSER_ARGS` reach the browser.
- **Each test starts clean.** Every run of a hunt — each `@data:` row, each
  retry — gets a browser context of its own under `manul run`, its workers, the
  daemon and a session's `run-suite` (`isolate`, default true;
  `--isolate=false` shares one tab as before).
- **Session protocol 1.1:** `open` takes `channel`, `locale` and
  `userDataDir`, and a `run` that fails a step carries the run as
  `error.outcome`.
- **Release archives for `manul-mcp`**, `manul-mcp_<version>_<os>_<arch>`,
  beside the `manul_*` ones. Unpacked into one directory, `manul-mcp` finds
  `manul` beside it. The pip and npm packages ship `manul` only.

**Faster**

- **No action sleeps a fixed time after it acts.** CLICK slept 500 ms and most
  other actions 300 ms, whatever the page did. What an action sets off is
  waited for instead. The 26-test speed suite went from 128 s to 39 s, each
  test in a browser context of its own, against 41 s on Playwright Test.

**Fixes**

- **A click is checked where it lands.** A press the page never receives — a
  browser's own password prompt took it — fails the step. One that lands on
  another element, because the page moved, is stopped in the page and made
  again where the element is.
- **Single-page apps:** an action waits for the requests it started, the route
  they lead to and the page drawing their answer.
- **Matching:** a query matches where a word begins, and ends inside a word
  only as a stem: 'All' no longer finds "small" or "Allow cookies".
- **Reading the page:** odd element properties no longer break the snapshot;
  text drawn at font-size 0 is not read; a table header labels no other
  header; `VERIFY '…' field has text` reads the value a caption stands for; a
  field is found by any placeholder it has shown.
- **Firefox:** each launch takes a free port; a MOCK ends with its hunt; a
  second drag is no longer swallowed by text the first one selected.
- **Page names are deterministic,** and `/` in `pages/` names the home page
  alone.
- **Failure messages** say what happened and what to try, and no longer tell a
  model its label was made up. `run_hunt` and `step` show what EXTRACT read and
  PRINT printed.

**Changed behaviour**

- **`manul mcp` is now `manul-mcp`**, a program of its own with the same
  flags. `manul mcp` says so and exits with status 2. An MCP client configured
  with `manul mcp` needs `manul-mcp` instead:
  `claude mcp add manul-browser -- manul-mcp`, or `"command": "manul-mcp"` in
  `claude_desktop_config.json`.
- The hunts of a run no longer share cookies, localStorage or cache: a suite
  that signed in once and relied on it in later hunts has to sign in in each,
  or run with `--isolate=false`. A browser the run attaches to, or launches on
  a profile it is given, is shared as before.

- `VERIFY '<caption>' field has text '…'` on a row's `<th>`, a `<label>` or text
  ending in ':' compares the value beside it, not the caption's own text.
- `/` in a `pages/` fragment names the site's home page, not every page of it.
- A MOCK no longer carries over to the next hunt of a run on Firefox, as it
  already did not on Chrome.
- Firefox no longer listens on 9222 unless asked: a launch takes a free port.

## 📜 Release Notes: 0.1.6

Fixes found by building two demos that use every feature
(`examples/python-demo`, `examples/node-demo`), and contracts brought back in line with what ships.

**Fixes**

- **`INSIDE 'Users' row with 'John'` works.** The row was filtered first and the
  container was then looked for among that row's own cells, where it can never be,
  so the documented form always failed with `inside container not found`. The
  container is resolved first now, and the row is found inside it. The container is
  the best match that has elements inside it, so a section's own heading — which
  names it as well as the section does — is passed over.
- **`NEAR` a heading anchors on the heading.** `h1`–`h6` were not in the page
  snapshot, so `CLICK 'Add to cart' NEAR 'Manul Plush'` with the product name in an
  `<h3>` anchored on whatever container held the text, and clicked another card's
  button. Headings are snapshot elements now.
- **`manul pages list` works beside a `pages/` directory.** A first argument naming
  an existing directory was run as hunts before subcommands were looked at, so the
  registry's own directory made `manul pages` unreachable. Subcommand names always
  mean the subcommand; `manul ./pages` still runs a directory of that name.
- **`SCAN PAGE into {reports/draft.hunt}` creates `reports/`.** The write failed with
  "no such file or directory" when the directory did not exist yet.
- **No Firefox is left behind on the BiDi port.** When an update is pending, Firefox
  hands over to its updater, which relaunches it outside the engine's process group;
  that Firefox survived `Close` and made every later launch fail with "Maximum number
  of active sessions". Closing now also kills any process still running with the
  launch's own temp profile (Unix).

**Bindings**

- **Node: stopping `manul` stops the engine.** The npm `manul` command started the
  engine and did not pass signals on, so SIGTERM to `manul daemon` left the engine
  running as an orphan with its browser and the caller's pipes. SIGINT, SIGTERM and
  SIGHUP are forwarded now, and a signalled engine exits 128 + the signal number.
  An engine that cannot be started (no execute bit) exits 126 as documented,
  rather than the 243 the failed spawn's negated errno turned it into.
- **Node: `SuiteResult.vars`, `GlobalContext.set()` and `metadata`**, as Python has
  them — the variables the suite hooks published, and scratch space between hooks.

**Contracts and docs corrected to the shipped behaviour**

- Config: the keys are `disable_cache`, `verbose`, `debug_mode`, `break_lines`,
  `tags` — `semantic_cache_enabled`, `custom_controls_dirs` and `log_*` never existed
  here. Env booleans use `strconv.ParseBool` (`yes` is ignored). `MANUL_GLOBAL_VARS`,
  `MANUL_PAGES_DIR`, `MANUL_WORKER_TIMEOUT`, `MANUL_REPORT_SESSION_TTL_SEC` and
  `MANUL_CDP_TAB` are not read; unknown JSON keys are ignored silently.
- Reports: one `reports/report_<title>_<time>_<seq>.html` per hunt, no aggregate
  report, no merging, no `last_run.log`. `--jsonl` lines are keyed `event`, `--json`
  prints one document per hunt, workers are goroutines.
- Custom controls match on `document.title`; the `pages/` registry is only for
  `auto_annotate`, which logs and edits no file.
- `run` over the protocol answers `step_failed` for a hunt with a failing step, so
  the bindings raise; a `binary=` path that does not exist falls through to the next
  candidate.

---

## 📜 Release Notes: 0.1.5

A bug-fix release from a review of the whole engine. Hunts that passed keep passing,
with two exceptions listed last.

**Steps that saw a stale page**

- **`RIGHT CLICK`, `DOUBLE CLICK` and `WAIT` drop the snapshot cache.** The step after
  a right click looked for the menu item in the snapshot taken before the menu opened,
  and failed as not found. `WHILE` re-reads the page at every pass.
- **`SELECT` on a custom dropdown** clicks where the dropdown is after scrolling it into
  view, not where the snapshot had recorded it, and reports a failed open instead of
  going on to look for the option.

**Variables**

- **`SET {x} = …` on a name declared with `@var:` works.** Parse-time substitution had
  turned it into an assignment to a variable named after the old value. A name the hunt
  assigns to now stays a placeholder for the runtime; so does every name in a hunt with
  `@data:`, so a column overrides the `@var:` default of the same name.
- **`@var:` values built from other `@var:`s** resolve in file order, the same on every
  run, instead of in map order.
- **A value is not a template.** Text read off the page that contains `{token}` is no
  longer expanded with the token.
- **`REPEAT {n} TIMES` and `WAIT {n}`** resolve at run time; a count that is not a number
  fails the step rather than looping zero times, green.

**Assertions and conditions**

- **`VERIFY … is NOT present`** passes on the first look when the text is absent — it
  used to wait out the whole timeout — and waits for text that is still disappearing.
- **`SCROLL … inside '<container>'`** fails as not found when the container is not there.
- **`IF` / `WHILE` conditions** read their keywords outside the quotes, so
  `{status} == 'exists'` is a comparison; double-quoted targets and `does not exist` work.
- **`WAIT FOR … to be <unknown state>`** fails at once instead of after 15 seconds.

**`manul run`**

- **`--headless` and `--executable-path` reach parallel workers.** `--workers 4 --headless`
  opened four windows. `--cdp` and `--user-data-dir` are reported as ignored there.
- **Ctrl+C cancels the run and closes every browser**, in both modes. Parallel workers'
  browsers used to survive the engine, with their temp profiles.
- **`--workers 1`** overrides `MANUL_WORKERS`.
- **`MOCK` rules do not leak** from one hunt file into the next on the same worker.
- **`--user-data-dir` keeps the profile's preferences**; the automation settings are
  merged over them instead of replacing the file.

**Embedding and bindings**

- **`agent.Launch` / `agent.Attach`**: the context bounds attaching only. A Session used
  to stop answering once the context it was created with ended, while its browser ran on.
- **`manul serve`**: a request line over 1 MB is refused as `bad_request`; it used to end
  the session.
- **`--hooks`**: a script that never announces `ready` is killed after 60 seconds.
- **Python**: Ctrl+C inside a handler stops the program instead of failing one step.

**Two things that now fail and did not before** — both were passing for the wrong reason:
`SCROLL … inside` a container that does not exist, and `REPEAT` / `WAIT` with something
that is not a number.

The DSL contract said `[TEARDOWN]` runs only when `[SETUP]` succeeded; the engine has
always run it either way, and the contract now says so.

---

## 📜 Release Notes: 0.1.4

Two changes, to how Chromium is started and to how the binaries are built. Nothing about
hunts or their results moves.

- **Chromium picks its own debugging port.** A launch used to pass
  `--remote-debugging-port=9222`; it now passes port `0`, Chrome takes a free port, and
  the engine reads the one it chose from `DevToolsActivePort` in the profile directory.
  Security tools flag a browser started on a fixed debugging port with a separate
  profile — it is how cookies get stolen over CDP — and one quarantined `manul.exe` for
  exactly that. A launch no longer has that shape. A port that is set explicitly
  (`agent.Options.Port`, the `port` argument of the protocol's `open`) is still passed as
  given.
- **Parallel Chromium workers** each ask for a free port too, instead of taking
  9222, 9223, … from the allocator.
- **Firefox is unchanged**: 9222 by default, and the allocated port for each parallel
  worker.
- **`manul run`** reports the endpoint the browser came up on once it is up
  (`Launched chromium (http://127.0.0.1:41873, …)`) instead of announcing a port
  beforehand.
- **Release binaries keep their symbol table.** They were built with `-ldflags "-s -w"`;
  one VirusTotal engine called the stripped Windows binary malware, and the same code
  built without those flags scans clean. Each binary is about 3 MB larger for it.

**Changes to expect:** a launched Chromium is no longer at `http://127.0.0.1:9222`, so
anything that assumed that address has to take the endpoint from the session, or set the
port explicitly. `agent.Connect` with no port still probes 9222 for a running Chrome
before launching, and will not find one that an earlier `Connect` launched.

## 📜 Release Notes: 0.1.3

A release from driving the engine against real sites in both browsers: values can be
read back out of fields, two ways to hang a session are gone, and several more steps
that passed over the wrong thing now fail.

- **A field can be read back.** `EXTRACT` and `read` looked at text only, so a filled
  input came back as its own label. A target that names a form control — by label,
  placeholder, aria-label, name, id or test id, or by a caption just before it — now
  reads what the control holds; a `<select>` answers with the option it shows. An empty
  field is found and empty. `VERIFY … has value` / `has placeholder` no longer resolve
  the `<label>` in place of the field, and can see a disabled one.
- **JavaScript dialogs are accepted**, on both backends. An `alert` used to hang a
  Chromium session for good; Firefox dismissed dialogs, so `confirm` answered Cancel.
- **A covered element is not clicked.** A click goes to coordinates; when something else
  is on top there — an open date picker, a modal backdrop — CLICK, DOUBLE CLICK and RIGHT
  CLICK wait briefly for it to clear and then fail the step naming it.
- **`MOCK` is request interception** (Fetch domain over CDP, network intercepts over
  BiDi) instead of a patch over `window.fetch`: the pattern matches the end of the URL,
  `*` is a wildcard, any kind of request is covered, and a rule survives navigation.
- **`nav_timeout` is applied.** It was declared and read by nothing. `NAVIGATE` fails
  when it runs out on a document that is not parsed yet, and carries on with a warning
  when it is; `WAIT FOR RESPONSE` waits `nav_timeout` rather than the step timeout.
  `NAVIGATE` to a host that does not resolve now fails in Chromium as it did in Firefox.
- **`UPLOAD` works over CDP**, takes a path relative to the hunt, and reports a missing
  file itself. A relative path used to make Chrome stop answering.
- **Also fixed:** `WAIT FOR … to disappear` when another sentence shares a word with the
  target; `CHECK` through a caption not bound to its box, and its retry ticking
  unrelated boxes; `FOR EACH` over a collection declared with `@var:`; `read` with a
  selector that matches nothing returning the whole page.
- **`map`, `FULL SCAN` and `SCAN PAGE`** name a control after its bound `<label>`, not
  its `name` attribute.
- **Browsers:** headless Chrome gets a 1366×768 window, as headless Firefox has, and
  treats its page as focused. On Windows a launched browser dies with the engine however
  the engine ends.
- **Debugging:** a paused run answers `vars` with the hunt's variables (debug contract
  0.2.1).

**Changes to expect:** hunts that passed by clicking a covered element or waiting on a
partial word match now fail with an explanation; `confirm` answers OK in Firefox; headless
Chrome lays pages out at desktop width, which invalidates `VERIFY VISUAL` baselines.

## 📜 Release Notes: 0.1.2

A correctness release: steps that passed over the wrong thing now fail, and
several documented features that never ran now do.

- **A target that is not on the page is `not_found`.** A type hint and a matching tag
  outscored the confidence bar with no text in common, so `CLICK the 'Delete account'
  button` clicked whichever button came first. Action commands now require the winner to
  match the target somewhere (`scorer.MatchesQuery`); a partial match still resolves.
  The same holds for a custom dropdown's option, DRAG, HIGHLIGHT and `VERIFY … has value`.
- **Quoted labels are opaque to the parser.** `near`, `on`, `inside`, `with`, `into`,
  `from`, `for`, `to be`, `and`, `is not`, `has text` and the type-hint words no longer
  split a command when they appear inside the quotes (`FILL 'Pay with card' field with …`).
- **Now working as documented:** named `@import` + `USE`; `ELSE`/`ELIF` inside `[SETUP]` /
  `[TEARDOWN]`; state checks on a disabled element (`is disabled`, a read-only checkbox);
  `PRESS Control+A` and `PRESS … ON '<target>'`; `IF … is NOT present`; `REPEAT N TIMES as
  {n}`; trailing `# comments`; numbered lines; `DEBUG` and `CHOOSE`; FILL into a
  `contenteditable`; `--tags`; `run-step --tab`.
- **New:** `--retries` (a pass on retry is `flaky`: result fields `flaky`/`attempts`,
  `run_history.json` status `flaky`); `--screenshot on-fail|always|none` (PNG files under
  `screenshots/`, path in `screenshot_path` — **`on-fail` is the default**, so failed
  steps now leave a file); `VERIFY VISUAL '<element>'` against a baseline in
  `visual_baselines/`; `@data:` in parallel runs, sessions and the daemon;
  `agent.Session.RunFile`; `browser` on `open`, in its result, and in both bindings.
- **Runs:** an empty `@data:` file no longer means zero runs and a pass; parallel workers
  start each hunt on a fresh runtime and see what `before_group` published; a CLI flag
  overrides config and env only when it was actually passed; `--debug` forces one worker.
- **Firefox:** focus events fire in a launched browser (the startup tab is replaced by one
  whose content holds focus).
- **Daemon:** weekly schedules fire on the day they name (they ran a day early); scheduled
  hunts get their imports expanded; overlapping runs no longer share one browser.
- **Values:** numbers from JSON data files and handler results keep their spelling
  (`1234567`, not `1.234567e+06`); `$i` no longer rewrites `$items`.
- **Bindings:** Python hook scripts read UTF-8 on Windows; a handler result JSON cannot
  carry fails its own step instead of hanging the session.
- **Packaging:** `bindings/build-packages.sh` builds the wheels, the sdist and the npm
  packages (`manul-browser` plus one `@manul-browser/engine-<os>-<cpu>` per target);
  `publish.yml` smoke-tests and uploads them when a new version reaches `main`. An install from the
  sdist now works — without an engine, as documented — instead of failing to build.

## 📜 Release Notes: 0.1.1

- **Firefox**, driven over **WebDriver BiDi** (`--browser firefox`, `MANUL_BROWSER=firefox`,
  or `browser` in the `open` protocol args). Not CDP: Firefox deprecated that in 129 and
  removed it, and `remote.active-protocols` with it, in 141. New packages `pkg/bidi`
  (protocol client) and `pkg/browser/bidi_backend.go` (the `Page` implementation);
  `--cdp ws://…` attaches to a Firefox somebody else started.
- **`pkg/pagejs`** holds the in-page JavaScript both backends inject, so FILL, CHECK,
  SCROLL, HIGHLIGHT and the coordinate probes cannot drift apart per protocol.
- `browser.Launch`/`browser.Connect` pick engine and protocol; an unsupported `--browser`
  value now fails loudly instead of silently launching Chrome.
- **Breaking:** the JSON config file is `manul.config.json`. The old
  The old `*_configuration.json` name is not read — rename yours.
- The project is **Manul Browser** throughout; the old engine name is retired.
  `EXTENSION_ENGINE_CONTRACT.md` went with it — the VS Code extension is a separate
  product, and the debug protocol it used is specified in `MANUL_DEBUG_CONTRACT.md`.

## 📜 Release Notes: 0.1.0

- **Rebrand:** module path now `github.com/alexbeatnik/manul-browser/core`.
- **DSL surface**: (`PRINT`, `SCREENSHOT`,
  `OPEN APP`, END-terminators), identical agent JSON (`schema`/`map`/`read`/`run-step`,
  `failure_reasons`, `step_outcome.score`, `editable` in `map`), identical CLI flags
  (`--workers`, `--channel`, `--html-report` default off, `--disable-cache`, `--target`),
  `run_history.json` byte-shape, full contracts set (9 files) vendored in-repo.
- `VERIFY '<label>' has value|text|placeholder` attribute form implemented at runtime.
- Interleaved CLI flag parsing (flags before or after positionals) across all subcommands.
- Chrome password-manager/leak-detection UI disabled at launch (clean automation runs).

Apache-2.0.
