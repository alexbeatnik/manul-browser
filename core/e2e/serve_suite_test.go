//go:build e2e

package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// run-suite in a session the engine launched gives each hunt a browser
// context of its own, as `manul run` does. The suite's hunts shared the
// session's tab, and a cookie or localStorage one left was there for the next.
func TestServe_RunSuiteStartsEachHuntClean(t *testing.T) {
	o := &origins{}
	o.site = serve(t, o)
	names, required := browsers()
	for _, browser := range names {
		t.Run(browser, func(t *testing.T) {
			dir := t.TempDir()
			leave := filepath.Join(dir, "a_leave.hunt")
			find := filepath.Join(dir, "b_find.hunt")
			for path, body := range map[string]string{
				leave: "@title: leave\nSTEP 1: Leave a cookie and storage behind\n" +
					"    NAVIGATE to " + o.site + "/state.html\n" +
					"    CLICK the 'Remember me here' button\n" +
					"    VERIFY that 'remembered' is present\nDONE.\n",
				find: "@title: find\nSTEP 1: What the next hunt finds\n" +
					"    NAVIGATE to " + o.site + "/state.html\n" +
					"    VERIFY that 'cookie: none, storage: none' is present\nDONE.\n",
			} {
				if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			ctx, cancel := context.WithTimeout(context.Background(), huntTimeout)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary, "serve", "--stdio")
			cmd.Dir = dir
			stdin, _ := cmd.StdinPipe()
			stdout, _ := cmd.StdoutPipe()
			var stderr strings.Builder
			cmd.Stderr = &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = stdin.Close(); _ = cmd.Wait() }()
			lines := bufio.NewScanner(stdout)
			lines.Buffer(make([]byte, 1<<20), 1<<24)
			call := func(id int, command string, args any) json.RawMessage {
				msg, _ := json.Marshal(map[string]any{"id": id, "cmd": command, "args": args})
				fmt.Fprintln(stdin, string(msg))
				for lines.Scan() {
					var reply struct {
						ID     *int            `json:"id"`
						OK     bool            `json:"ok"`
						Result json.RawMessage `json:"result"`
						Error  json.RawMessage `json:"error"`
					}
					if json.Unmarshal(lines.Bytes(), &reply) != nil || reply.ID == nil || *reply.ID != id {
						continue
					}
					if !reply.OK {
						if !required && (strings.Contains(string(reply.Error), "chrome not found") || strings.Contains(string(reply.Error), "firefox not found")) {
							t.Skipf("%s is not installed", browser)
						}
						t.Fatalf("%s: %s\n%s", command, reply.Error, stderr.String())
					}
					return reply.Result
				}
				t.Fatalf("%s: no reply\n%s", command, stderr.String())
				return nil
			}
			call(1, "open", map[string]any{"browser": browser, "headless": true})
			var suite struct {
				OK    bool `json:"ok"`
				Hunts []struct {
					Path  string `json:"path"`
					OK    bool   `json:"ok"`
					Error string `json:"error"`
				} `json:"hunts"`
			}
			if err := json.Unmarshal(call(2, "run-suite", map[string]any{"paths": []string{leave, find}}), &suite); err != nil {
				t.Fatal(err)
			}
			if !suite.OK || len(suite.Hunts) != 2 || !suite.Hunts[1].OK {
				t.Fatalf("the second hunt of the suite did not start clean: %+v\n%s", suite, stderr.String())
			}
		})
	}
}
