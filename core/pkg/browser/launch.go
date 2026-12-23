// Package browser — engine selection: which browser to start, and which
// protocol to drive it with once it is up.
package browser

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/alexbeatnik/manul-browser/core/pkg/bidi"
	"github.com/alexbeatnik/manul-browser/core/pkg/cdp"
)

// Engine names accepted by Launch and by the `browser` config field.
const (
	EngineChromium = "chromium"
	EngineFirefox  = "firefox"
)

// NormalizeEngine maps a user-supplied browser name onto an engine this build
// can launch. An empty name is Chromium, the default the engine has always had.
//
// "electron" is accepted as Chromium because it is the deprecated spelling of
// browser_mode "attach" (see config.ResolveBrowserMode); it reaches Launch only
// when a caller has also asked for launch mode explicitly.
func NormalizeEngine(name string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "chromium", "chrome", "chromium-browser", "msedge", "edge", "electron":
		return EngineChromium, nil
	case "firefox", "mozilla", "gecko":
		return EngineFirefox, nil
	default:
		return "", fmt.Errorf("unsupported browser %q: want %q or %q", name, EngineChromium, EngineFirefox)
	}
}

// LaunchOptions configures the browser process to spawn. Most fields apply to
// both engines; the ones that do not say so.
type LaunchOptions struct {
	// Browser selects the engine: "chromium" (default) or "firefox".
	Browser string
	// Port for the browser's remote debugging protocol. 0 (the default) lets
	// the browser pick a free port, reported by Process.Endpoint.
	Port int
	// UserDataDir is the browser profile directory.
	// If empty, a unique temp directory is created per run and cleaned up on Close.
	UserDataDir string
	// DisableGPU disables GPU acceleration. Chromium only. Default: true.
	DisableGPU bool
	// Headless runs the browser without a visible window.
	Headless bool
	// ExecutablePath overrides the browser binary location.
	ExecutablePath string
	// Channel selects a system binary by name — for Chromium (chrome,
	// chrome-beta, chrome-dev, chromium, msedge) or Firefox (firefox,
	// firefox-esr, firefox-dev, firefox-nightly). Empty = platform defaults.
	// Set by `--channel` / MANUL_CHANNEL.
	Channel string
	// Args are extra command-line flags for the browser, after the engine's
	// own: `browser_args` / MANUL_BROWSER_ARGS. They are read and used to be
	// dropped, so the contract's --window-size example did nothing.
	Args []string
	// Locale is the language the browser asks pages for (Accept-Language,
	// navigator.language) and uses itself, as a BCP 47 tag: "en-US",
	// "uk-UA". Empty is DefaultLocale. Set by `locale` / MANUL_LOCALE /
	// `--locale`.
	Locale string
	// PlayAudio launches the browser with its sound on. The zero value, and
	// so every launch that does not ask, is muted: `mute_audio` (default
	// true) / MANUL_MUTE_AUDIO is its inverse.
	PlayAudio bool
}

// SetResponseTimeout sets how long a command to either browser may go
// unanswered, when its caller set no deadline, before it fails saying the
// browser did not answer: config response_timeout. See cdp.SetResponseTimeout.
func SetResponseTimeout(d time.Duration) {
	cdp.SetResponseTimeout(d)
	bidi.SetResponseTimeout(d)
}

// Unanswered reports whether err is a command the browser took and never
// answered (cdp.ErrNoAnswer, bidi.ErrNoAnswer). Looking again only waits
// again: a step that meets one stops.
func Unanswered(err error) bool {
	return err != nil && (errors.Is(err, cdp.ErrNoAnswer) || errors.Is(err, bidi.ErrNoAnswer) ||
		strings.Contains(err.Error(), cdp.ErrNoAnswer.Error()))
}

// DefaultLocale is the language both engines ask for unless told otherwise.
// Left to themselves they differ — headless Chrome asks for en-US, Firefox
// for the system's language — and the same hunt met YouTube in English on
// one and Ukrainian on the other.
const DefaultLocale = "en-US"

