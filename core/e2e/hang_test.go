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
	"time"
)

// A browser that stops answering fails the run, and says so. Found testing
// Freetter: with Chrome hung, manul run waited more than seven minutes and
// wrote nothing, with timeout 8000 in the config — that bounds the wait for
// an element, and no command to the browser was bounded at all. On the
// engine before the fix this run never ended, on either browser.
//
// The page (hang.html) runs forever after a click, as a hung tab does, and
// the step after it has to ask the page something. response_timeout is set
// low so the test does not wait the default 30 seconds.
func TestRun_ABrowserThatStopsAnsweringFailsTheRun(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	src, err := os.ReadFile(filepath.Join("testdata", "hang.hunt"))
	if err != nil {
		t.Fatal(err)
	}
	names, required := browsers()
	for _, browser := range names {
		t.Run(browser, func(t *testing.T) {
			dir := t.TempDir()
			hunt := filepath.Join(dir, "hang.hunt")
			if err := os.WriteFile(hunt, []byte(o.replace(string(src))), 0o644); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), huntTimeout)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary, "run", hunt, "--headless", "--browser", browser)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "MANUL_RESPONSE_TIMEOUT=3000")
			var out bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &out
			start := time.Now()
			err := cmd.Run()
			logs := out.String()
			if !required && (strings.Contains(logs, "chrome not found") || strings.Contains(logs, "firefox not found")) {
				t.Skipf("%s is not installed", browser)
			}
			if ctx.Err() != nil {
				t.Fatalf("the run did not end in %v with the browser not answering\n%s", huntTimeout, logs)
			}
			if err == nil {
				t.Fatalf("the run passed\n%s", logs)
			}
			if !strings.Contains(logs, "the browser did not answer") {
				t.Errorf("the run did not say the browser stopped answering\n%s", logs)
			}
			t.Logf("failed after %v", time.Since(start).Round(time.Second))
		})
	}
}
