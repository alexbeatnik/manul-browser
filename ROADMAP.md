# Roadmap

Two lists: things that are **unverified** (they may already work, nobody has
checked) and things that are **missing** (they demonstrably do not exist).

Kept separate on purpose. Most of the risk in this repository right now is in
the first list, because unverified work reads exactly like finished work.

Everything described here is committed and pushed; nothing below is waiting on
the working tree.

---

## Needs verifying

### 1. ~~Only Windows, only launch mode~~ — mostly done

- **Linux and macOS: done.** CI runs the unit tests and the whole e2e suite on
  Linux with Chrome and Firefox. On macOS (Apple M1, Chrome 157–158, the
  installed Firefox) the whole e2e suite, the quickstart hunts, both demos,
  `manul mcp` against live sites and both benchmarks ran through November.
- **`attach` mode: driven, not the whole of it.** `examples/token-bench`
  attaches `manul map`, `manul run-step` and `manul-mcp --cdp` to a Chrome it
  launched itself, and each call left that Chrome open for the next. The e2e
  suite attaches `manul run` by `MANUL_CDP_ENDPOINT` and by `browser_mode:
  attach` in `manul.config.json` — a review found that only `--cdp` had ever
  been read, and 0.1.9 reads them — and the agent commands by `cdp_endpoint`.
  Not driven: attaching to a person's everyday browser, where §8 applies.
- **The What-If REPL**: implemented and unit-tested, never driven interactively.
  It needs a TTY, so it has to be tried by hand: `manul <file> --debug`, then
  `w`, then `!execute`.

### 2. ~~`TestCollectScheduledHunts_Subdirectories`~~ — done

All twelve long-standing Windows failures are fixed, and none was an engine
defect. This one asserted on a literal `"sub/nested.hunt"` while `filepath.Walk`
produces `sub\nested.hunt`; the eleven in `pkg/config` chdir'd into their own
`t.TempDir()`, which Windows then refuses to delete. Details in `CLAUDE.md`.

The suspicion recorded here was half right — it *was* a path-separator bug, just
in the assertion rather than in `CollectScheduledHunts`.

### 3. Suite hooks under `--workers > 1`

Group hooks fire concurrently in the worker pool — the same handler may run on
several goroutines at once. The code is written for that and the pool wiring
compiles, but no test runs hooks under real parallelism. Race detector on a
multi-hunt tagged run would settle it.

### 4. ~~`run-suite` session semantics~~ — done

Decided: every run of a hunt starts in a browser context of its own — each
`@data:` row, each retry — under `manul run` with any number of workers, the
daemon, and a session's `run-suite`, on Chromium and Firefox (config
`isolate`, default true; `--isolate=false` shares one tab as before). Measured
first: with one worker a cookie and localStorage passed to the next hunt on
both browsers, and on Firefox with two workers as well. A browser the run
attached to, or launched on a profile it was given, is the person's and is
shared. The config, CLI and protocol contracts say so.

### 5. Reverse-call nesting depth

A custom control whose handler triggers a `CALL HOST` — an invoke inside an
invoke — is untested. The design should support it (the exchange is strictly
nested), but "should" is doing real work in that sentence.

### 6. ~~`manul map` label quality~~ — done

It was a gap. `map`, `FULL SCAN` and `SCAN PAGE` named a control after its bound
`<label>` only when it was a checkbox or radio; a labelled text field came out
under its `name` attribute (`my-text` for "Text input", `custname` for
"Customer name") and a `<select>` under the text of its own options. All three
now read the bound label first, for every form control.

---

## Missing

### 1. Hooks and custom controls from the CLI — `--hooks`

Done. `manul run <hunts> --hooks <script>` is the third registration route
beside embedding and a binding, and the suite wiring in `cmdRun` now has a way
to fire — `lifecycle.IsEmpty()` was unconditionally true in the stock binary
before this.

