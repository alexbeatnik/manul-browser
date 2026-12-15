package browser

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// Describe says which browser p is, where it answers and which profile it
// runs on, for the line a run logs when it has launched one. It said
// "Launched chromium (…, profile )": the engine's name for whatever Chrome
// was found, and nothing at all for the temporary profile the launch made.
func Describe(p Process) string {
	var cmd *exec.Cmd
	profile, temporary := "", false
	switch p := p.(type) {
	case *ChromeProcess:
		cmd, profile, temporary = p.cmd, p.userDataDir, p.ownsDataDir
	case *FirefoxProcess:
		cmd, profile, temporary = p.cmd, p.profileDir, p.ownsProfile
	default:
		return p.Endpoint()
	}
	name := "browser"
	if cmd != nil {
		name = browserName(cmd.Path)
	}
	switch {
	case profile == "":
		return fmt.Sprintf("%s (%s)", name, p.Endpoint())
	case temporary:
		return fmt.Sprintf("%s (%s, temporary profile %s)", name, p.Endpoint(), profile)
	default:
		return fmt.Sprintf("%s (%s, profile %s)", name, p.Endpoint(), profile)
	}
}

// browserName is the name a person knows the browser at path by. A macOS
// app's binary already carries it ("Google Chrome", "Microsoft Edge"); the
// commands on Linux and Windows are named for it.
func browserName(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if base != strings.ToLower(base) {
		return base
	}
	switch {
	case strings.Contains(base, "edge"):
		return "Microsoft Edge"
	case strings.Contains(base, "chromium"):
		return "Chromium"
	case strings.Contains(base, "chrome"):
		return "Google Chrome"
	case strings.Contains(base, "firefox"):
		return "Firefox"
	}
	return base
}
