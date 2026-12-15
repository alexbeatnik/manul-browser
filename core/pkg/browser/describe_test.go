package browser

import (
	"os/exec"
	"strings"
	"testing"
)

// The launch line names the browser that was found and the profile it runs
// on. It said "Launched chromium (…, profile )" for Google Chrome on a
// temporary profile.
func TestDescribe_NamesTheBrowserAndItsProfile(t *testing.T) {
	for path, want := range map[string]string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome":   "Google Chrome",
		"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge": "Microsoft Edge",
		"/usr/bin/google-chrome-stable":                                  "Google Chrome",
		"/usr/bin/chromium-browser":                                      "Chromium",
		`C:\Program Files\Google\Chrome\Application\chrome.exe`:          "Google Chrome",
		"/usr/bin/microsoft-edge":                                        "Microsoft Edge",
		"/usr/bin/firefox":                                               "Firefox",
		"/opt/brave/brave":                                               "brave",
	} {
		if got := browserName(strings.ReplaceAll(path, `\`, "/")); got != want {
			t.Errorf("browserName(%q) = %q, want %q", path, got, want)
		}
	}

	temp := &ChromeProcess{
		cmd:         &exec.Cmd{Path: "/usr/bin/google-chrome-stable"},
		port:        64370,
		userDataDir: "/tmp/manul-chrome-1",
		ownsDataDir: true,
	}
	if got, want := Describe(temp), "Google Chrome (http://127.0.0.1:64370, temporary profile /tmp/manul-chrome-1)"; got != want {
		t.Errorf("Describe = %q, want %q", got, want)
	}
	given := &FirefoxProcess{
		cmd:        &exec.Cmd{Path: "/usr/bin/firefox"},
		wsURL:      "ws://127.0.0.1:9333/session",
		profileDir: "/home/me/profile",
	}
	if got, want := Describe(given), "Firefox (ws://127.0.0.1:9333/session, profile /home/me/profile)"; got != want {
		t.Errorf("Describe = %q, want %q", got, want)
	}
}
