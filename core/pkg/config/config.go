// Package config holds the engine-wide runtime configuration for Manul Browser.
// Each hunt execution gets a Config passed through the runtime stack.
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config is the engine-wide runtime configuration.
// Populated via Load(), which applies env vars > JSON file > hardcoded defaults.
type Config struct {
	// CDPEndpoint is the Chrome DevTools Protocol HTTP endpoint.
	// Example: "http://127.0.0.1:9222"
	CDPEndpoint string `json:"cdp_endpoint"`

	// Browser is the browser type to launch ("chromium", "firefox", "webkit").
	Browser string `json:"browser"`

	// BrowserMode decides whether the engine starts its own Chrome or drives
	// one that is already running: "launch" or "attach". Empty means infer —
	// see ResolveBrowserMode. This is the single explicit answer to that
	// question; CDPEndpoint and Browser only feed the inference.
	BrowserMode string `json:"browser_mode"`

	// BrowserArgs are extra flags passed to the browser process on launch.
	BrowserArgs []string `json:"browser_args"`

	// ExecutablePath overrides the browser binary location when non-nil.
	ExecutablePath *string `json:"executable_path,omitempty"`

	// Channel selects a system Chrome/Chromium binary by name (chrome,
	// chrome-beta, chrome-dev, chromium, msedge, firefox-esr, firefox-nightly).
	Channel *string `json:"channel,omitempty"`

	// Locale is the language the launched browser uses and asks pages for, a
	// BCP 47 tag such as "en-US" or "uk-UA". Empty is browser.DefaultLocale.
	Locale string `json:"locale,omitempty"`

	// Headless runs the browser in headless mode.
	Headless bool `json:"headless"`

	// Isolate gives every run of a hunt — each @data: row, each retry — a
	// browser context of its own: no cookies, storage or cache from the run
	// before it. It applies to a browser the engine launched with a profile
	// of its own; a browser it attached to, or one launched on a profile the
	// run names, is the person's, with their sign-ins, and is shared.
	Isolate bool `json:"isolate"`

	// FocusedSelector is a CSS selector for the element an app shows as
	// focused, for VERIFY that 'X' is focused. Apps for a TV move a class
	// about and leave the browser's focus where it was. Empty is the
	// browser's own focus.
	FocusedSelector string `json:"focused_selector,omitempty"`

	// TVKeys gives PRESS the keyCodes of a TV's remote: "samsung", the one
	// set there is (SamsungTVKeys), or empty for a keyboard's. An app for
	// the TV tells the buttons apart by them.
	TVKeys string `json:"tv_keys,omitempty"`

	// MuteAudio launches the browser with its sound off, which is the
	// default: a chat's tests rang the new message sound on every run. It
	// applies to a browser the engine launched; one it attached to is the
	// person's, and keeps its sound.
	MuteAudio bool `json:"mute_audio"`

	// Verbose enables verbose logging.
	Verbose bool `json:"verbose"`

	// DebugMode pauses execution between each DSL command for interactive stepping.
	DebugMode bool `json:"debug_mode"`

	// BreakLines is a list of .hunt file line numbers (1-based) that act as
	// breakpoints when DebugMode is true. Empty means pause on every step.
	BreakLines []int `json:"break_lines"`

	// ExplainMode prints a full scoring breakdown for every targeted element.
	ExplainMode bool `json:"explain_mode"`

	// DefaultTimeout is the per-command context deadline.
	DefaultTimeout time.Duration `json:"timeout"`

	// NavTimeout is the maximum time allowed for page navigation.
	NavTimeout time.Duration `json:"nav_timeout"`

	// ResponseTimeout is how long the browser may take to answer one command
	// before the step fails saying it stopped answering. A hung Chrome kept
	// manul run waiting more than seven minutes, silent: timeout bounds the
	// wait for an element, not a command the browser never answers.
	ResponseTimeout time.Duration `json:"response_timeout"`

	// Screenshot controls when screenshots are taken: "none", "on-fail", "always".
	Screenshot string `json:"screenshot"`

	// HTMLReport enables generation of an HTML execution report.
	HTMLReport bool `json:"html_report"`

	// Retries is the number of times to retry a failed targeting command.
	Retries int `json:"retries"`

	// VerifyMaxRetries is the poll limit for VERIFY assertions before failing.
	VerifyMaxRetries int `json:"verify_max_retries"`

	// Workers is the number of parallel hunt workers in pool mode.
	Workers int `json:"workers"`

	// DisableCache disables the DOM snapshot cache (forces re-probe on every command).
	DisableCache bool `json:"disable_cache"`

	// Tags filters which @tag-annotated commands to execute.
	// Empty slice means run all commands.
	Tags []string `json:"tags"`

	// TestsHome is the root directory where hunt files are resolved.
	TestsHome string `json:"tests_home"`

	// AutoAnnotate automatically adds @tag annotations based on heuristic signals.
	AutoAnnotate bool `json:"auto_annotate"`
}

