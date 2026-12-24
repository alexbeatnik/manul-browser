//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alexbeatnik/manul-browser/core/pkg/browser"
)

// launchOwnChrome starts a Chrome the test owns, for the engine to attach to.
func launchOwnChrome(t *testing.T) *browser.ChromeProcess {
	t.Helper()
	names, required := browsers()
	if !slices.Contains(names, "chromium") {
		t.Skip("attaching is tested on Chromium")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	chrome, err := browser.LaunchChrome(ctx, browser.LaunchOptions{Headless: true})
	if err != nil {
		if !required && strings.Contains(err.Error(), "not found") {
			t.Skipf("chrome is not installed: %v", err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = chrome.Close() })
	return chrome
}

// tabURLs lists the addresses of the Chrome's open tabs.
func tabURLs(t *testing.T, endpoint string) []string {
	t.Helper()
	resp, err := http.Get(endpoint + "/json/list")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var tabs []struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tabs); err != nil {
		t.Fatal(err)
	}
	var urls []string
	for _, tab := range tabs {
		urls = append(urls, tab.URL)
	}
	return urls
}

func runManul(t *testing.T, dir string, env []string, args ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), huntTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.String(), err
}

// manul run attaches where the configuration says: cdp_endpoint or
// MANUL_CDP_ENDPOINT, browser_mode or MANUL_BROWSER_MODE. Only --cdp was
// read; a configuration that said attach launched a browser of its own and
// drove that.
func TestRun_AttachesWhereTheConfigSays(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	chrome := launchOwnChrome(t)

	for name, setup := range map[string]struct {
		env    []string
		config string
	}{
		"env":    {env: []string{"MANUL_CDP_ENDPOINT=" + chrome.Endpoint()}},
		"config": {config: `{"browser_mode": "attach", "cdp_endpoint": "` + chrome.Endpoint() + `"}`},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if setup.config != "" {
				if err := os.WriteFile(filepath.Join(dir, "manul.config.json"), []byte(setup.config), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			page := o.site + "/state.html?attached=" + name
			hunt := "STEP 1: Go\n    NAVIGATE to " + page + "\n    VERIFY that 'cookie' is present\nDONE.\n"
			if err := os.WriteFile(filepath.Join(dir, "a.hunt"), []byte(hunt), 0o644); err != nil {
				t.Fatal(err)
			}
			logs, err := runManul(t, dir, setup.env, "run", "a.hunt", "--headless")
			if err != nil {
				t.Fatalf("run: %v\n%s", err, logs)
			}
			if strings.Contains(logs, "Launched chromium") || !slices.Contains(tabURLs(t, chrome.Endpoint()), page) {
				t.Errorf("the run did not drive the browser the %s named\n%s", name, logs)
			}
		})
	}
}

