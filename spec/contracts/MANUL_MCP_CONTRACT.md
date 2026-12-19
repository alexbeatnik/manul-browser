# Manul Browser — MCP Server Contract

> **Machine-readable contract for `manul-mcp`, the MCP server for Manul** — Claude Desktop, Claude Code, and any other client of the Model Context Protocol — over stdio.
>
> `manul-mcp` is a program of its own, not a subcommand of `manul`, so that an organisation's policy can allow the engine and block the MCP server, or the other way round. It carries no engine: it is built from `pkg/mcp`, `pkg/outcome` and `pkg/utils` alone, which `cmd/manul-mcp`'s tests check. Each browser session is a `manul serve --stdio` child process that it speaks the session protocol (`spec/protocol.md`) to, as the Python and Node bindings do. Every tool is one command of that protocol, and its results are the plain-language renderings in `pkg/outcome` (`StepOutcome.DescribeForLLM`, `RunOutcome.RenderForLLM`, `PageMap.RenderForLLM`). Nothing about scoring, the DSL or the browser is decided by the MCP layer. `manul mcp` was this server until 0.1.7; it now exits with status 2 and says to run `manul-mcp`, which takes the same flags.
>
> `pkg/mcp`'s tests check that `tools/list` matches the `tools` block below: names, titles, parameters and annotations.

