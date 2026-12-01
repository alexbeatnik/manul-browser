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

// Every run of a hunt starts in a browser context of its own. The hunts of a
// run shared one tab and one profile: a cookie or localStorage one left was
// there for the next, with one worker on both browsers and with any number on
// Firefox, so a test passed or failed by the order it ran in.
func TestIsolation_EachHuntStartsClean(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	names, required := browsers()
	for _, browser := range names {
		for _, tc := range []struct {
			name      string
			args      []string
			wantClean bool
		}{
			{"one worker", nil, true},
			{"two workers", []string{"--workers", "2"}, true},
			{"shared on request", []string{"--isolate=false"}, false},
		} {
			t.Run(browser+"/"+tc.name, func(t *testing.T) {
				dir := t.TempDir()
				files := map[string]string{
					"a_leave.hunt": "@title: leave\nSTEP 1: Leave a cookie and storage behind\n" +
						"    NAVIGATE to " + o.site + "/state.html\n" +
						"    VERIFY that 'cookie: none, storage: none' is present\n" +
						"    CLICK the 'Remember me here' button\n" +
						"    VERIFY that 'remembered' is present\nDONE.\n",
					"b_find.hunt": "@title: find\nSTEP 1: What the next hunt finds\n" +
						"    NAVIGATE to " + o.site + "/state.html\n" +
						"    VERIFY that 'cookie: none, storage: none' is present\nDONE.\n",
				}
				for name, body := range files {
					if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				ctx, cancel := context.WithTimeout(context.Background(), huntTimeout)
				defer cancel()
				args := append([]string{"run", "a_leave.hunt", "b_find.hunt", "--headless", "--browser", browser}, tc.args...)
				cmd := exec.CommandContext(ctx, binary, args...)
				cmd.Dir = dir
				var out bytes.Buffer
				cmd.Stdout, cmd.Stderr = &out, &out
				err := cmd.Run()
				logs := out.String()
				if !required && (strings.Contains(logs, "chrome not found") || strings.Contains(logs, "firefox not found")) {
					t.Skipf("%s is not installed", browser)
				}
				if tc.wantClean && err != nil {
					t.Fatalf("the second hunt did not start clean: %v\n%s", err, logs)
				}
				if !tc.wantClean && (err == nil || !strings.Contains(logs, "cookie: kept, storage: kept")) {
					t.Fatalf("with --isolate=false the second hunt should find the first one's state: %v\n%s", err, logs)
				}
			})
		}
	}
}