// The agent commands run with the configuration, as run does: the browser at
// cdp_endpoint when --cdp is not given, and its timeout. They ran with the
// defaults and on 127.0.0.1:9222, whatever it said.
func TestCLI_AgentCommandsReadTheConfig(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	chrome := launchOwnChrome(t)
	dir := t.TempDir()
	cfg := `{"cdp_endpoint": "` + chrome.Endpoint() + `", "timeout": 300}`
	if err := os.WriteFile(filepath.Join(dir, "manul.config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if logs, err := runManul(t, dir, nil, "run-step", "NAVIGATE to "+o.site+"/state.html"); err != nil {
		t.Fatalf("run-step without --cdp did not reach the configured browser: %v\n%s", err, logs)
	}
	start := time.Now()
	logs, err := runManul(t, dir, nil, "run-step", "CLICK the 'Nothing like this' button")
	if err == nil {
		t.Fatalf("a missing button was clicked\n%s", logs)
	}
	// timeout 300 ms: the default 5 s wait for the target is not paid.
	if waited := time.Since(start); waited > 4*time.Second {
		t.Errorf("run-step waited %v for a target the configuration gives 300 ms", waited)
	}
	// --timeout as run takes it, over the configuration: gryf's suite was
	// told the flag does not exist.
	start = time.Now()
	logs, err = runManul(t, dir, nil, "run-step", "CLICK the 'Nothing like this' button", "--timeout", "6s")
	if err == nil || strings.Contains(logs, "flag provided but not defined") {
		t.Fatalf("run-step --timeout: %v\n%s", err, logs)
	}
	if waited := time.Since(start); waited < 5*time.Second {
		t.Errorf("run-step --timeout 6s waited only %v", waited)
	}
}

// A flag set to false turns off what the configuration turned on. --headless
// and --explain were copied across only when true, so MANUL_EXPLAIN=true
// could not be turned off with --explain=false.
func TestRun_AFlagTurnsAConfiguredSettingOff(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	names, required := browsers()
	browserName := names[0]
	dir := t.TempDir()
	hunt := "STEP 1: Go\n    NAVIGATE to " + o.site + "/state.html\n    CLICK the 'Remember me here' button\nDONE.\n"
	if err := os.WriteFile(filepath.Join(dir, "a.hunt"), []byte(hunt), 0o644); err != nil {
		t.Fatal(err)
	}
	logs, err := runManul(t, dir, []string{"MANUL_EXPLAIN=true"}, "run", "a.hunt", "--headless", "--browser", browserName, "--explain=false")
	if !required && (strings.Contains(logs, "chrome not found") || strings.Contains(logs, "firefox not found")) {
		t.Skipf("%s is not installed", browserName)
	}
	if err != nil {
		t.Fatalf("run: %v\n%s", err, logs)
	}
	if strings.Contains(logs, "Breakdown:") {
		t.Errorf("--explain=false left explain on\n%s", logs)
	}
}

// The count of failed files counts the ones that did not parse on both sides.
// One file that did not parse and one that failed read "2/1".
func TestRun_CountsTheFilesThatDidNotParse(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	names, required := browsers()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"a_broken.hunt": "@import: Nothing from 'missing.hunt'\nSTEP 1: x\n    PRINT \"x\"\nDONE.\n",
		"b_fails.hunt":  "STEP 1: x\n    NAVIGATE to " + o.site + "/state.html\n    VERIFY that 'never on this page' is present\nDONE.\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	logs, err := runManul(t, dir, nil, "run", ".", "--headless", "--browser", names[0])
	if !required && (strings.Contains(logs, "chrome not found") || strings.Contains(logs, "firefox not found")) {
		t.Skipf("%s is not installed", names[0])
	}
	if err == nil || !strings.Contains(logs, "2/2 hunt file(s) failed") {
		t.Errorf("want 2/2 failed: %v\n%s", err, logs)
	}
}

// A run of several files that all passed ended with the last file's own
// result, and only a run with a failure counted the files.
func TestRun_SaysHowManyFilesPassed(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	names, required := browsers()
	dir := t.TempDir()
	for _, name := range []string{"a.hunt", "b.hunt"} {
		body := "STEP 1: x\n    NAVIGATE to " + o.site + "/state.html\nDONE.\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		args []string
		says bool
	}{
		{[]string{"."}, true},
		{[]string{".", "--workers", "2"}, true},
		{[]string{"a.hunt"}, false},
	} {
		logs, err := runManul(t, dir, nil, append(append([]string{"run"}, tc.args...), "--headless", "--browser", names[0])...)
		if !required && (strings.Contains(logs, "chrome not found") || strings.Contains(logs, "firefox not found")) {
			t.Skipf("%s is not installed", names[0])
		}
		if err != nil {
			t.Fatalf("run %v: %v\n%s", tc.args, err, logs)
		}
		if got := strings.Contains(logs, "hunt file(s) passed"); got != tc.says {
			t.Errorf("run %v says how many files passed: %v, want %v\n%s", tc.args, got, tc.says, logs)
		}
		if tc.says && !strings.HasSuffix(strings.TrimSpace(logs), "2/2 hunt file(s) passed") {
			t.Errorf("run %v does not end with the count\n%s", tc.args, logs)
		}
	}
}
