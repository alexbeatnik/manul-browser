# Manul Browser — CLI Contract

> **Machine-readable contract for the `manul` CLI interface.**
> Consumed by CI/CD integrations, editor tooling, and other downstream consumers.
>
> **Scope.** Subcommands, flags, env vars and exit codes of the `manul` binary.
> Implementation lives under `cmd/manul` + `pkg/...`.

```json
{
  "version": "0.2.4",
  "generatedFrom": "cmd/manul :: main(), _run_hunt_file(), parse_hunt_file(), sync_main(); pkg/config :: _KEY_MAP, global config constants; pkg/scan :: scan_main(); pkg/record :: record_main(); pkg/daemon :: daemon_main()",
  "entryPoints": {
    "console_script": "manul",
    "module": "manul",
    "devCli": "go run ./cmd/manul"
  },
  "subcommands": [
    {
      "id": "run",
      "syntax": "manul <path> [more paths]",
      "description": "Run .hunt files. Accepts .hunt files, directories of .hunt files, or '.' for CWD — as many as are given, each file once, in the order given and sorted within a directory. A directory contributes the .hunt files directly in it, not those of its subdirectories. It launches a browser or attaches to one as the configuration resolves it: --cdp, then browser_mode / MANUL_BROWSER_MODE and cdp_endpoint / MANUL_CDP_ENDPOINT (MANUL_CONFIG_CONTRACT.md). Until 0.1.9 only --cdp was read, and a configuration that said attach launched a browser of its own. When some files do not parse, the error counts them on both sides: 'N/M hunt file(s) failed' with M the files given. A hunt that never ran is counted apart from the failures — 'N/M hunt file(s) failed, K not run', or 'K/M hunt file(s) not run' when none failed: one that no page could be opened for, and those the run did not reach after Ctrl+C. Until 0.2.0 they were failures, and a run whose browser never answered reported '30/30 hunt file(s) failed' for thirty hunts that never started. A browser the run launched that stops answering is launched again, and the hunt asks the new one; if that one does not answer either, the run ends there and the hunts left are not run. The line that says a browser was launched names the browser that was found — Google Chrome, Chromium, Microsoft Edge, Firefox — where it answers and its profile, 'temporary profile <dir>' for one the launch made (until 0.2.0: 'Launched chromium (…, profile )' whatever was found). With --workers each worker launches its browser again in the same way.",
      "positionalArgs": [
        {
          "name": "path",
          "required": true,
          "repeatable": true,
          "description": "Path to a .hunt file, a directory containing .hunt files, '.' for the current directory, or '-' to read one hunt from stdin ('-' cannot be combined with other paths). Every path counts: `manul run tests/*.hunt` runs every file the shell expands to. Only the first used to, and the others were dropped without a word."
        }
      ],
      "isDefault": true,
      "targetDetection": "A first argument that is '.', ends in .hunt, or names an existing directory is run as a target — unless it is a subcommand's name (run, run-step, read, map, schema, serve, mcp, scan, record, daemon, pages, controls, help), which always means the subcommand. A directory with such a name is run as `manul run pages/` or `manul ./pages`."
    },
    {
      "id": "scan",
      "syntax": "manul scan <URL> [--output <file>]",
      "description": "Scan a URL for interactive elements and generate a draft .hunt file. An address without a scheme is opened over https; one with a scheme keeps it — file:///page.html, about: and data: included; until 0.2.0 https:// was put before anything not http, and file:///page.html became https://file:///page.html. The draft holds what a person can reach and read, as map does: nothing in an [inert] subtree, nothing behind an open modal, and no text set at font-size 0 in a label; until 0.2.0 it drafted steps for all three. Controls inside web components are drafted too, and Ctrl+C closes the browser it launched (since 0.2.3).",
      "positionalArgs": [
        {
          "name": "url",
          "required": true,
          "description": "URL to scan for interactive elements."
        }
      ],
      "specificFlags": ["--output"]
    },
    {
      "id": "record",
      "syntax": "manul record <URL> [output_file]",
      "description": "Record browser interactions and generate a .hunt file. The output file is the second argument or --output (default tests/recorded_mission.hunt); both, naming different files, is an error. Until 0.1.9 the second argument was ignored. The recorder runs in every document the page loads and sends each interaction as it happens, so a link followed, a reload or another site is recorded too; until 0.1.9 only the document open when Enter was pressed was read. A URL without a scheme is opened over https, and one with a scheme keeps it (file:///page.html was opened as https://file:///page.html until 0.2.0). Labels and values are quoted so that the steps read back as recorded: in double quotes when an apostrophe would end a single-quoted text, and a text area's line breaks as spaces with a comment saying so; until 0.2.0 a value ending in an apostrophe lost it and a line break split the step. Ctrl+C stops the recording, closes the browser and writes nothing; it used to kill the engine with the browser and its profile still there.",
      "positionalArgs": [
        {
          "name": "url",
          "required": true,
          "description": "URL to open for recording."
        },
        {
          "name": "output_file",
          "required": false,
          "default": "tests/recorded_mission.hunt",
          "description": "Output file path for the recorded hunt."
        }
      ],
      "specificFlags": ["--output", "--browser"]
    },
    {
      "id": "daemon",
      "syntax": "manul daemon <directory>",
      "description": "Run scheduled .hunt files (those with @schedule: headers) as a long-running daemon. --var and MANUL_VAR_* set variables as for run. A flag overrides manul.config.json and MANUL_* only when it is passed: it used to copy every default across, so \"headless\": true and \"browser\": \"firefox\" from the config were undone. A scheduled run launches the browser the configuration describes, channel, executable_path and browser_args included; until 0.1.9 those three were left out. A browser it cannot launch (--browser, browser or MANUL_BROWSER) exits 1 before the daemon starts; until 0.2.0 the daemon started and failed each hunt at its scheduled time. A .hunt file that cannot be read is named on stderr and not scheduled, as one with a bad @schedule is; it was left out without a word. A failed row is retried as retries says, as run does; until 0.2.0 it ran once. A browser that does not answer ends that run's remaining rows, which are not run; the next run at the hunt's time launches a browser of its own.",
      "positionalArgs": [
        {
          "name": "directory",
          "required": true,
          "description": "Directory to scan for scheduled .hunt files."
        }
      ],
      "specificFlags": ["--headless", "--isolate", "--browser", "--screenshot"]
    },
    {
      "id": "test",
      "syntax": "go test ./...",
      "description": "Dev-only: runs the synthetic DOM test suite via go test. This workflow is not exposed through the installed `manul` binary.",
      "devOnly": true
    },
    {
      "id": "controls",
      "syntax": "manul controls list [--hooks <file>]",
      "description": "List the custom controls registered in this process, as 'page → target' lines. The binary registers none of its own: with --hooks it starts that hook script (as run's --hooks does), lists what the script registers and stops it; without, it says so and points at --hooks. Nothing is scanned from disk. With no subcommand it lists, as 'default' below says; until 0.2.0 it exited 1 with 'subcommand required', and there was no --hooks, so the list was always empty.",
      "positionalArgs": [
        {
          "name": "subcommand",
          "required": false,
          "default": "list",
          "description": "Currently only 'list' is supported. Any other value exits 1."
        }
      ]
    },
    {
      "id": "pages",
      "syntax": "manul pages [list|migrate]",
      "description": "Inspect and migrate the per-site page registry. `list` prints every address the registry under pages/ (in the CWD) names, site by site — the JSON fragments' keys and the page files' @url, those that work on any site under 'any site' — as 'key → page' lines, or says the registry is empty; until 0.2.0 it printed the directory and a hint to read the fragments. `migrate <legacy-pages.json>` splits a legacy pre-0.0.9.30 pages.json into pages/<safe_netloc>.json fragments and renames the original to pages.json.bak.",
      "positionalArgs": [
        {
          "name": "subcommand",
          "required": false,
          "default": "list",
          "description": "'list' or 'migrate' (which takes the legacy file as a second argument). Required; anything else exits 1."
        }
      ]
    },
    {
      "id": "schema",
      "syntax": "manul schema [--json]",
      "description": "Agent command. Emits the DSL grammar + agent JSON shapes (verbs, hunt_rules, step_outcome, page_map, failure_reasons, agent_commands) as a compact JSON contract for an external LLM driver. No browser needed; payload on stdout, logs on stderr. --json is accepted for symmetry (output is always JSON). Every verb's syntax is one the parser reads, each placeholder landing in the step; until 0.2.0 four were not: DRAG was given as 'Drag '<label>' to '<target>'', which parsed with neither end, DOUBLE CLICK and RIGHT CLICK in hyphenated forms that are not commands, and SCROLL with 'to '<label>'', which scrolled the window. A positional argument exits 1 ('unexpected argument'); until 0.2.0 it was ignored.",
      "positionalArgs": []
    },
    {
      "id": "map",
      "syntax": "manul map [--cdp <url>] [--tab <url-substr>] [--max-per-group <n>] [--include-unlabeled]",
      "description": "Agent command. Attaches to an already-running Chrome over CDP (default http://127.0.0.1:9222) and emits a compact, landmark-grouped JSON map of the open page ({url, groups:[{name, elements:[{label, role, editable?}], truncated?}]}), deduped and per-group capped (default 8). Groups are ordered Page → content landmarks → chrome. A form control's label is the text of the <label> bound to it when it has one. A <summary> is a button and a range input a slider; what a closed <details> holds is not listed (MANUL_SCORING_CONTRACT.md visibilityChecks). Until 0.2.1 the map left out a <summary>, called a slider a textbox and listed a closed menu's contents. Since 0.1.9 it reads manul.config.json and MANUL_* as run does — timeout, response_timeout and the rest; it ran with the defaults whatever they said — and without --cdp it attaches to cdp_endpoint / MANUL_CDP_ENDPOINT, else http://127.0.0.1:9222. The debugger stays off: it would prompt on the stdout the JSON goes to. Flags may come in any order, and a positional argument exits 1 ('unexpected argument'); until 0.2.0 parsing stopped at the first one and dropped the rest, flags included.",
      "positionalArgs": []
    },
    {
      "id": "read",
      "syntax": "manul read '<label>' [--cdp <url>] [--tab <url-substr>] [--selector '<css>'] [--max-chars <n>]",
      "description": "Agent command. Attaches over CDP and reads off the open page without a full scan. Targeted form resolves a human label and extracts its value → {value, found, reason}; a label that names a form control reads what the control currently holds, and found is true even when that is empty. With --selector, returns the sanitized visible text of that CSS region → {text, selector}, optionally truncated to --max-chars; a selector that matches nothing gives an empty text, and one that is not valid CSS is an error. Since 0.1.9 it reads manul.config.json and MANUL_* as run does — timeout, response_timeout and the rest; it ran with the defaults whatever they said — and without --cdp it attaches to cdp_endpoint / MANUL_CDP_ENDPOINT, else http://127.0.0.1:9222. The debugger stays off: it would prompt on the stdout the JSON goes to.",
      "positionalArgs": [
        {
          "name": "label",
          "required": false,
          "description": "Human-visible label to read; omit when using --selector."
        }
      ]
    },
    {
      "id": "read-text",
      "syntax": "manul read-text ['<css>'] [--cdp <url>] [--tab <url-substr>] [--max-chars <n>]",
      "description": "Agent command, since 0.1.8: the MCP tool read_text under the CLI, by its name. Attaches over CDP and returns the sanitized visible text of the open page, or of the CSS region the selector names — without transparent text or text set at font-size 0, and a hidden word is taken out only where it stands as a word (until 0.2.0 text at size 0 was kept, and a hidden 'in' was cut out of 'Please log in to continue') → {text, selector}, optionally truncated to --max-chars (default: no limit). With a selector it is read --selector; without one it reads the whole page, which read could not. Since 0.1.9 it reads manul.config.json and MANUL_* as run does — timeout, response_timeout and the rest; it ran with the defaults whatever they said — and without --cdp it attaches to cdp_endpoint / MANUL_CDP_ENDPOINT, else http://127.0.0.1:9222. The debugger stays off: it would prompt on the stdout the JSON goes to.",
      "positionalArgs": [
        {
          "name": "selector",
          "required": false,
          "description": "CSS selector of the region; omit for the whole page."
        }
      ]
    },
    {
      "id": "run-step",
      "syntax": "manul run-step '<instruction>' [--cdp <url>] [--tab <url-substr>] [--timeout <duration>] [--compact | --json]",
      "description": "Agent command. Attaches over CDP and runs one plain-English DSL instruction against the open page, emitting a compact step-outcome JSON {ok, step, action, value?, url?, page?, reason, error?, score?, near?}; page is what pages/ calls the page, when it names it. Exit code is non-zero when ok is false. 'near' lists top candidates on failure or a low-confidence (<0.35) match. Since 0.1.9 it reads manul.config.json and MANUL_* as run does — timeout, response_timeout and the rest; it ran with the defaults whatever they said — and without --cdp it attaches to cdp_endpoint / MANUL_CDP_ENDPOINT, else http://127.0.0.1:9222. The debugger stays off: it would prompt on the stdout the JSON goes to. --timeout (10s, 500ms) sets the step's timeout as run's does, over the configuration; until 0.2.1 run-step did not take it. --json prints the runtime's own result, {command, success, error?}, instead; a USE <block> or USE <page>.<block> step runs the same with it as without (runtime.UseBlock), where until 0.1.9 it failed with 'command \"USE\" not yet implemented'.",
      "positionalArgs": [
        {
          "name": "instruction",
          "required": true,
          "description": "One DSL line, e.g. \"Click the 'Login' button\"."
        }
      ]
    },
    {
      "id": "mcp",
      "syntax": "manul mcp",
      "description": "Not a server any more: the MCP server is manul-mcp, a program of its own that ships beside manul and takes the flags manul mcp took, so that a policy can allow the engine and block the MCP server, or the other way round (MANUL_MCP_CONTRACT.md). manul mcp writes that to stderr and exits with status 2.",
      "positionalArgs": []
    }
  ],
  "flags": [
    {
      "id": "headless",
      "flag": "--headless",
      "type": "boolean",
      "default": false,
      "configKey": "headless",
      "envVar": "MANUL_HEADLESS",
      "description": "Run browser in headless mode. Applies to every browser a run launches, the one of each --workers worker included. Passed false (--headless=false) it turns off what the config file or MANUL_* turned on; it could only turn it on until 0.1.9.",
      "appliesTo": ["run", "scan", "record", "daemon"]
    },
    {
      "id": "isolate",
      "flag": "--isolate",
      "type": "boolean",
      "default": true,
      "configKey": "isolate",
      "envVar": "MANUL_ISOLATE",
      "description": "Give every run of a hunt — each @data: row, each retry — a browser context of its own, in a browser the run launched on a profile of its own (MANUL_CONFIG_CONTRACT.md isolate). --isolate=false shares one tab, its cookies and storage across the run. Overrides the config and MANUL_ISOLATE only when passed.",
      "appliesTo": ["run", "daemon"]
    },
    {
      "id": "browser",
      "flag": "--browser",
      "type": "string",
      "default": "chromium",
      "configKey": "browser",
      "envVar": "MANUL_BROWSER",
      "allowedValues": ["chromium", "firefox", "electron"],
      "aliases": {"chromium": ["chrome", "chromium-browser", "msedge", "edge"], "firefox": ["mozilla", "gecko"]},
      "description": "Browser engine to launch. `chromium` is driven over CDP, `firefox` over WebDriver BiDi. An unsupported value exits non-zero before anything is launched.",
      "appliesTo": ["run", "scan", "record", "daemon"]
    },
    {
      "id": "locale",
      "flag": "--locale",
      "type": "string",
      "default": "en-US",
      "configKey": "locale",
      "envVar": "MANUL_LOCALE",
      "description": "Language the launched browser uses and asks pages for (navigator.language, Accept-Language), e.g. uk-UA. The same on both engines; workers get it too. The daemon takes it from the config key or MANUL_LOCALE, having no flag; scan, record and the agent API launch with the default.",
      "appliesTo": ["run"]
    },
    {
      "id": "workers",
      "flag": "--workers",
      "type": "integer",
      "default": 1,
      "minimum": 1,
      "configKey": "workers",
      "envVar": "MANUL_WORKERS",
      "description": "Max hunt files to run in parallel. Each worker is a goroutine with its own browser instance, launched with the run's --headless, --browser, --channel and --executable-path; --cdp, --target and --user-data-dir do not apply to workers and are reported as ignored. Passing --workers 1 overrides a configured value. Forced to 1 when --debug or --break-lines is active. An interrupt (Ctrl+C, SIGTERM) cancels the run in either mode: steps stop, hunts not yet started are counted as failed, and every launched browser is closed and its temp profile removed before the process exits; a second interrupt ends it at once.",
      "appliesTo": ["run"]
    },
    {
      "id": "timeout",
      "flag": "--timeout",
      "type": "duration",
      "default": "5s",
      "configKey": "timeout",
      "envVar": "MANUL_TIMEOUT",
      "description": "How long a step looks again for a target that is not on the page yet, and a VERIFY for what it checks; 0 turns looking again for a target off. WAIT FOR and WAIT FOR SELECTOR wait 15s, or this long when it is longer or under 5s (until 0.2.4 a shorter one did not reach them). NAVIGATE and WAIT FOR RESPONSE go by nav_timeout, one command to the browser by response_timeout.",
      "example": "--timeout 10s",
      "appliesTo": ["run", "run-step"]
    },
    {
      "id": "tags",
      "flag": "--tags",
      "type": "string",
      "default": null,
      "description": "Comma-separated tag filter. Only run .hunt files whose @tags: header contains at least one matching tag.",
      "example": "--tags smoke,regression",
      "appliesTo": ["run"]
    },
    {
      "id": "var",
      "flag": "--var",
      "type": "string",
      "repeatable": true,
      "default": null,
      "envVar": "MANUL_VAR_<name>",
      "description": "Set a variable for every hunt of the run: --var site=https://staging.example.com is {site}. It is the value of its name from the first line of each hunt on, so a @var: of the same name — or one built from it, such as @var: {login} = {site}/login — does not replace it but falls back to it; an imported @var: is below it too, and a row of @data: is above it. The environment does the same: MANUL_VAR_password=… is {password}, the rest of the name taken as written, so a CI secret reaches a hunt without being written into one. A flag wins over the environment. A name may be written with its braces ({site}=…); a value without a name, or without '=', exits 1 before anything runs.",
      "example": "--var site=https://staging.example.com --var user=ada",
      "appliesTo": ["run", "daemon"]
    },
    {
      "id": "hooks",
      "flag": "--hooks",
      "type": "string",
      "default": null,
      "description": "Path to a hook script supplying custom controls, CALL HOST handlers and suite-level hooks. The engine spawns it and speaks the reverse-call half of the session protocol down its stdio; the script's stdout carries that protocol and nothing else, its stderr passes through. Interpreter is chosen by extension: .py runs under $MANUL_PYTHON or the first of python/python3 on PATH (python first on Windows, where python3 is usually the Store alias stub), .js/.mjs/.cjs under $MANUL_NODE or node, .exe and any executable file directly. Registration completes before the first hunt starts; the script is shut down by closing its stdin after the last after-all hook, with 10s grace before it is killed. The script runs in a process group of its own, so Ctrl+C reaches only the engine; after an interrupt the after-all hooks still run, for at most a minute.",
      "example": "--hooks manul_hooks.py",
      "appliesTo": ["run"]
    },
    {
      "id": "debug",
      "flag": "--debug",
      "type": "boolean",
      "default": false,
      "description": "Interactive step-by-step mode with visual element highlighting. Pauses before every step. Forces --workers 1. Mutually exclusive with --break-lines in practice.",
      "appliesTo": ["run"]
    },
    {
      "id": "break_lines",
      "flag": "--break-lines",
      "type": "string",
      "default": null,
      "description": "Comma-separated list of .hunt file line numbers to pause at. Drives gutter-breakpoint style debugging from an editor. Forces --workers 1. It replaces the config's break_lines rather than adding to them, and a value that is not a line number is refused: one was skipped, and a list of nothing but typos paused at every step.",
      "example": "--break-lines 5,10,15",
      "appliesTo": ["run"]
    },
    {
      "id": "retries",
      "flag": "--retries",
      "type": "integer",
      "default": 0,
      "minimum": 0,
      "configKey": "retries",
      "envVar": "MANUL_RETRIES",
      "description": "Retry failed hunt files up to N times, sequentially or with --workers. Each attempt starts from a fresh runtime, in a browser context of its own or, where the run has none (--cdp, --user-data-dir), on the same page; a page that was closed or whose connection was lost is opened again, as a hunt's page is (until 0.2.2 every retry failed on it). A hunt that passes on a retry is marked 'flaky' (result fields flaky and attempts, run_history status 'flaky') and counts as passed; a data-driven hunt retries row by row. The daemon retries a scheduled hunt the same way, from retries / MANUL_RETRIES (until 0.2.0 it did not).",
      "appliesTo": ["run"]
    },
    {
      "id": "screenshot",
      "flag": "--screenshot",
      "type": "string",
      "default": "on-fail",
      "configKey": "screenshot",
      "envVar": "MANUL_SCREENSHOT",
      "allowedValues": ["on-fail", "always", "none"],
      "description": "Screenshot capture mode for hunt runs. 'on-fail' saves the page as it stood after each failed step, 'always' after every step, 'none' nothing. Files are written as PNGs under screenshots/ in the working directory; each step result carries its file in screenshot_path, which the HTML report links. A block (IF, REPEAT, WHILE, FOR EACH) adds none of its own: the step that failed inside it already has one. Single agent steps (run-step) are never captured.",
      "appliesTo": ["run", "daemon"]
    },
    {
      "id": "html_report",
      "flag": "--html-report",
      "type": "boolean",
      "default": false,
      "configKey": "html_report",
      "envVar": "MANUL_HTML_REPORT",
      "description": "Write a self-contained HTML report for each hunt — for each row of a hunt with @data: — as reports/report_<title>_<YYYYMMDD_HHMMSS>_<seq>.html, and print its path. There is no aggregate report and no merging across invocations.",
      "appliesTo": ["run"]
    },
    {
      "id": "explain",
      "flag": "--explain",
      "type": "boolean",
      "default": false,
      "configKey": "explain_mode",
      "envVar": "MANUL_EXPLAIN",
      "description": "Print detailed heuristic score breakdown for each element resolution, and which element it chose: its tag and role, the link or button it is inside, and the link's href. Passed false (--explain=false) it turns off what the config file or MANUL_* turned on; it could only turn it on until 0.1.9.",
      "appliesTo": ["run"]
    },
    {
      "id": "json",
      "flag": "--json",
      "type": "boolean",
      "default": false,
      "configKey": null,
      "envVar": null,
      "description": "Print each hunt's result (HuntResult: hunt_file, title, total_steps, passed, failed, results, …) as an indented JSON document on stdout — one document per hunt, and per row of a hunt with @data:, one after another rather than in an array. Human logs go to stderr.",
      "appliesTo": ["run"]
    },
    {
      "id": "jsonl",
      "flag": "--jsonl",
      "type": "boolean",
      "default": false,
      "configKey": null,
      "envVar": null,
      "description": "Stream JSON Lines to stdout: {\"event\":\"step\",\"data\":<step result>} per step, then {\"event\":\"result\",\"data\":<HuntResult>} per hunt. Human logs go to stderr. With --workers > 1 only the result lines are emitted, and a warning says so.",
      "appliesTo": ["run"]
    },
    {
      "id": "disable_cache",
      "flag": "--disable-cache",
      "type": "boolean",
      "default": false,
      "configKey": "disable_cache",
      "envVar": "MANUL_DISABLE_CACHE",
      "description": "Re-probe the page for every command instead of reusing the DOM snapshot taken earlier in the step. MANUL_SEMANTIC_CACHE_ENABLED=false does the same.",
      "appliesTo": ["run"]
    },
    {
      "id": "executable_path",
      "flag": "--executable-path",
      "type": "string",
      "default": null,
      "configKey": "executable_path",
      "envVar": "MANUL_EXECUTABLE_PATH",
      "description": "Absolute path to a custom browser or Electron app executable. Use with OPEN APP command in .hunt files for desktop automation.",
      "appliesTo": ["run"]
    },
    {
      "id": "cdp_endpoint",
      "flag": "--cdp",
      "type": "string",
      "default": null,
      "configKey": "cdp_endpoint",
      "envVar": "MANUL_CDP_ENDPOINT",
      "description": "Attach to a running browser at this endpoint instead of launching one. The scheme selects the protocol: http://127.0.0.1:9222 is CDP/Chromium, ws://127.0.0.1:9222/session is WebDriver BiDi/Firefox (a bare ws://host:port, as Firefox prints it, gets /session appended). Without --target the first hunt of a run takes the first page the browser lists, and the ones after it stay on that page while it is open. The log of each hunt names its page by address and id ('Page: …'). Until 0.2.2 each hunt took the first page anew, and an Electron app that had opened a second view meanwhile could list that one first.",
      "appliesTo": ["run"]
    },
    {
      "id": "target",
      "flag": "--target",
      "type": "string",
      "default": null,
      "configKey": null,
      "envVar": null,
      "description": "With --cdp, select the page whose URL contains the given substring (form: url=<substr>; the url= prefix is optional), for each hunt anew. When no page's does, the hunt is not run. Name the window with it when an app has several pages, as an Electron app with embedded views does.",
      "appliesTo": ["run"]
    },
    {
      "id": "output",
      "flag": "--output",
      "type": "string",
      "default": null,
      "description": "Output file path for scan and record subcommands.",
      "appliesTo": ["scan", "record"]
    },
    {
      "id": "help",
      "flag": "--help",
      "aliases": ["-h"],
      "type": "boolean",
      "description": "Print usage information and exit. As the first argument (--help, -help, -h, or the word help) it prints the usage of every subcommand; until 0.2.0 --help and -h there were taken for flags of run and printed run's flags alone. It names every flag of run; 0.2.1 and 0.2.2 left out --jsonl, --hooks, --debug, --locale, --target, --disable-cache and --version. A program that asks which flags run takes reads manul run --help. After a subcommand it prints that subcommand's flags.",
      "appliesTo": ["run", "scan", "record", "daemon"]
    }
  ],
  "configPriority": [
    "CLI flag (highest)",
    "Environment variable (MANUL_*)",
    "manul.config.json",
    "Built-in default (lowest)"
  ],
  "configFile": {
    "filename": "manul.config.json",
    "resolution": "CWD only (./manul.config.json). Unknown keys are ignored silently.",
    "keys": [
      { "key": "headless",               "envVar": "MANUL_HEADLESS",               "type": "boolean",       "default": "false" },
      { "key": "isolate",                "envVar": "MANUL_ISOLATE",                "type": "boolean",       "default": "true" },
      { "key": "browser",                "envVar": "MANUL_BROWSER",                "type": "string",        "default": "chromium" },
      { "key": "browser_args",           "envVar": "MANUL_BROWSER_ARGS",           "type": "string[]",      "default": "[]" },
      { "key": "timeout",                "envVar": "MANUL_TIMEOUT",                "type": "integer",       "default": "5000" },
      { "key": "nav_timeout",            "envVar": "MANUL_NAV_TIMEOUT",            "type": "integer",       "default": "30000" },
      { "key": "disable_cache",          "envVar": "MANUL_DISABLE_CACHE",          "type": "boolean",       "default": "false" },
      { "key": "verbose",                "envVar": "MANUL_VERBOSE",                "type": "boolean",       "default": "false" },
      { "key": "debug_mode",             "envVar": "MANUL_DEBUG",                  "type": "boolean",       "default": "false" },
      { "key": "break_lines",            "envVar": null,                           "type": "integer[]",     "default": "[]" },
      { "key": "tags",                   "envVar": "MANUL_TAGS",                   "type": "string[]",      "default": "[]" },
      { "key": "verify_max_retries",     "envVar": "MANUL_VERIFY_MAX_RETRIES",     "type": "integer",       "default": "15" },
      { "key": "workers",                "envVar": "MANUL_WORKERS",                "type": "integer",       "default": "1" },
      { "key": "tests_home",             "envVar": "MANUL_TESTS_HOME",             "type": "string",        "default": "tests" },
      { "key": "auto_annotate",          "envVar": "MANUL_AUTO_ANNOTATE",          "type": "boolean",       "default": "false" },
      { "key": "channel",                "envVar": "MANUL_CHANNEL",                "type": "string | null", "default": "null" },
      { "key": "locale",                 "envVar": "MANUL_LOCALE",                 "type": "string",        "default": "en-US" },
      { "key": "executable_path",        "envVar": "MANUL_EXECUTABLE_PATH",        "type": "string | null", "default": "null" },
      { "key": "cdp_endpoint",           "envVar": "MANUL_CDP_ENDPOINT",           "type": "string | null", "default": "null" },
      { "key": "retries",                "envVar": "MANUL_RETRIES",                "type": "integer",       "default": "0" },
      { "key": "screenshot",             "envVar": "MANUL_SCREENSHOT",             "type": "string",        "default": "on-fail" },
      { "key": "html_report",            "envVar": "MANUL_HTML_REPORT",            "type": "boolean",       "default": "false" },
      { "key": "explain_mode",           "envVar": "MANUL_EXPLAIN",                "type": "boolean",       "default": "false" }
    ]
  },
  "exitCodes": {
    "0": "All hunts passed (includes flaky and warning statuses)",
    "1": "One or more hunts failed or are broken"
  },
  "runSummary": "A run of more than one file ends with a line on stderr that counts them: 'N/N hunt file(s) passed', and for a run that fails, of any size, 'N/M hunt file(s) failed', 'N/M hunt file(s) not run' or 'N/M hunt file(s) failed, K not run'. Until 0.2.4 a run that passed ended with the last file's own result and no count.",
  "outputArtifacts": [
    {
      "id": "run_history",
      "path": "reports/run_history.jsonl",
      "format": "JSON Lines",
      "description": "Append-only history of all mission results. Each line is a JSON object with file, name, timestamp, status, duration_ms. Before 0.1.8 it was reports/run_history.json, a name that made readers take it for one JSON document; the first record an engine from 0.1.8 on writes moves a run_history.json it finds to this name, when there is no run_history.jsonl yet, and appends after it.",
      "alwaysGenerated": true
    },
    {
      "id": "html_report",
      "path": "reports/report_<title>_<YYYYMMDD_HHMMSS>_<seq>.html",
      "description": "Self-contained HTML report, one per hunt (one per row for a hunt with @data:). <seq> is a per-process counter, so parallel workers never overwrite each other. <title> is the hunt's title in lower case with _ for spaces: letters and digits of any script, - and _, at most 150 bytes, or untitled. Until 0.2.3 only Latin letters were kept, and a longer title could make a name no file system takes.",
      "alwaysGenerated": false,
      "trigger": "--html-report flag or html_report config key"
    },
    {
      "id": "screenshots",
      "path": "screenshots/*.png",
      "description": "Step screenshots per the --screenshot mode (fail_<ms>_<n>.png), plus the files SCREENSHOT \"name\" asks for.",
      "alwaysGenerated": false
    }
  ],
  "notGenerated": "There is no reports/last_run.log, no aggregate reports/manul_report.html and no reports/manul_report_state.json; the engine writes neither a run log nor report-session state.",
  "missionStatuses": [
    {
      "id": "pass",
      "label": "PASS",
      "icon": "✅",
      "description": "All steps succeeded on the first attempt.",
      "exitCode": 0
    },
    {
      "id": "fail",
      "label": "FAIL",
      "icon": "❌",
      "description": "One or more steps failed and all retries (if any) also failed.",
      "exitCode": 1
    },
    {
      "id": "broken",
      "label": "BROKEN",
      "icon": "💥",
      "description": "The [SETUP] hook failed before any browser step ran, or @before_all / @before_group failed.",
      "exitCode": 1
    },
    {
      "id": "flaky",
      "label": "FLAKY",
      "icon": "⚠️",
      "description": "Failed on first attempt but passed on a retry. Counted as passed for exit code purposes.",
      "exitCode": 0
    },
    {
      "id": "warning",
      "label": "WARNING",
      "icon": "⚠️",
      "description": "All steps passed but one or more VERIFY SOFTLY assertions failed. Counted as passed for exit code.",
      "exitCode": 0
    }
  ],
  "parallelModel": {
    "mechanism": "One process. pkg/worker runs hunts on a pool of goroutines, each Worker launching and owning its own browser.",
    "concurrency": "At most `workers` hunts — and browsers — at once.",
    "stdout": "Results are printed after the pool finishes, in submission order, each under a '📜 <file> (worker N)' header on stderr.",
    "htmlReport": "One report per hunt, exactly as in a sequential run.",
    "runHistory": "Appended by the parent for every hunt.",
    "globalVars": "Each worker's runtime is seeded with the suite's GlobalContext variables directly.",
    "restrictions": [
      "--debug and --break-lines force --workers 1 (sequential)",
      "--jsonl emits only the per-hunt result lines, not per-step lines",
      "Suite hooks still run once per suite: before_all/after_all once, group hooks once per hunt. Callbacks to a --hooks script are serialised over its one pipe."
    ]
  },
  "parsedHuntFile": {
    "type": "ParsedHunt (NamedTuple, 12 fields)",
    "fields": [
      { "name": "mission",         "type": "str",                     "description": "Concatenated mission body (non-header, non-hook, non-comment lines). USE directives are expanded inline." },
      { "name": "context",         "type": "str",                     "description": "@context: value" },
      { "name": "title",           "type": "str",                     "description": "@title: value (or @blueprint:)" },
      { "name": "step_file_lines", "type": "list[int]",               "description": "1-based file line numbers for each mission line, for breakpoint mapping. Expanded USE actions get synthetic line 0." },
      { "name": "setup_lines",     "type": "list[str]",               "description": "Extracted [SETUP] block instruction strings" },
      { "name": "teardown_lines",  "type": "list[str]",               "description": "Extracted [TEARDOWN] block instruction strings" },
      { "name": "parsed_vars",     "type": "dict[str, str]",          "description": "Key/value pairs from @var: headers (keys stored without braces)" },
      { "name": "tags",            "type": "list[str]",               "description": "Tags from @tags: header (empty list if absent)" },
      { "name": "data_file",       "type": "str",                     "description": "@data: file path (empty string if absent)" },
      { "name": "schedule",        "type": "str",                     "description": "@schedule: expression (empty string if absent)" },
      { "name": "exports",         "type": "list[str]",               "description": "Block names from @export: headers (empty list if absent). ['*'] for wildcard export." },
      { "name": "imports",         "type": "list[ImportDirective]",   "description": "Parsed @import: directives (empty list if absent). Each has block_names, source, aliases." }
    ],
    "scriptAliasRewriting": "@script: aliases are resolved and rewritten to real dotted paths in mission lines and hook lines before returning"
  },
  "debugProtocol": {
    "description": "Stdin/stdout protocol between the CLI runner and a non-TTY driver for gutter breakpoint debugging.",
    "pauseMarker": "\\x00MANUL_DEBUG_PAUSE\\x00{\"step\":\"...\",\"idx\":N}\\n",
    "stdinCommands": [
      { "command": "next\\n",       "effect": "Advance one step then pause again" },
      { "command": "continue\\n",   "effect": "Run until the next gutter breakpoint or end" },
      { "command": "debug-stop\\n", "effect": "Clear all breakpoints; run to completion without pausing" },
      { "command": "abort\\n",      "effect": "Force-kill the process (extension sends this + kills after 500ms)" },
      { "command": "explain\\n",    "effect": "Trigger DOMScorer explain output for the current step" }
    ],
    "ttyDetection": "_Tee.isatty() delegates to the underlying terminal so --debug TTY prompts work correctly even when stdout is tee'd to a log file"
  }
}
```