// jsonConfig is an intermediate struct for JSON unmarshaling.
// All booleans and ints use pointer types so that explicit false/0 in JSON
// is distinguishable from a missing field (nil pointer = absent).
// timeout and nav_timeout are stored as integer milliseconds in JSON.
type jsonConfig struct {
	CDPEndpoint       string   `json:"cdp_endpoint"`
	Browser           string   `json:"browser"`
	BrowserMode       string   `json:"browser_mode"`
	BrowserArgs       []string `json:"browser_args"`
	ExecutablePath    *string  `json:"executable_path"`
	Channel           *string  `json:"channel"`
	Locale            string   `json:"locale"`
	FocusedSelector   string   `json:"focused_selector"`
	TVKeys            string   `json:"tv_keys"`
	Headless          *bool    `json:"headless"`
	Isolate           *bool    `json:"isolate"`
	MuteAudio         *bool    `json:"mute_audio"`
	Verbose           *bool    `json:"verbose"`
	DebugMode         *bool    `json:"debug_mode"`
	BreakLines        []int    `json:"break_lines"`
	ExplainMode       *bool    `json:"explain_mode"`
	TimeoutMs         *int     `json:"timeout"`
	NavTimeoutMs      *int     `json:"nav_timeout"`
	ResponseTimeoutMs *int     `json:"response_timeout"`
	Screenshot        string   `json:"screenshot"`
	HTMLReport        *bool    `json:"html_report"`
	Retries           *int     `json:"retries"`
	VerifyMaxRetries  *int     `json:"verify_max_retries"`
	Workers           *int     `json:"workers"`
	DisableCache      *bool    `json:"disable_cache"`
	Tags              []string `json:"tags"`
	TestsHome         string   `json:"tests_home"`
	AutoAnnotate      *bool    `json:"auto_annotate"`
}

// Default returns a Config with production defaults matching the Python CLI contract.
func Default() Config {
	return Config{
		Browser:          "chromium",
		Headless:         false,
		Isolate:          true,
		MuteAudio:        true,
		DefaultTimeout:   5000 * time.Millisecond,
		NavTimeout:       30000 * time.Millisecond,
		ResponseTimeout:  30000 * time.Millisecond,
		Screenshot:       "on-fail",
		HTMLReport:       false,
		Retries:          0,
		VerifyMaxRetries: 15,
		Workers:          1,
		TestsHome:        "tests",
	}
}

// Load returns a Config with the 3-level priority applied:
//
//  1. Hardcoded defaults (Default())
//  2. manul.config.json in CWD (if present)
//  3. MANUL_* environment variables (highest priority)
func Load() (Config, error) {
	cfg := Default()

	if err := applyJSONFile(&cfg); err != nil {
		return cfg, err
	}
	overrideFromEnv(&cfg)
	if cfg.TVKeys = strings.ToLower(cfg.TVKeys); cfg.TVKeys != "" && cfg.TVKeys != SamsungTVKeys {
		return cfg, fmt.Errorf("tv_keys is %q, and the only remote whose key codes are known is %q", cfg.TVKeys, SamsungTVKeys)
	}
	return cfg, nil
}

// SamsungTVKeys is the value of tv_keys for a Samsung TV's remote.
const SamsungTVKeys = "samsung"

