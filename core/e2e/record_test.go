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

// manul record keeps recording after the page moves on. Its recorder was
// evaluated in the first document, once, so a link followed or a reload
// recorded nothing more. record.html follows a link to another site by
// itself, after the old recorder was in, and the page there fills a field.
func TestRecord_RecordsEveryDocumentThePageLoads(t *testing.T) {
	names, required := browsers()
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			o := &origins{done: make(chan struct{}, 1)}
			o.site = serve(t, o)
			o.cross = serve(t, o)
			o.xsite = strings.Replace(o.cross, "127.0.0.1", "localhost", 1)
			dir := t.TempDir()
			out := filepath.Join(dir, "recorded.hunt")
			ctx, cancel := context.WithTimeout(context.Background(), huntTimeout)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary, "record", o.site+"/record.html", "--output", out, "--headless", "--browser", name)
			cmd.Dir = dir
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			var logs bytes.Buffer
			cmd.Stdout, cmd.Stderr = &logs, &logs
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			exited := make(chan error, 1)
			go func() { exited <- cmd.Wait() }()
			// Enter stops the recording once the second page has filled its
			// field. It was pressed 8 s after the start, and on a busy
			// machine the browser had not got that far.
			filled := true
			select {
			case <-o.done:
				// The page's word comes to the test and what it did to
				// manul, each by its own way: the second may be later.
				time.Sleep(time.Second)
				_, _ = stdin.Write([]byte("\n"))
				err = <-exited
			case <-time.After(time.Minute):
				filled = false
				_, _ = stdin.Write([]byte("\n"))
				err = <-exited
			case err = <-exited:
				// It ended by itself: no such browser, or an error.
			}
			if !required && (strings.Contains(logs.String(), "chrome not found") || strings.Contains(logs.String(), "firefox not found")) {
				t.Skipf("%s is not installed", name)
			}
			if err != nil {
				t.Fatalf("record: %v\n%s", err, logs.String())
			}
			if !filled {
				t.Errorf("the second page did not fill its field in a minute\n%s", logs.String())
			}
			hunt, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"Click the 'Next page' link", "Fill 'Name' field with 'Ada'"} {
				if !strings.Contains(string(hunt), want) {
					t.Errorf("the recording has no %q\n%s", want, hunt)
				}
			}
		})
	}
}
