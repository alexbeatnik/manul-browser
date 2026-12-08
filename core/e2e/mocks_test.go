//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A MOCK ends with its hunt. Every hunt of a run gets a page of its own on
// the same tab; on Firefox the last one's intercept stayed on the tab, and a
// hunt that mocked an API made every hunt after it read the mock. The hunt
// runner runs one file per process, so this needs two files in one run.
func TestMocks_EndWithTheirHunt(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	names, required := browsers()
	for _, browser := range names {
		t.Run(browser, func(t *testing.T) {
			dir := t.TempDir()
			files := map[string]string{
				"lang.txt": "mocked",
				"a_mocked.hunt": "@title: mocked\nSTEP 1: The header answered from a file\n" +
					"    MOCK GET \"echo-lang\" with 'lang.txt'\n" +
					"    NAVIGATE to " + o.site + "/locale.html\n" +
					"    VERIFY that 'header: mocked' is present\nDONE.\n",
				"b_plain.hunt": "@title: plain\nSTEP 1: The next hunt asks the server\n" +
					"    NAVIGATE to " + o.site + "/locale.html\n" +
					"    VERIFY that 'header: en-US' is present\n" +
					"    VERIFY that 'header: mocked' is NOT present\nDONE.\n",
			}
			for name, body := range files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), huntTimeout)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary, "run", "a_mocked.hunt", "b_plain.hunt", "--headless", "--browser", browser)
			cmd.Dir = dir
			var stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stderr, &stderr
			err := cmd.Run()
			logs := stderr.String()
			if !required && (strings.Contains(logs, "chrome not found") || strings.Contains(logs, "firefox not found")) {
				t.Skipf("%s is not installed", browser)
			}
			if err != nil {
				t.Fatalf("run failed: %v\n%s", err, logs)
			}
		})
	}
}

// A MOCK still answers after a WAIT FOR RESPONSE. MOCK turns the browser's
// cache off, since a response served from it never becomes a request to
// intercept, and the wait turns the Network domain off when it is done. A
// review asked whether that turned the cache back on, so that the next
// request for a cached address got the real response. It does not, on
// Chromium or Firefox; this holds it so. The wait listens (the request starts
// 1.5 s after the click, past anything the click waits for).
func TestMock_StillAnswersAfterAWaitForResponse(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	names, required := browsers()
	for _, browser := range names {
		t.Run(browser, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "quote.txt"), []byte("mocked"), 0o644); err != nil {
				t.Fatal(err)
			}
			hunt := "STEP 1: A mock, a wait, the mock again\n" +
				"    NAVIGATE to " + o.site + "/mockcache.html\n" +
				"    CLICK the 'Load' button\n" +
				"    VERIFY that 'quote 1: real' is present\n" +
				"    MOCK GET \"/cached\" with 'quote.txt'\n" +
				"    CLICK the 'Load' button\n" +
				"    VERIFY that 'quote 2: mocked' is present\n" +
				"    CLICK the 'Ping later' button\n" +
				"    WAIT FOR RESPONSE \"/slow?ms=10\"\n" +
				"    CLICK the 'Load' button\n" +
				"    VERIFY that 'quote 3: mocked' is present\n" +
				"DONE.\n"
			if err := os.WriteFile(filepath.Join(dir, "mockcache.hunt"), []byte(hunt), 0o644); err != nil {
				t.Fatal(err)
			}
			logs, err := runManul(t, dir, nil, "run", "mockcache.hunt", "--headless", "--browser", browser)
			if !required && (strings.Contains(logs, "chrome not found") || strings.Contains(logs, "firefox not found")) {
				t.Skipf("%s is not installed", browser)
			}
			if err != nil {
				t.Fatalf("the mock did not answer after the wait: %v\n%s", err, logs)
			}
		})
	}
}