It adds no wire format. The engine spawns the script and speaks the reverse-call
half of the existing session protocol down its stdio: the script writes the same
`register` line a binding writes, answers the same `invoke` lines, and may issue
the same nested `page.eval` / `page.url` while a handler runs. `pkg/serve` grew
a peer mode (`NewPeer`, `Handshake`) for the inverted direction; `pkg/hooks` is
process handling and almost nothing else.

Everything the feature decides lives in Go, deliberately — which script, which
interpreter, when hooks fire, in what order, how shutdown happens. A binding
supplies only the library the script imports, which in Python is
`manul.serve_hooks()` and a dispatcher shared with `Session`.

Verified end-to-end against a real Chrome: `before_all` publishing a variable a
hunt then read, `CALL HOST` reaching Python and returning, `after_all` at
teardown, and `print()` inside a hook not corrupting the stream.

What is deliberately not there:

- **Suite hooks get no page access under `--hooks`.** Controls and `CALL HOST`
  are handed the live page; a hook is not, because the peer server holds no
  session. `before_all` legitimately has no page anyway, but a `before_group`
  one would be reachable and is not wired.
- **Hooks do not run in parallel.** Under `--workers > 1` group hooks fire from
  several goroutines and there is one pipe, so the engine serialises the
  exchanges. That is the correct trade, but it means a slow hook is a bottleneck
  a parallel run cannot route around. §verify 3 is now partly answered by
  construction rather than by a race-detector run.
- **No auto-discovery.** A `manul_hooks.py` sitting beside the hunts does
  nothing unless `--hooks` names it. Making the path implicit was rejected: the
  only place that could infer it is a binding's CLI shim, and that would put
  behaviour outside the engine.

### 2. Conformance suite

`conformance/` has a README and nothing else. The point is that the same request
gives the same bytes through the one-shot CLI, a `serve` session, and each
binding. Right now nothing enforces that, which is precisely the failure mode
this repository was created to end.

### 3. Node binding — published

`bindings/node/` exists: TypeScript, ESM, no runtime dependencies, Node ≥ 22.
`Session` mirrors Go's `agent.Session` and Python's `manul.Session` method for
method, the handler registry and reverse-call dispatch match Python's, and
`serveHooks()` is the `--hooks` peer so a `.js` hook script works from the CLI.
43 tests run against a fake engine, needing neither Chrome nor a binary.

Verified against a real Chrome: `saucedemo.hunt` through the binding gives the
same 15/15 the CLI and the Python client give, and a Node hook script publishing
a variable, answering `CALL HOST`, and evaluating in the page all work.

The prediction that this would be "packaging more than logic" was wrong in one
place. Python blocks on a read and holds a lock; Node cannot block, so replies
are matched by id against a pending map. That makes nested `page.eval` fall out
for free, but it also means two overlapping commands could each open a reverse
call — and reverse calls are strictly nested. Top-level commands are therefore
serialised through a queue, which is what Python's lock does by other means.

It is on npm as `manul-browser`, since 0.1.2.
`bindings/node/scripts/pack.mjs` wraps each engine binary in an
`@manul-browser/engine-<platform>-<arch>` package and adds the six to the main
package's `optionalDependencies` at pack time, which is why the committed
`package.json` still lists none. Verified on Windows against the registry: a
plain `npm install manul-browser` brings in the one matching engine package, and
it drives a real Chrome.

### 4. Release pipeline — live, one path unexercised

`.github/workflows/release.yml` is live. It reads the version from
`core/cmd/manul/main.go`, refuses to build when the bindings or the contracts
disagree with it, cross-compiles the six targets, and publishes the archives plus
`SHA256SUMS.txt` as a GitHub Release — then tags `core/vX.Y.Z`, which is what a
`go get` of the module resolves. It needs no secrets: `GITHUB_TOKEN` with
`contents: write` is the whole permission set, and `workflow_dispatch` has a
`dry_run` input that builds and uploads to the run without releasing anything.