// applyJSONFile reads manul.config.json from the CWD and overlays
// any fields present in the file onto cfg.
func applyJSONFile(cfg *Config) error {
	cwd, err := os.Getwd()
	if err != nil {
		return nil // non-fatal; proceed with defaults
	}
	path := filepath.Join(cwd, "manul.config.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	var raw jsonConfig
	// Windows editors may write a byte order mark, which is no JSON.
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	if raw.CDPEndpoint != "" {
		cfg.CDPEndpoint = raw.CDPEndpoint
	}
	if raw.Browser != "" {
		cfg.Browser = raw.Browser
	}
	if raw.BrowserMode != "" {
		cfg.BrowserMode = raw.BrowserMode
	}
	if raw.BrowserArgs != nil {
		cfg.BrowserArgs = raw.BrowserArgs
	}
	if raw.ExecutablePath != nil {
		cfg.ExecutablePath = raw.ExecutablePath
	}
	if raw.Channel != nil {
		cfg.Channel = raw.Channel
	}
	if raw.Locale != "" {
		cfg.Locale = raw.Locale
	}
	if raw.FocusedSelector != "" {
		cfg.FocusedSelector = raw.FocusedSelector
	}
	if raw.TVKeys != "" {
		cfg.TVKeys = raw.TVKeys
	}
	if raw.Headless != nil {
		cfg.Headless = *raw.Headless
	}
	if raw.Isolate != nil {
		cfg.Isolate = *raw.Isolate
	}
	if raw.MuteAudio != nil {
		cfg.MuteAudio = *raw.MuteAudio
	}
	if raw.Verbose != nil {
		cfg.Verbose = *raw.Verbose
	}
	if raw.DebugMode != nil {
		cfg.DebugMode = *raw.DebugMode
	}
	if len(raw.BreakLines) > 0 {
		cfg.BreakLines = raw.BreakLines
	}
	if raw.ExplainMode != nil {
		cfg.ExplainMode = *raw.ExplainMode
	}
	if raw.TimeoutMs != nil {
		cfg.DefaultTimeout = time.Duration(*raw.TimeoutMs) * time.Millisecond
	}
	if raw.ResponseTimeoutMs != nil {
		cfg.ResponseTimeout = time.Duration(*raw.ResponseTimeoutMs) * time.Millisecond
	}
	if raw.NavTimeoutMs != nil {
		cfg.NavTimeout = time.Duration(*raw.NavTimeoutMs) * time.Millisecond
	}
	if raw.Screenshot != "" {
		cfg.Screenshot = raw.Screenshot
	}
	if raw.HTMLReport != nil {
		cfg.HTMLReport = *raw.HTMLReport
	}
	if raw.Retries != nil {
		cfg.Retries = *raw.Retries
	}
	if raw.VerifyMaxRetries != nil {
		cfg.VerifyMaxRetries = *raw.VerifyMaxRetries
	}
	if raw.Workers != nil {
		cfg.Workers = *raw.Workers
	}
	if raw.DisableCache != nil {
		cfg.DisableCache = *raw.DisableCache
	}
	if len(raw.Tags) > 0 {
		cfg.Tags = raw.Tags
	}
	if raw.TestsHome != "" {
		cfg.TestsHome = raw.TestsHome
	}
	if raw.AutoAnnotate != nil {
		cfg.AutoAnnotate = *raw.AutoAnnotate
	}
	return nil
}

// overrideFromEnv applies MANUL_* environment variables onto cfg.
// Only non-empty env values override; this preserves JSON/default values.
func overrideFromEnv(cfg *Config) {
	if v := os.Getenv("MANUL_CDP_ENDPOINT"); v != "" {
		cfg.CDPEndpoint = v
	}
	if v := os.Getenv("MANUL_BROWSER"); v != "" {
		cfg.Browser = v
	}
	if v := os.Getenv("MANUL_BROWSER_MODE"); v != "" {
		cfg.BrowserMode = v
	}
	if v := os.Getenv("MANUL_BROWSER_ARGS"); v != "" {
		cfg.BrowserArgs = splitArgs(v)
	}
	if v := os.Getenv("MANUL_EXECUTABLE_PATH"); v != "" {
		cfg.ExecutablePath = &v
	}
	if v := os.Getenv("MANUL_CHANNEL"); v != "" {
		cfg.Channel = &v
	}
	if v := os.Getenv("MANUL_LOCALE"); v != "" {
		cfg.Locale = v
	}
	if v := os.Getenv("MANUL_FOCUSED_SELECTOR"); v != "" {
		cfg.FocusedSelector = v
	}
	if v := os.Getenv("MANUL_TV_KEYS"); v != "" {
		cfg.TVKeys = v
	}
	if v := os.Getenv("MANUL_HEADLESS"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Headless = b
		}
	}
	if v := os.Getenv("MANUL_ISOLATE"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Isolate = b
		}
	}
	if v := os.Getenv("MANUL_MUTE_AUDIO"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.MuteAudio = b
		}
	}
	if v := os.Getenv("MANUL_VERBOSE"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Verbose = b
		}
	}
	if v := os.Getenv("MANUL_DEBUG"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.DebugMode = b
		}
	}
	if v := os.Getenv("MANUL_EXPLAIN"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.ExplainMode = b
		}
	}
	if v := os.Getenv("MANUL_TIMEOUT"); v != "" {
		if ms, err := strconv.Atoi(v); err == nil {
			cfg.DefaultTimeout = time.Duration(ms) * time.Millisecond
		} else if d, err := time.ParseDuration(v); err == nil {
			cfg.DefaultTimeout = d
		}
	}
	if v := os.Getenv("MANUL_NAV_TIMEOUT"); v != "" {
		if ms, err := strconv.Atoi(v); err == nil {
			cfg.NavTimeout = time.Duration(ms) * time.Millisecond
		} else if d, err := time.ParseDuration(v); err == nil {
			cfg.NavTimeout = d
		}
	}
	if v := os.Getenv("MANUL_RESPONSE_TIMEOUT"); v != "" {
		if ms, err := strconv.Atoi(v); err == nil {
			cfg.ResponseTimeout = time.Duration(ms) * time.Millisecond
		} else if d, err := time.ParseDuration(v); err == nil {
			cfg.ResponseTimeout = d
		}
	}
	if v := os.Getenv("MANUL_SCREENSHOT"); v != "" {
		cfg.Screenshot = v
	}
	if v := os.Getenv("MANUL_HTML_REPORT"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.HTMLReport = b
		}
	}
	if v := os.Getenv("MANUL_RETRIES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Retries = n
		}
	}
	if v := os.Getenv("MANUL_VERIFY_MAX_RETRIES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.VerifyMaxRetries = n
		}
	}
	if v := os.Getenv("MANUL_WORKERS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Workers = n
		}
	}
	if v := os.Getenv("MANUL_DISABLE_CACHE"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.DisableCache = b
		}
	}
	if v := os.Getenv("MANUL_SEMANTIC_CACHE_ENABLED"); v != "" {
		// Python-engine parity: the inverse control — disabling the cache is
		// equivalent to DisableCache=true. Read after MANUL_DISABLE_CACHE so
		// the explicit semantic-cache toggle wins if both are set.
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.DisableCache = !b
		}
	}
	if v := os.Getenv("MANUL_TAGS"); v != "" {
		cfg.Tags = splitCSV(v)
	}
	if v := os.Getenv("MANUL_TESTS_HOME"); v != "" {
		cfg.TestsHome = v
	}
	if v := os.Getenv("MANUL_AUTO_ANNOTATE"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.AutoAnnotate = b
		}
	}
}

// splitCSV splits a comma-separated string, trimming whitespace from each part.
// splitArgs reads MANUL_BROWSER_ARGS: flags separated by spaces or commas.
// A comma separates two flags only where the next one starts with '-'; it
// was split at every comma, so the contract's own example,
// --window-size=1920,1080, reached the browser as "--window-size=1920" and
// "1080", and flags separated by spaces arrived as one.
func splitArgs(s string) []string {
	var out []string
	for _, field := range strings.Fields(s) {
		start := 0
		for i := 0; i < len(field); i++ {
			if field[i] == ',' && i+1 < len(field) && field[i+1] == '-' {
				if part := field[start:i]; part != "" {
					out = append(out, part)
				}
				start = i + 1
			}
		}
		if part := strings.TrimSuffix(field[start:], ","); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
