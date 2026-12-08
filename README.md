<p align="center">
  <img src="core/images/manul.png" alt="Manul Browser" width="200">
</p>

# Manul Browser

[![Status: Alpha](https://img.shields.io/badge/status-alpha-d97706)](#status)

**Browser automation in plain English — for humans and LLM agents.**

Manul Browser runs `.hunt` files through deterministic DOM heuristics, over
native CDP in Chromium and WebDriver BiDi in Firefox. No Playwright, no
selectors, no cloud APIs, no AI inside the runtime.

This repository is the single home for the engine and every language that drives
it. It descends from two earlier engines — one in Python, one in Go — whose full
histories are merged into this one; neither is maintained any more.

## What a test looks like

A test is a `.hunt` file: steps in plain English, each naming what a person
sees on the page — a field's label, a button's text, a message. No selectors,
no code:

```hunt
@title: checkout
@tags: smoke
@var: {site} = http://localhost:8000

STEP 1: Sign in
    NAVIGATE to {site}/login.html
    FILL 'Username' field with 'ada'
    FILL 'Password' field with 'lovelace'
    CLICK the 'Sign in' button
    VERIFY that 'Welcome, ada' is present

STEP 2: Put a plush manul in the cart
    NAVIGATE to {site}/shop.html
    CLICK the 'Add to cart' button NEAR 'Manul Plush'
    VERIFY that 'Added Manul Plush' is present
    EXTRACT the 'Cart total' into {total}
    PRINT "The cart comes to {total}"

DONE.
```

Each line finds its element by the words on the screen, waits for it to
appear, and acts as a person would; `NEAR` picks one of the shop's three 'Add
to cart' buttons by the product beside it. A step that fails stops the hunt
and says why. This one runs against the site in
[`examples/quickstart`](examples/quickstart/):

```bash
python -m http.server 8000 --directory examples/quickstart/site
```

```bash
manul checkout.hunt                        # Chrome; --browser firefox for Firefox
```

The quickstart's twelve hunts go further, one idea each — waiting, tables,
data-driven runs, reusable steps, mocks — and
[`core/docs/dsl-syntax.md`](core/docs/dsl-syntax.md) is the whole language.

## Layout

```
core/            The engine. Go. The only implementation.
spec/            Contracts + the stdio session protocol. Source of truth.
bindings/        Thin Python and Node clients that drive the binary.
examples/        Quickstart, full demos for each binding, the token and speed benchmarks.
conformance/     Fixtures every path must agree on. (planned)
```

## Why one implementation

The predecessors were the same product written twice, in two languages, and
keeping them in step was manual work that did not hold — by the time they were
merged, eight of their nine shared contracts had drifted apart. A third
implementation would only have made that worse.

So the engine is Go, once. Python and JavaScript/TypeScript get **thin bindings**
that ship the platform binary and talk to it over the protocol in
[`spec/protocol.md`](spec/protocol.md) — the same shape esbuild, ruff, and biome
use. A binding is a few hundred lines of process management and typing; it
contains no scoring, no DSL parsing, and no CDP.

The agent commands already emitted JSON, so most of that contract already
existed — it just needed a session that outlives a single command.

## Status

| Piece | State |
|---|---|
| `core/` engine | Shipping — builds, tests green |
| `core/e2e` | Every hunt in it run against real Chrome and Firefox, in CI, on a local site — iframes of any origin, new tabs, drag and drop, late-loading content |
| `spec/contracts/` | Current, describes shipped behaviour |
| `spec/protocol.md` | Implemented as `manul serve --stdio` |
| MCP server | `manul-mcp` — six tools and a prompt for Claude Desktop, Claude Code and any MCP client, including a guide to building a test suite. A program of its own that carries no engine and drives `manul serve`, so a policy can allow one and block the other; packaging as a Claude extension is next (ROADMAP §missing 9) |
| `bindings/python` | Working — `manul-browser` on PyPI |
| `bindings/node` | Working — `manul-browser` on npm |
| `conformance/` | Not started |
| Release pipeline | Binaries: `.github/workflows/release.yml` — six targets, checksums, GitHub Release, `core/vX.Y.Z` module tag. Wheels and npm: `bindings/build-packages.sh` builds them, `.github/workflows/publish.yml` smoke-tests and uploads them on a push to `main`, when the version is not on the registries yet |
| What-If REPL | Ported to Go — terminal-only, see the debug contract |
| Custom controls, `CALL HOST` | Go handlers, client handlers via reverse call, or a `--hooks` script |
| Suite hooks | `pkg/lifecycle` — `before_all`/`after_all`/`before_group`/`after_group` |

## Tokens and speed

Measured against Playwright on the same Chrome. Both benchmarks are in
`examples/` and can be run again.

| | Manul | Playwright |
|---|---:|---:|
| Seeing a page: `map` against a snapshot, 8 pages | 1.7–18× fewer tokens | |
| One task end to end: sign in, add to cart, check the cart | 539 tokens (MCP server) | 4,480 (Playwright MCP) |
| Sent with every request: tool definitions and instructions | 1,322 tokens, 6 tools | 4,484, 25 tools |
| 26 tests, 185 steps, each in a context of its own, one worker | 38.8 s | 41.1 s (Playwright Test) |
| The same, four workers | 15.4 s | 16.6 s |

**Tokens.** Playwright acts on an element through a ref from a snapshot, and
every action makes the refs stale, so an agent takes a new snapshot before
each action. Manul acts on the label a person sees, which does not go stale,
so it looks at a page once. A snapshot and a map do not hold the same
things: the map lists labelled controls, not the page's text.

**Speed.** On a page that answers at once the two are about even; on a page
whose content arrives late Manul is faster, because it looks again every
200 ms where Playwright's checks back off to once a second. The suite runs
against a local site, so the network is not in it.

Details, and what the numbers do not show:
[`core/docs/token-efficiency.md`](core/docs/token-efficiency.md) and
[`core/docs/speed.md`](core/docs/speed.md).

## Use it

New to `.hunt` files? [`examples/quickstart`](examples/quickstart/) is twelve
short hunts, one idea each, against a site that ships with them — with a table
that goes from "I want to…" to the lines that do it.

**Python** — `pip install manul-browser`; the wheel ships the binary, and you
need only a system Chrome or Firefox.

```python
import manul

with manul.Session() as s:
    s.step("NAVIGATE to https://example.com")
    s.step("CLICK the 'Sign in' button")
    print(s.map().labels())
```

**Node** — `npm install manul-browser`; npm picks the engine package for your
platform.

```js
import { Session } from 'manul-browser';

const s = await Session.launch({ headless: true });
await s.step('NAVIGATE to https://example.com');
await s.step("CLICK the 'Sign in' button");
console.log((await s.map()).labels());
await s.close();
```

**Go** — embed the engine directly, no subprocess.

```go
sess, _ := agent.Launch(ctx, agent.Options{Headless: true})
defer sess.Close()
sess.Step(ctx, "CLICK the 'Sign in' button")
```

**CLI**

```bash
manul checkout.hunt
manul checkout.hunt --browser firefox --locale uk-UA
manul run-step "CLICK the 'Login' button" --cdp http://127.0.0.1:9222
manul run hunts/ --hooks manul_hooks.py
```

```bash
manul-mcp                                   # the MCP server for Claude Desktop, Claude Code
```

`--hooks` points the engine at a script that supplies custom controls, `CALL
HOST` handlers and suite-level hooks. The engine spawns it and speaks the same
reverse-call protocol a binding speaks — so the script is a few decorators and
one blocking call, and every decision about it stays in the engine. See
[`core/examples/hooks/`](core/examples/hooks/).

## Browsers

`--browser chromium` (the default) drives Chrome, Chromium or Edge over CDP.
`--browser firefox` drives Firefox over **WebDriver BiDi** — not CDP, which
Firefox deprecated in 129 and removed outright in 141. Both engines run the
same scoring, the same DSL and the same in-page JavaScript; only the wire
protocol differs, and the endpoint says which one it is: `http://…` is CDP,
`ws://…/session` is BiDi.

To drive a browser that is already running, set `browser_mode` to `attach` (or
`MANUL_BROWSER_MODE=attach`, or `--attach`) and point `--cdp` at it — a CDP
endpoint for Chromium, the `ws://` URL Firefox prints at startup for Firefox.
That browser is left open when the session ends — Manul did not open it.

Either way, iframes need nothing to switch into — same-origin, cross-origin and
cross-site ones are read and acted on like the page itself — and a tab a step
opens is where the next step runs. Both engines ask pages for the same language
(`locale`, default en-US), so a hunt meets a site the same way on each.

See [`bindings/python/README.md`](bindings/python/README.md),
[`bindings/node/README.md`](bindings/node/README.md) and
[`core/examples/go`](core/examples/go).

## Build

```bash
cd core
go build ./cmd/manul
```

Requires Go ≥ 1.26 and a system Chrome/Chromium or Firefox on PATH. The result
is one static binary with `gorilla/websocket` as its only dependency.

## Documentation

- [`core/docs/`](core/docs/) — engine documentation
- [`spec/contracts/`](spec/contracts/) — behavioural contracts
- [`spec/protocol.md`](spec/protocol.md) — the stdio session protocol
- [`examples/quickstart/`](examples/quickstart/) — the language one idea at a time, offline
- [`examples/python-demo/`](examples/python-demo/) — every feature in one project
- [`examples/node-demo/`](examples/node-demo/) — the same, from Node
- [`core/docs/integration.md`](core/docs/integration.md#mcp-server-claude-desktop-claude-code) — `manul-mcp` in Claude Desktop and Claude Code
- [`core/docs/token-efficiency.md`](core/docs/token-efficiency.md) — tokens an agent spends, against Playwright MCP; rerun it with [`examples/token-bench/`](examples/token-bench/)
- [`core/docs/speed.md`](core/docs/speed.md) — how long the same suite takes, against Playwright Test; rerun it with [`examples/speed-bench/`](examples/speed-bench/)
- [`core/examples/`](core/examples/) — sample `.hunt` files
- [`CLAUDE.md`](CLAUDE.md) — working notes: invariants and traps
- [`ROADMAP.md`](ROADMAP.md) — what is unverified, and what is missing

## License

See [LICENSE](LICENSE).