Everything it does is reversible: a release can be deleted, a tag re-pushed.
That is the line it does not cross — no package index is touched.

The package half is `.github/workflows/publish.yml`, on the same push. It asks
PyPI and npm whether the version on `main` is already published and does nothing
if it is. Otherwise it runs `bindings/build-packages.sh` — six engines, a wheel
and an npm package around each, an sdist and the main npm package — installs
every package on a matching runner, drives a real Chrome through it, and then
uploads. Started by hand with the inputs left alone it is a rehearsal that
leaves the packages on the run. 0.1.2 went through it: all six targets built,
all five smoke platforms drove Chrome from the installed package, and the PyPI
upload was the workflow's own.

This is the one irreversible step in the repository — a version number is spent
whether or not the artifact was any good, and yanking does not give it back —
and it is automatic by choice. The version bump is therefore the decision to
publish, and the smoke job is what stands between a push and the registries.

What is still open:

- **The npm upload job has never succeeded.** 0.1.2 reached npm by hand, from
  the tarballs the workflow built: npm cannot bind a trusted publisher to a
  package that does not exist yet, and the token meant to cover the first
  release was refused. The job now publishes through trusted publishing, with
  no token at all, and the first version after 0.1.2 is its first real run. If
  it fails, PyPI will already have that version; the job can be re-run alone.
- **npm 0.1.2 carries no provenance statement.** That is a consequence of the
  manual upload, and it cannot be added afterwards. Later versions get one.
- **NuGet does not exist yet.**
- **`macos-15-intel` and `ubuntu-24.04-arm` smoke jobs are best-effort.** They
  are marked `continue-on-error` so a retired runner label cannot hold up a
  release; those two wheels ship built but unproven.
- **The binary release proves only linux/amd64.** That is the one target the
  runner can execute, so it is the only one whose `--version` is checked before
  upload; the other five ship compiled but unrun.

### 5. CI runs on Linux only

Mostly closed. `.github/workflows/synthetic-tests.yml` became
`.github/workflows/ci.yml` and grew three jobs beside the engine tests: a
`gofmt` gate with `go vet`, a cross-compile of all six release targets, and the
Python binding tests on 3.9 and 3.13 across Linux and Windows. The binding no
longer waits for a tag to be tested.

Closing the `gofmt` gate needed a one-time cleanup of 19 files, and a
`.gitattributes` pinning `*.go` to `eol=lf`. The claim that ~80 files were
unformatted was a measurement error: `core.autocrlf` on Windows made gofmt
compare CRLF against its own LF output and report almost every file.

What is still not covered:

- **The Go tests run on `ubuntu-latest` and nowhere else.** The cross-build job
  proves every target compiles, which is not the same as passing. A Windows
  runner would go red today on the twelve failures described in `CLAUDE.md` —
  eleven of them a `TempDir` cleanup artefact rather than a defect, so switching
  it on means fixing or skipping those first. That is §verify 2's real cost.
- **Nothing drives Chrome.** Only the release workflow does, and only on a tag.
- **No Python linting or type checking.** `mypy`/`ruff` would each be a new
  development dependency in a package that deliberately has none; if they go in,
  they go in as CI-only tools, not as `pyproject` dependencies.

### 6. Suite-level lifecycle: `MANUL_GLOBAL_VARS`

Deliberately not carried over — the `GlobalContext` seeds each runtime directly,
including across pool goroutines, so the env-var serialisation has no job. Listed
here only so nobody re-adds it thinking it was forgotten.

### 7. A browser that dies with the engine, off Windows

On Windows a launched browser is put in a job object and goes when the engine
does, however the engine ends. Nothing equivalent exists for Linux or macOS
here: an engine that is killed outright leaves its browser running and holding
the debugging port, and the next launch on that port fails with "CDP not
reachable". Linux's parent-death signal follows the thread that forked, which
the Go runtime may retire, so it was not reached for casually.