```json
{
  "version": "0.2.2",
  "generatedFrom": "pkg/mcp/server.go, pkg/mcp/tools.go, pkg/mcp/engine.go, cmd/manul-mcp/main.go",

  "transport": {
    "kind": "stdio",
    "framing": "JSON-RPC 2.0, one message per line (UTF-8, newline-terminated, no embedded newlines). Batches are not accepted.",
    "stdout": "Carries protocol messages and nothing else.",
    "stderr": "Carries every log line: the client, the engine found, and the engine's own log (the browser launch, the step logs), which the engine writes to the stderr it inherits. --verbose raises the level of both.",
    "maxMessageBytes": 10485760
  },

  "protocolVersions": ["2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"],
  "versionNegotiation": "initialize answers with the protocolVersion the client asked for when it is one of protocolVersions, and with the first (newest) otherwise; the client decides whether it can continue.",

  "connectorName": "manul-browser — the name the server reports, and the one the documentation registers it under (claude mcp add manul-browser, mcpServers.manul-browser). A client shows it, and names the tools after it: mcp__manul-browser__step.",
  "initializeResult": {
    "capabilities": { "tools": { "listChanged": false }, "prompts": { "listChanged": false } },
    "serverInfo": { "name": "manul-browser", "title": "Manul Browser", "version": "<manul-mcp's version, the release it shipped in, e.g. 0.2.2>", "websiteUrl": "https://github.com/alexbeatnik/manul-browser" },
    "instructions": "A short paragraph on how the tools fit together: map to see the labelled controls, step with one line naming one of them, map again only on a new page, VERIFY to check, read/read_text to read, run_hunt for several steps; iframes and new tabs need nothing special; suite_guide before building a test suite."
  },

  "methods": {
    "initialize": "As above.",
    "ping": "Answers {}.",
    "tools/list": "The tools below, in this order. Listing them starts no browser.",
    "tools/call": "Runs one tool. Calls run one at a time, in the order they arrived; ping, tools/list and the prompt methods are answered while a call runs.",
    "prompts/list": "The prompts below. Listing them starts no browser.",
    "prompts/get": "One prompt, rendered with its arguments, as one user message. Starts no browser.",
    "notifications/initialized": "Accepted; no answer.",
    "notifications/cancelled": "Cancels the call with that requestId, running or queued. A cancelled call is not answered. A queued call is never sent to the engine; a command the engine has started runs to its end, within its own timeouts, and its answer is dropped.",
    "otherRequests": "JSON-RPC error -32601 (method not found).",
    "otherNotifications": "Ignored."
  },

  "errors": {
    "protocol": [
      { "code": -32700, "when": "A line that is not a JSON object. id is null." },
      { "code": -32600, "when": "No jsonrpc \"2.0\" or no method." },
      { "code": -32601, "when": "A request method the server does not have." },
      { "code": -32602, "when": "tools/call with no name, or a name that is not a tool; prompts/get with no name, a name that is not a prompt, or without an argument it requires." }
    ],
    "tool": "Everything else is the tool's own answer, with isError true and text that says why: a failed step (with the closest real labels when the scorer saw some), a label that matches nothing, arguments that do not fit the schema, a browser that could not be started. These are meant for the model to read and correct, so they are never protocol errors."
  },

  "engine": {
    "binary": "The manul executable, found at start-up: --engine, then MANUL_BINARY, then manul (manul.exe on Windows) beside manul-mcp — where a release archive puts it — then manul on PATH. A candidate that is not there is passed over, as the bindings do. When none is found manul-mcp still starts: suite_guide works, and every tool that needs a browser fails with isError naming each place that was looked in.",
    "process": "manul serve --stdio (--verbose with --verbose), in manul-mcp's working directory and environment, with MANUL_SCREENSHOT=none and MANUL_HTML_REPORT=false added. Not started until a tool needs a browser.",
    "protocol": "The engine's ready event must name session protocol 1.x; another major version is refused and the call fails with isError. Open's channel, userDataDir and locale arguments need 1.1 (manul 0.1.7), and so does the outcome a failed run carries.",
    "commands": "step → run-step; run_hunt → run with source; map → map; read → read with label; read_text → read with selector and maxChars (the whole page is the selector body, the region the page-text probe reads for none)."
  },

  "session": {
    "opening": "The browser is opened by the first tools/call of a tool that drives it — every tool but suite_guide: manul-mcp starts the engine and sends it open with the flags below as arguments. It launches, or attaches when browser_mode resolves to attach (--cdp, --attach, MANUL_BROWSER_MODE, manul.config.json). A browser that cannot be started fails that call with isError, and its engine is stopped; the next call starts another.",
    "closing": "At end of input, or on SIGINT/SIGTERM, a call still queued is cancelled and the engine's input is closed, which closes its session: a launched browser and its temp profile are removed; an attached browser is left running. An engine that has not exited 10 seconds later is killed.",
    "browserGone": "When a call fails because the browser's connection closed (its window was closed, the process died) or the engine exited, that engine is stopped and the session opened afresh in a new one once, and the call run again; the answer starts with a note that pages that were open are gone. Under --cdp or --attach, or browser_mode attach — as the engine's answer to open says — the session is attached to the browser again, not replaced, and the note says so: 'the connection to the browser was lost, so manul reattached to it; if the browser restarted, the pages it had open are gone'. It said a new one was opened (found testing Freetter).",
    "state": "One session per server, in one engine: one runtime, so DSL variables (EXTRACT … into {x}, SET) and the current tab carry from call to call, as in manul serve."
  },

  "configuration": {
    "precedence": "flags > MANUL_* environment > manul.config.json in the working directory > defaults (MANUL_CONFIG_CONTRACT.md). The engine resolves them: the flags reach it as open's arguments, and it reads the environment and the config file it inherits.",
    "flags": [
      { "flag": "--engine",          "description": "Path of the manul binary. Default: MANUL_BINARY, then manul beside manul-mcp, then manul on PATH." },
      { "flag": "--browser",         "description": "chromium (default, CDP) or firefox (WebDriver BiDi)." },
      { "flag": "--headless",        "description": "Run a launched browser without a window. Default: a visible window." },
      { "flag": "--cdp",             "description": "Drive an already-running browser at this endpoint instead of launching one; implies --attach." },
      { "flag": "--attach",          "description": "Drive an already-running browser at the configured endpoint." },
      { "flag": "--channel",         "description": "Browser channel to launch, as for manul run." },
      { "flag": "--executable-path", "description": "Absolute path of the browser to launch." },
      { "flag": "--user-data-dir",   "description": "Browser profile directory, kept between sessions — sign-ins survive. Default: a fresh temp profile each time." },
      { "flag": "--locale",          "description": "Language the browser uses and asks pages for. Default en-US." },
      { "flag": "--verbose",         "description": "Verbose logging on stderr, manul-mcp's and the engine's." },
      { "flag": "--version",         "description": "Prints 'manul-mcp <version>' and exits." }
    ],
    "forced": "The debugger is off (manul serve turns it off: it would use stdin and stdout), and so are HTML reports and per-step screenshots (MANUL_SCREENSHOT=none, MANUL_HTML_REPORT=false: the client's working directory may not be writable). A SCREENSHOT step still writes its file."
  },

  "tools": [
    {
      "name": "step",
      "title": "Run a step",
      "parameters": { "step": { "type": "string", "required": true } },
      "annotations": { "readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": true },
      "does": "run-step, which is agent.Session.Step, on one line of the DSL (MANUL_DSL_CONTRACT.md). The description lists the common verbs with examples and the qualifiers (NEAR, INSIDE … row with, ON HEADER/FOOTER).",
      "result": "StepOutcome.DescribeForLLM: 'OK: <step> — the page is now <url>', or '<page name> (<url>)' when pages/ names the page, with a warning and the closest labels after a weak match. EXTRACT adds what it read ('OK: <step> — read \"£45.17\"') and PRINT what it printed. 'FAILED: <step>' with the reason and the closest labels otherwise, isError true. A target that is not there (not_found) says nothing was done, that a label taken from map means the page has changed since, and to open what hides it first; one that matches only in part and about equally (ambiguous) says manul did not guess and to quote an exact label. Both end with the page open now. A VERIFY that failed says what it found: what a field holds ('Qty' has value \"1\", expected \"2\"), the state a control is in (target 'Wi-Fi' expected state checked, actual state unchecked), text that is there and should not be ('Error' is present, but expected NOT to be), which page is open. Until 0.2.1 all but the field said the expected text or state is not on the page. USE <block> as a step runs the block — a page file's (USE Login.SignIn) is found in pages/ as a hunt finds it — line by line on the session's variables, and a line that fails is named ('USE Login.SignIn: FILL …'); it failed with 'command \"USE\" not yet implemented'. Neither says the label was made up or too vague: on Comfy the label came from map, and on YouTube 'All' was precise, only absent.",
      "refuses": "An empty step, and one with several lines (use run_hunt)."
    },
    {
      "name": "map",
      "title": "See the page",
      "parameters": {
        "max_per_group":     { "type": "integer", "required": false, "default": 8 },
        "include_unlabeled": { "type": "boolean", "required": false, "default": false }
      },
      "annotations": { "readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": true },
      "does": "map, which is agent.Session.Map: the labelled interactive elements, grouped by landmark, the page's own and those of every iframe the engine enters, whose groups are named '<group> (in frame <host>)'.",
      "result": "PageMap.RenderForLLM, under 'Current page: <url>' ('<page name> (<url>)' when pages/ names it): one line per element, \"'<label>' [<role> — <verb>]\", and '… +N more' for a group cut at max_per_group. Three or more landmarks of one tag and class side by side — a catalogue's product cards — are one group, '<landmark around them> — N cards', in which a label every card has is listed once, and its header says to act on one NEAR its card's title; each card was a group of its own. A landmark is named after a heading of its own, not one inside a card in it. A landmark made by its role is named by the role, as one made by its tag is by the tag: a <div role=\"dialog\"> is 'Dialog: <its label>', not 'Div: …' (navigation → Nav, banner → Header, contentinfo → Footer, complementary → Aside, region → Section, search → Search). While a modal is open the map holds what a person can reach: the window, and nothing it covers or the page makes inert (MANUL_SCORING_CONTRACT.md visibilityChecks); nor what a closed <details> holds, while its <summary> is a button. A slider is '[slider — FILL]'. A page with none says so, and how to go on.",
      "refuses": "A negative max_per_group."
    },
    {
      "name": "read",
      "title": "Read a value",
      "parameters": { "target": { "type": "string", "required": true } },
      "annotations": { "readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": true },
      "does": "read with a label, which is agent.Session.Read: EXTRACT of one labelled value, a field's current value, or a table cell by row and column; iframes included.",
      "result": "The value itself; '(empty)' for a field that holds nothing; isError with 'Nothing on the page is labelled …' when nothing matches.",
      "refuses": "An empty target."
    },
    {
      "name": "read_text",
      "title": "Read the text",
      "parameters": {
        "selector":  { "type": "string",  "required": false, "default": "" },
        "max_chars": { "type": "integer", "required": false, "default": 20000 }
      },
      "annotations": { "readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": true },
      "does": "read with a selector, which is agent.Session.ReadText — manul read-text on the command line: the visible text of the page, or of the region the CSS selector names; transparent text and text set at font-size 0 are left out, each where it stands as a word.",
      "result": "The text, cut at max_chars by the engine with '[+N chars truncated]'. isError for a selector that is not valid CSS, and for one that matches nothing or nothing visible.",
      "refuses": "A negative max_chars."
    },
    {
      "name": "run_hunt",
      "title": "Run several steps",
      "parameters": { "script": { "type": "string", "required": true } },
      "annotations": { "readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": true },
      "does": "run with the script as source, which is agent.Session.Run, on a .hunt script: one step per line, STEP headings, control flow and @var: allowed.",
      "result": "RunOutcome.RenderForLLM: the verdict, the page now open, each step's outcome, and — when it failed — that the steps after the failed one did not run. isError when the run failed. A run that failed a step is told from the outcome the engine's error carries; one that ran no step (a script that does not parse) is told by the error alone.",
      "refuses": "An empty script."
    },
    {
      "name": "suite_guide",
      "title": "How to build a test suite",
      "parameters": {},
      "annotations": { "readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false },
      "does": "Returns pkg/mcp/suite_guide.md, compiled into manul-mcp: how to build a test suite on Manul that lives in a repository and runs in CI — learning the app with map and step first, the layout (flat tests/, lib/ beside it), manul.config.json, lib/env.hunt defaults replaced by --var and MANUL_VAR_*, shared blocks, data-driven tests, running and a GitHub Actions job — with a whole example project against examples/quickstart/site. Opens no browser.",
      "result": "The guide as markdown. Its example project's files are fenced with their paths; the unit tests parse every one, and the e2e suite runs the project.",
      "refuses": "Any argument."
    }
  ],

  "prompts": [
    {
      "name": "build_test_suite",
      "title": "Build a test suite",
      "arguments": {
        "url":      { "required": true,  "description": "Address of the app to test." },
        "journeys": { "required": false, "description": "What to cover; empty means the main journeys found." }
      },
      "renders": "One user message: build a Manul test suite for <url> (covering <journeys>), explore with step and map before writing any step, copy labels from map, write the files and run each with manul run until it passes when files and commands are available, otherwise hand the files over; ask for accounts, secrets and the CI address. The suite guide follows in full.",
      "shownAs": "Claude Code: /mcp__manul-browser__build_test_suite. Claude Desktop: the connector's entry in the attach menu."
    }
  ],

  "annotationsRationale": "A step can submit a form, place an order or delete a record, so step and run_hunt are marked destructive and not idempotent; a client that asks before destructive tools asks before them. map, read and read_text only look. Every tool that drives the browser works on the open web (openWorldHint); suite_guide reads nothing but itself.",
  "argumentRule": "Arguments are decoded strictly: an unknown property is a tool error ('bad arguments: …'), so a misspelt parameter is told rather than ignored."
}
```