// acceptLanguages is the Accept-Language list for a locale: the tag, then its
// language alone, "uk-UA" → "uk-UA,uk".
func acceptLanguages(locale string) string {
	if i := strings.IndexAny(locale, "-_"); i > 0 {
		return locale + "," + locale[:i]
	}
	return locale
}

func localeOf(opts LaunchOptions) string {
	if l := strings.TrimSpace(opts.Locale); l != "" {
		return strings.ReplaceAll(l, "_", "-")
	}
	return DefaultLocale
}

// ChromeOptions is the former name of LaunchOptions, from when Chromium was
// the only engine. Retained so existing callers keep compiling.
type ChromeOptions = LaunchOptions

// DefaultLaunchOptions returns sensible defaults for automation.
// UserDataDir is left empty so the launcher creates a unique temp directory.
func DefaultLaunchOptions() LaunchOptions {
	return LaunchOptions{
		Browser:    EngineChromium,
		Port:       0,
		DisableGPU: true,
		Headless:   false,
	}
}

// DefaultChromeOptions is DefaultLaunchOptions under its former name.
func DefaultChromeOptions() LaunchOptions { return DefaultLaunchOptions() }

// Process is a browser the engine started and owns: an endpoint to drive it
// through, and the teardown that kills it. Both engines' processes satisfy it,
// which is what lets every caller launch one without knowing which it got.
type Process interface {
	// Endpoint is what Connect takes: a CDP HTTP endpoint for Chromium, a
	// WebDriver BiDi WebSocket URL for Firefox.
	Endpoint() string
	// Close kills the browser and removes the profile directory the launcher
	// created. It does not close individual pages.
	Close() error
}

// Launch starts the browser named by opts.Browser and blocks until it is
// reachable, or the context expires.
func Launch(ctx context.Context, opts LaunchOptions) (Process, error) {
	engine, err := NormalizeEngine(opts.Browser)
	if err != nil {
		return nil, err
	}
	if engine == EngineFirefox {
		return LaunchFirefox(ctx, opts)
	}
	return LaunchChrome(ctx, opts)
}

// Backend is a live connection to a browser: the Browser interface plus the
// tab-level operations the engine needs (picking a tab by URL, opening and
// reaping background tabs). Both protocol backends implement all of it.
type Backend interface {
	Browser

	// PageMatching attaches to the page whose URL contains urlSubstr
	// (case-insensitive); an empty substring means FirstPage.
	PageMatching(ctx context.Context, urlSubstr string) (Page, error)

	// PageByID attaches to the page with the id Tabbed.TabID gave, and fails
	// when that page is no longer open.
	PageByID(ctx context.Context, id string) (Page, error)

	// OpenTarget opens a background tab at url and returns it with the id
	// CloseTarget reaps it by.
	OpenTarget(ctx context.Context, url string) (Page, string, error)

	// CloseTarget closes a tab by the id OpenTarget returned.
	CloseTarget(ctx context.Context, targetID string) error

	// IsolatedPage opens a tab in a browser context of its own: cookies,
	// storage and cache that no other page shares. Its Close disposes of the
	// context with the tab. It is what makes each run of a hunt start clean.
	IsolatedPage(ctx context.Context) (Page, error)
}

// Connect returns the backend that speaks the protocol behind endpoint.
//
// The endpoint says which: a ws:// or wss:// URL is WebDriver BiDi, which is
// what Firefox has spoken since it removed CDP in 141, and everything else is
// a CDP HTTP endpoint. Callers therefore do not have to carry the engine name
// alongside the endpoint — Process.Endpoint already encodes it.
func Connect(endpoint string) Backend {
	e := strings.ToLower(strings.TrimSpace(endpoint))
	if strings.HasPrefix(e, "ws://") || strings.HasPrefix(e, "wss://") {
		return NewBiDiBrowser(endpoint)
	}
	return NewCDPBrowser(endpoint)
}
