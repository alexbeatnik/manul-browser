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
	o := &origins{}
	o.site = serve(t, o)
	o.cross = serve(t, o)
	o.xsite = strings.Replace(o.cross, "127.0.0.1", "localhost", 1)
	names, required := browsers()
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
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
			// The first page moves on at 3 s and the second fills at 0.5 s
			// after it loads; Enter stops the recording well after both.
			time.Sleep(8 * time.Second)
			_, _ = stdin.Write([]byte("\n"))
			err = cmd.Wait()
			if !required && (strings.Contains(logs.String(), "chrome not found") || strings.Contains(logs.String(), "firefox not found")) {
				t.Skipf("%s is not installed", name)
			}
			if err != nil {
				t.Fatalf("record: %v\n%s", err, logs.String())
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