### 8. Attach mode: the browser's own password manager takes the clicks

Found while measuring tokens (`examples/token-bench`), on macOS with Chrome 157.
In a Chrome the engine did not launch — `--cdp`, `manul run-step`, `manul map`,
a person's own browser — the password manager is on. After a sign-in it shows
its own UI, and that UI takes the clicks meant for the page. On Sauce Demo,
`CLICK the 'Add to cart' button` answered `ok: true` with the cart still empty.
A raw `Input.dispatchMouseEvent` at the button's centre did nothing either,
while `element.click()` worked.

The engine's own launches never see it, because `writeAutomationPrefs` turns
the manager off in the profile. The flags alone are not enough: the same Chrome
with every one of the engine's `--disable-features` still lost the click, and
with `credentials_enable_service`, `password_manager_enabled` and
`password_manager_leak_detection` off in `Default/Preferences` it did not. An
attached browser's profile is not the engine's to rewrite.

Done:

- **Said so**, in the DSL contract's CLICK and in the integration guide.
- **Detected.** CLICK, DOUBLE CLICK and RIGHT CLICK count the pointer events
  the element's document receives (`pagejs.ArmPointerWatch`,
  `runtime.pointerAction`). None means the click went elsewhere: it is made
  once more — the page saw nothing, so that cannot act twice — and a second
  miss fails the step instead of passing it. A window listener in the capture
  phase rather than one on the element, because an element may replace itself
  under the pointer (the hover fixture).

Still open:

- **Intermittent, and not yet seen caught.** A local login form over http
  never brought the trap back: Chrome's "Save password?" bubble takes no
  clicks, in a window or headless, and the page got every event. On Sauce Demo
  the likely culprit is the warning that the password was found in a
  data breach (`secret_sauce` is in the breach lists), which needs a known
  leaked password on a real site and a hash prefix of it sent to Google, so it
  was checked by hand on 2026-11-26: it bit in the morning runs and once in
  the evening, with the engine from before the click check, and not in ten
  other runs — in a window and headless, with and without `--no-first-run`
  and `--lang`, old engine and new alike. It depends, most likely, on whether
  the breach check answers before the next click. The click check fired in
  none of those runs, falsely or otherwise, and the e2e suite is green with
  it; whether the second click gets through when the trap does bite, or only
  the clear failure, is still unknown. The recipe that reproduced it: a fresh
  headless Chrome profile with nothing written to it (password manager on),
  the Sauce Demo sign-in and an Add to cart through `manul run --cdp`, run
  several times with the old engine and the new in turn.
- **Avoid it.** A CDP way to dismiss or suppress the prompt for the session,
  without touching a profile that is not the engine's.
- DRAG's press and HOVER are checked where they land (a press that reaches
  another element is stopped and made again; a hover is asked `:hover`), but
  neither is counted the way a click is, so a drag or hover that reaches no
  element of the page at all passes. The custom-dropdown clicks inside SELECT
  are not checked either.

### 9. Manul as a Claude app extension

`manul-mcp` exists (`MANUL_MCP_CONTRACT.md`): six tools and a prompt over stdio, tested by
unit tests against a fake backend and a fake `manul serve`, and end to end on
Chrome and Firefox. It is a program of its own, not `manul mcp` as it was
until 0.1.7: it carries no engine and drives `manul serve --stdio`, so an
organisation's policy can block the MCP server without blocking the engine,
or the other way round, and the release ships it in archives of its own.
What is missing is everything between it and a person installing it:

- **An MCP Bundle (`.mcpb`) for Claude Desktop** — a `manifest.json` and the
  platform binaries, with the browser, headless, profile directory, `--cdp`
  endpoint and locale as user settings. The release workflow already builds
  both programs for six targets; the bundle would carry `manul-mcp` and the
  `manul` it starts, and be one more artifact on the release.
  Check the current MCPB manifest format and the extension directory's
  submission requirements first: they have changed before (Desktop
  Extensions `.dxt` became MCPB).
