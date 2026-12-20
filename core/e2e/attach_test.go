//go:build e2e

package e2e

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// openTab opens a tab at address in the Chrome at endpoint, as another
// program, or the app itself, does. Chrome lists the newest tab first.
func openTab(t *testing.T, endpoint, address string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, endpoint+"/json/new?"+url.QueryEscape(address), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
}

// The hunts of an attached run stay on the page the run began on. Each took
// the first page the browser lists, so when an Electron app opened a second
// view, listed before its window, the hunts after that ran in the view: the
// NAVIGATE passed there and nothing it named was on the page (found testing
// Krok, which took it for the engine reconnecting to another page).
func TestRun_AnAttachedRunStaysOnThePageItBeganOn(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	chrome := launchOwnChrome(t)
	dir := t.TempDir()
	for name, body := range map[string]string{
		// The page opens a tab of its own, which the browser lists first.
		"a_opens.hunt": "STEP 1: A second page\n    NAVIGATE to " + o.site + "/second_page.html\n" +
			"    CLICK the 'Open another page' button\n    VERIFY that 'another page' is present\nDONE.\n",
		"b_stays.hunt": "STEP 1: The next hunt\n    VERIFY that 'the page the run began on' is present\nDONE.\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	logs, err := runManul(t, dir, nil, "run", "a_opens.hunt", "b_stays.hunt", "--cdp", chrome.Endpoint(), "--screenshot", "none")
	if err != nil {
		t.Fatalf("run: %v\n%s", err, logs)
	}
	// The log says which page each hunt ran on.
	if !strings.Contains(logs, "Page: "+o.site+"/second_page.html (") {
		t.Errorf("the log does not name the page the second hunt ran on\n%s", logs)
	}
}

// A retry after the page was lost opens the page again. It ran on the same
// closed page, and every step of every retry failed on it.
func TestRun_ARetryAfterALostPageOpensItAgain(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	chrome := launchOwnChrome(t)
	openTab(t, chrome.Endpoint(), o.site+"/one_shot.html?1")
	openTab(t, chrome.Endpoint(), o.site+"/one_shot.html?2")
	dir := t.TempDir()
	hunt := "STEP 1: The tab closes on the first press\n    CLICK the 'Go' button\n    VERIFY that 'went' is present\nDONE.\n"
	if err := os.WriteFile(filepath.Join(dir, "a.hunt"), []byte(hunt), 0o644); err != nil {
		t.Fatal(err)
	}
	logs, err := runManul(t, dir, []string{"MANUL_VERIFY_MAX_RETRIES=2"}, "run", "a.hunt",
		"--cdp", chrome.Endpoint(), "--target", "url=one_shot.html", "--retries", "1", "--screenshot", "none")
	if err != nil {
		t.Fatalf("run: %v\n%s", err, logs)
	}
	if !strings.Contains(logs, "RETRY 1/1") {
		t.Errorf("the first attempt did not lose its page\n%s", logs)
	}
}

// A NAVIGATE the browser cancels because the page goes somewhere else by
// itself is not one that went nowhere: the page it goes to is waited for.
// Chromium answers net::ERR_ABORTED to both; nav_nothing.hunt is the other.
func TestRun_ANavigationAnotherOneReplacedIsWaitedFor(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	chrome := launchOwnChrome(t)
	dir := t.TempDir()
	hunt := "STEP 1: The page leaves by itself\n    NAVIGATE to " + o.site + "/nav_replaced.html\n" +
		"    CLICK the 'Leave soon' button\n    NAVIGATE to " + o.site + "/nothing?ms=1500\n" +
		"    VERIFY that 'another page' is present\nDONE.\n"
	if err := os.WriteFile(filepath.Join(dir, "a.hunt"), []byte(hunt), 0o644); err != nil {
		t.Fatal(err)
	}
	if logs, err := runManul(t, dir, nil, "run", "a.hunt", "--cdp", chrome.Endpoint(), "--screenshot", "none"); err != nil {
		t.Fatalf("run: %v\n%s", err, logs)
	}
}

// SWITCH TO TAB goes to a page the hunt did not open, in a browser the run
// attached to: an Electron app's embedded view is one. Krok's hunts filled the
// shop inside the app from the window around it and could neither read the
// shop nor take its picture.
func TestRun_AnAttachedRunSwitchesToAnotherPage(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	chrome := launchOwnChrome(t)
	openTab(t, chrome.Endpoint(), o.site+"/text.html")
	openTab(t, chrome.Endpoint(), o.site+"/second_page.html")
	dir := t.TempDir()
	hunt := "STEP 1: There and back\n" +
		"    VERIFY that 'the page the run began on' is present\n" +
		"    SWITCH TO TAB 'Text'\n" +
		"    VERIFY that 'another page' is present\n" +
		"    SCREENSHOT 'inner'\n" +
		"    SWITCH TO TAB 'Second page'\n" +
		"    VERIFY that 'the page the run began on' is present\nDONE.\n"
	if err := os.WriteFile(filepath.Join(dir, "a.hunt"), []byte(hunt), 0o644); err != nil {
		t.Fatal(err)
	}
	logs, err := runManul(t, dir, nil, "run", "a.hunt", "--cdp", chrome.Endpoint(), "--target", "url=second_page.html")
	if err != nil {
		t.Fatalf("run: %v\n%s", err, logs)
	}
	if _, err := os.Stat(filepath.Join(dir, "screenshots", "inner.png")); err != nil {
		t.Errorf("no picture of the other page: %v", err)
	}
	// The hunt let go of the page; it did not close it.
	if urls := strings.Join(tabURLs(t, chrome.Endpoint()), " "); !strings.Contains(urls, "/text.html") {
		t.Errorf("the other page is gone: %s", urls)
	}
}

// The same on both browsers, without attaching: hunts that share one browser
// context (--isolate=false) reach a tab an earlier one left open, and a hunt
// in a context of its own does not see the tab the browser started with.
func TestRun_SwitchToTabStaysInTheHuntsOwnContext(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	names, required := browsers()
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for file, body := range map[string]string{
				"a_opens.hunt": "STEP 1: A second page\n    NAVIGATE to " + o.site + "/second_page.html\n" +
					"    CLICK the 'Open another page' button\n    VERIFY that 'another page' is present\nDONE.\n",
				"b_goes.hunt": "STEP 1: The next hunt\n    VERIFY that 'the page the run began on' is present\n" +
					"    SWITCH TO TAB 'Text'\n    VERIFY that 'another page' is present\nDONE.\n",
				"c_alone.hunt": "STEP 1: Nobody else's\n    NAVIGATE to " + o.site + "/second_page.html\n" +
					"    SWITCH TO TAB 'about:blank'\nDONE.\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			logs, err := runManul(t, dir, nil, "run", "a_opens.hunt", "b_goes.hunt",
				"--isolate=false", "--headless", "--browser", name, "--screenshot", "none")
			if !required && (strings.Contains(logs, "chrome not found") || strings.Contains(logs, "firefox not found")) {
				t.Skipf("%s is not installed", name)
			}
			if err != nil {
				t.Fatalf("run: %v\n%s", err, logs)
			}
			logs, err = runManul(t, dir, nil, "run", "c_alone.hunt", "--headless", "--browser", name, "--screenshot", "none")
			if err == nil || !strings.Contains(logs, `no open tab has "about:blank"`) {
				t.Errorf("a hunt in a context of its own reached the browser's own tab\n%s", logs)
			}
		})
	}
}
