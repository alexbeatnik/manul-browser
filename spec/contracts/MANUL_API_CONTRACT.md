# Manul Browser — Go Embedding API Contract

> **Machine-readable contract for the `pkg/agent` Go embedding API — the programmatic way to drive Manul Browser from a Go application.**
> Consumed by Go programs embedding the engine, agent harnesses, and the `manul` agent subcommands (`map`/`read`/`run-step`), which are thin CLI wrappers over this API.
>
> **Runtime-specific surface.** This is the in-process Go API. It is **not** wire- or
> source-compatible (Go package vs Python class), but they expose the **same
> capabilities** and the **same result shapes**: `StepOutcome`, `PageMap`, and the
> `Reason` enum here are byte-identical to the agent JSON in `MANUL_CLI_CONTRACT.md`
> (the `map`/`read`/`run-step` payloads) and to the failure-reason enum shared
> across the DSL/CLI contracts.

```json
{
  "version": "0.2.0",
  "generatedFrom": "pkg/agent/agent.go :: Options, Session, Launch(), Attach(), (*Session).Close/Read/ReadText/Step/Run/Map, Value, Reason, Cand, StepOutcome, RunOutcome, MapBudget, MapElement, MapGroup, PageMap, TruncateText(), DefaultMaxPerGroup",
  "importPath": "github.com/alexbeatnik/manul-browser/core/pkg/agent",

  "overview": {
    "model": "A Session is a live, owned browser connection plus the targeting runtime. Create one with Launch (Manul Browser spawns Chrome) or Attach (connect to an already-running Chrome). Always Close it.",
    "lifecycleOwnership": "Launch owns the Chrome process (and any temp profile) — Close terminates it. Attach does NOT own Chrome — Close leaves it running.",
    "concurrency": "Every Session method is guarded by an internal mutex; a single Session drives a single page and serializes calls. Use one Session per page/goroutine."
  },

  "options": {
    "type": "Options",
    "fields": [
      { "name": "Headless",       "type": "bool",            "default": false,            "description": "Run Chrome without a visible window (Launch only)." },
      { "name": "Port",           "type": "int",             "default": "0 → free port",  "description": "Debug port for a Launch-managed browser. 0 → the browser picks a free port (--remote-debugging-port=0; Firefox names the one it took in its startup banner) and the Session uses the one it reports. Connect probes 9222 for a running Chrome when it is 0. Ignored by Attach." },
      { "name": "CDPURL",         "type": "string",          "default": "",               "description": "Explicit CDP HTTP endpoint. Ignored by Launch." },
      { "name": "ExecutablePath", "type": "string",          "default": "",               "description": "Override the Chrome binary location (Launch only)." },
      { "name": "UserDataDir",    "type": "string",          "default": "",               "description": "Override the Chrome profile dir (Launch only). Empty → unique temp profile, removed on Close. A profile that already has preferences keeps them: the automation settings are merged over them, and a Preferences file that is not valid JSON fails the launch rather than being replaced." },
      { "name": "Config",         "type": "*config.Config",  "default": "nil → config.Default()", "description": "Engine configuration (see MANUL_CONFIG_CONTRACT.md)." },
      { "name": "Logger",         "type": "*utils.Logger",   "default": "nil → discard",  "description": "Log sink. Nil discards output so an embedding app's stdout/stderr stays clean (and structured agent JSON is not corrupted)." }
    ]
  },

  "constructors": [
    {
      "name": "Launch",
      "signature": "Launch(ctx context.Context, opts Options) (*Session, error)",
      "description": "Spawns a Chrome process owned by Manul Browser, attaches to its first page, and returns a ready Session. Config's locale and channel apply to the launch, as they do for manul run. ctx bounds the launch only: the Session, its browser and its page connection outlive it and end with Close, which tears the process (and temp profile) down."
    },
    {
      "name": "Attach",
      "signature": "Attach(ctx context.Context, cdpURL, urlSubstr string, opts Options) (*Session, error)",
      "description": "Connects to an already-running Chrome at cdpURL (e.g. http://127.0.0.1:9222). When urlSubstr is non-empty, selects the most-recently-active page whose URL contains it; otherwise the first page. ctx bounds attaching only; the page connection outlives it and ends with Close, which leaves Chrome running. Requires a non-empty cdpURL."
    }
  ],

  "sessionMethods": [
    {
      "name": "Close",
      "signature": "(*Session) Close() error",
      "description": "Releases the page connection and, for Launch sessions, terminates Chrome and removes any temp profile. Safe to call multiple times (idempotent)."
    },
    {
      "name": "Read",
      "signature": "(*Session) Read(ctx context.Context, target string) (Value, error)",
      "description": "Extracts the text of the element matching a human label, using only the cheap extraction probe (one CDP round-trip, no full snapshot). A target that names a form control (by label, placeholder, aria-label, title, name, id or test id) reads what the control currently holds — the way to read back a value written by FILL — and is Found even when the control is empty. A target that doesn't resolve (or resolves to empty text) returns Value{Found:false, Reason:ReasonNotFound} with a nil error — 'nothing there' is a normal answer."
    },
    {
      "name": "ReadText",
      "signature": "(*Session) ReadText(ctx context.Context, selector string) (string, error)",
      "description": "Returns the case-preserved, shadow-DOM-aware visible text of the page, sanitized of markup noise (base64/data-*/SVG path data). Transparent text (opacity under 0.01, on the element or around it) is left out, as text VERIFY leaves it out: the topmost transparent elements each take their text out once, so the same words shown elsewhere stay; a region that is itself transparent reads as \"\". Pass a CSS selector to scope to a region; pass \"\" for the whole body. A selector that matches nothing returns \"\" with a nil error — the region is not there, which is not the whole page. A selector that is not valid CSS returns ErrBadSelector. Single probe round-trip."
    },
    {
      "name": "Step",
      "signature": "(*Session) Step(ctx context.Context, instruction string) (StepOutcome, error)",
      "description": "Runs a single plain-English instruction (one DSL line). Failures carry a machine-readable Reason and, for target-resolution problems or low-confidence (<0.35) matches, the top candidates in Near — so an agent can correct course without scanning. A line that is USE <block> runs the block — a page file's, found in pages/ as a hunt finds it, with its @var: defaults below the session's variables — one line after another, stopping at the first that fails, whose outcome is returned with the step named '<instruction>: <line>'."
    },
    {
      "name": "Run",
      "signature": "(*Session) Run(ctx context.Context, huntScript string) (RunOutcome, error)",
      "description": "Executes a full .hunt script (multiple lines, STEP blocks, loops, conditionals) against the session's page and returns a compact aggregate with per-step outcomes. A script with an @data: file runs once per row and the aggregate adds the rows up. Imports, mocks and data files resolve against the working directory."
    },
    {
      "name": "RunFile",
      "signature": "(*Session) RunFile(ctx context.Context, path string) (RunOutcome, error)",
      "description": "Run for a .hunt file on disk. It keeps the file's location, so @import:, MOCK and @data: paths resolve relative to the hunt, as under `manul run <file>`. This is what the session protocol's run {path} and run-suite call."
    },
    {
      "name": "Map",
      "signature": "(*Session) Map(ctx context.Context, budget MapBudget) (PageMap, error)",
      "description": "Returns a landmark-grouped, budgeted scan of the current page (one full-scan JS probe; no navigation), and of every iframe the engine enters — the same frames steps reach into, each scanned with a 2-second bound — whose groups are named '<group> (in frame <host>)'. The bounded alternative to dumping the DOM — deduped, ranked, per-group capped. A form control is listed under the text of the <label> bound to it (by for= or by wrapping it, a trailing ':' or '*' dropped), then its aria-label, placeholder, own text, title, name and id in that order; a <select> is never named after its options. Its own text is the text a person sees: what is drawn at font-size 0 is left out, text node by text node — Allo's colour swatches carry the word 'hex' at that size and were listed as 'hex', and Comfy's rating link as '4.9 4.9 218' for the '4.9 218' it shows — so an element whose only text is drawn that way has no label and is listed only with include_unlabeled. The step snapshot reads text the same way, so a label from Map is the text a step matches."
    }
  ],

  "types": {
    "Value": {
      "description": "Result of a Read.",
      "fields": [
        { "name": "Text",   "type": "string", "description": "Extracted, trimmed text. Empty when Found is false, and when the target is a form control that holds nothing." },
        { "name": "Found",  "type": "bool",   "description": "Whether the target resolved: to non-empty text, or to a form control — whose current value Text carries even when it is empty." },
        { "name": "Reason", "type": "Reason", "description": "ReasonOK when Found, ReasonNotFound otherwise. (Read uses the extraction probe, not the scorer, so it offers no Near candidates — use Step/Map to retarget.)" }
      ]
    },
    "Cand": {
      "description": "Compact candidate surfaced on a failed/low-confidence Step.",
      "json": { "text": "string — human-visible label", "score": "float64 — candidate score" }
    },
    "StepOutcome": {
      "description": "Compact result of one Step. Byte-identical to the run-step agent JSON in MANUL_CLI_CONTRACT.md.",
      "json": {
        "ok":     "bool — step succeeded",
        "step":   "string — raw DSL line (omitempty)",
        "action": "string — lowercase command kind (click, fill, navigate…)",
        "value":  "string — value used/extracted (omitempty)",
        "url":    "string — page URL after the step (omitempty)",
        "page":   "string — what pages/ calls that page, when it names it; never an Auto: placeholder (omitempty, and empty when url is)",
        "reason": "Reason — classifies the outcome; ReasonOK on success",
        "error":  "string — raw error message when ok is false (omitempty)",
        "score":  "float64 — winning candidate score (omitempty when 0)",
        "near":   "[]Cand — top candidates on failure or low-confidence (<0.35) match (omitempty)"
      }
    },
    "RunOutcome": {
      "description": "Compact aggregate of running a whole hunt script.",
      "json": {
        "ok":          "bool",
        "url":         "string (omitempty)",
        "page":        "string — pages/'s name for url (omitempty)",
        "total_steps": "int — steps run; one inside IF, REPEAT, WHILE or FOR EACH counts once, and the block that ran it does not count, nor does a step of the hunt's [TEARDOWN], which is in results all the same (until 0.2.0 it was counted, and a failed one failed the run)",
        "passed":      "int",
        "failed":      "int",
        "results":     "[]StepOutcome (omitempty) — per-step compact outcomes, in order",
        "duration_ms": "int64"
      }
    },
    "MapBudget": {
      "description": "Bounds a Map call so the result stays cheap for an LLM prompt.",
      "fields": [
        { "name": "MaxPerGroup",      "type": "int",  "default": "0 → DefaultMaxPerGroup (8)", "description": "Cap on elements returned per landmark group." },
        { "name": "IncludeUnlabeled", "type": "bool", "default": false, "description": "Keep elements with no human-visible label (rarely useful targets)." }
      ]
    },
    "MapElement": { "description": "One interactive element in a PageMap group.", "json": { "label": "string", "role": "string" } },
    "MapGroup": {
      "description": "A landmark region and its budgeted elements.",
      "json": { "name": "string — landmark label (Page, Main, Nav: …, … [shadow])", "elements": "[]MapElement", "truncated": "int — elements dropped by the cap (omitempty)" }
    },
    "PageMap": {
      "description": "Landmark-grouped, budgeted view of the current page. Identical shape to the `map` agent JSON. Groups ordered: Page → useful landmarks (Main/forms/results) → chrome (header/nav/footer) → rest alphabetically.",
      "json": { "url": "string (omitempty)", "page": "string — pages/'s name for url (omitempty)", "groups": "[]MapGroup" }
    },
    "Reason": {
      "type": "string enum",
      "description": "Machine-readable outcome classifier. Identical to the failure_reasons enum shared across the DSL/CLI contracts.",
      "values": ["ok", "not_found", "ambiguous", "timeout", "verify_failed", "action_failed"],
      "constants": ["ReasonOK", "ReasonNotFound", "ReasonAmbiguous", "ReasonTimeout", "ReasonVerifyFailed", "ReasonActionFailed"]
    }
  },

  "helpers": {
    "TruncateText": { "signature": "TruncateText(s string, maxChars int) string", "description": "Truncate read output to a character budget for prompt safety." },
    "DefaultMaxPerGroup": { "type": "const int", "value": 8, "description": "Per-group element cap when MapBudget.MaxPerGroup is 0." }
  }
}
```