- **A Claude Code plugin** — the MCP server configuration. What a skill would
  have carried, how to build a test suite, the server serves itself
  (`suite_guide`, the `build_test_suite` prompt), so it reaches Claude Desktop
  too and cannot fall behind the engine: its example project runs in e2e.
- **The suite guide has not built a suite for a real app yet.** It was
  written against the quickstart site and checked there; the first project a
  person builds with it will show what it leaves out.
- **Driven by real Claude apps, by hand only.** Claude Desktop started it
  from `claude_desktop_config.json` and a Claude Code session used its tools
  on live sites (books.toscrape, YouTube on Firefox); what that found is
  fixed and has fixtures. No ordinary chat in Claude Desktop has been tried.
- **§missing 8 first.** An extension will usually be pointed at a person's
  own browser, which is exactly where the password manager swallows clicks.

### 10. Single-page apps the route wait does not see

A CLICK, PRESS or SELECT waits for the fetch and XHR requests it started,
for an address change they lead to, and for the page to draw the answer
(`runtime.settleNavigation`, the `spa` and `spa_late` hunts): a route that
changes at once (YouTube), one that changes when the server answers
(Rozetka), and a click that only asks the server (Add to cart). The count is
a preload script, so an app's own saved `fetch` is counted too. What it does
not cover:

- **Requests through a service worker's own fetch, WebSocket or
  EventSource.** The DOM wait still applies; the request is not seen.
- **The first document of a page the engine did not open**: a tab a click
  opened, or the tab of a browser it attached to, gets the preload only from
  its next navigation, and before that the count is installed at the first
  step, after an app may have kept its `fetch`.
- **A request held open** — a long poll that starts inside the action's
  window — costs the action the 5s cap. A page that polls on its own is not
  counted unless a poll starts in that window.
- **A frame's own route.** Only the top document is watched; a single-page
  app inside an iframe is waited for as before.

DOUBLE CLICK and RIGHT CLICK wait for what they set off as CLICK does
(`dblclick.hunt`); they waited for nothing.

### 11. Page objects

Done: page names in the DSL (`NAVIGATE to 'Shop'`, `VERIFY that the page is`,
`IF the page is`, `page_name` in every result); page files in `pages/`
(`@page`, `@url`, `@expect`, actions used as `USE Login.SignIn` with no
`@import`, and views of a single-page app told apart by `@expect`), with
several addresses and `*` patterns in `@url` (`/catalogue/*/index.html`); custom
controls found by a page's name before its title; and `manul.Page` / `Page`
in the Python and Node bindings, which ask the engine whether their page is
open. The suite guide's example project is built from page files and runs in
e2e. The demos' page objects are the bindings' `Page`; a single `step` of
`USE Login.SignIn`, and so the MCP `step` tool, runs the block; and a page
file's paths name their pages on a site with a JSON fragment of its own too.
What is left:

- **The Python `Page` tests, and the Python demo's, ran without pytest** here
  (there was none to run them under); they are plain functions pytest
  collects, and CI runs them. The demo's page-object script passes.

---

## Suggested order

1. ~~Add the Python tests and `gofmt` to CI.~~ **Done** — see §missing 5 for
   what that left behind.
2. ~~Decide the CLI extension story.~~ **Done** — `--hooks`, see §missing 1.
3. Verify `attach` end-to-end, and on one non-Windows platform. (§verify 1)
4. ~~Settle `run-suite` session semantics and write it into the contract.~~
   **Done** — each hunt starts in a browser context of its own. (§verify 4)
5. Conformance suite. (§missing 2)
6. ~~Set the two registries up, push a version bump, and watch `publish.yml`
   run.~~ **Done** for 0.1.2 — see §missing 4 for the one job that has yet to
   prove itself.

Items 2–4 are cheap and each one stops a class of future surprise. Item 5 is the
real remaining engineering.
