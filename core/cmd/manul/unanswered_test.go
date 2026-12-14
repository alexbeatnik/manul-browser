package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexbeatnik/manul-browser/core/pkg/cdp"
	"github.com/alexbeatnik/manul-browser/core/pkg/config"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

// fakeChromeEnv makes this test binary a browser that starts and then never
// answers: it reports its port as Chrome does and answers /json, which is
// what a launch waits for, and takes /json/version and never answers it.
// The value is a file each launch adds a line to.
const fakeChromeEnv = "MANUL_TEST_FAKE_CHROME"

func fakeChrome(log string, args []string) int {
	profile := ""
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, "--user-data-dir="); ok {
			profile = v
		}
	}
	f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return 1
	}
	_, _ = f.WriteString("launched\n")
	_ = f.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 1
	}
	port := ln.Addr().(*net.TCPAddr).Port
	active := fmt.Sprintf("%d\n/devtools/browser/fake\n", port)
	if err := os.WriteFile(filepath.Join(profile, "DevToolsActivePort"), []byte(active), 0o644); err != nil {
		return 1
	}
	_ = http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/json" {
			_, _ = w.Write([]byte("[]"))
			return
		}
		select {} // never answers
	}))
	return 0
}

// A browser the run launched that never answers is launched again, and when
// that one does not answer either the run ends: what is left is not run, and
// none of it is a failure. It was waited for for ever — a Chrome that never
// answered /json/version held a run for two and a half hours, and Ctrl+C
// then reported "30/30 hunt file(s) failed" for hunts that never started.
func TestRunSequential_ABrowserThatNeverAnswersIsLaunchedAgainThenNotRun(t *testing.T) {
	defer cdp.SetResponseTimeout(cdp.ResponseTimeout())
	cdp.SetResponseTimeout(300 * time.Millisecond)

	log := filepath.Join(t.TempDir(), "launches")
	t.Setenv(fakeChromeEnv, log)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.ExecutablePath = &exe
	cfg.Headless = true
	cfg.Isolate = true

	var hunts []*dsl.Hunt
	for _, name := range []string{"one.hunt", "two.hunt", "three.hunt"} {
		hunt, err := dsl.Parse(strings.NewReader("STEP 1: x\n    PRINT \"x\"\nDONE.\n"))
		if err != nil {
			t.Fatal(err)
		}
		hunt.SourcePath = name
		hunts = append(hunts, hunt)
	}

	// Cancelled, not given a deadline: a run's context has none, and a call
	// whose context has one waits for that instead of the response timeout.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(time.Minute, cancel)
	started := time.Now()
	failed, notRun := runSequential(ctx, cfg, hunts, outputOpts{}, "", "", "", utils.NewLoggerTo(io.Discard, nil), nil)
	if ctx.Err() != nil {
		t.Fatalf("still running after %s", time.Since(started))
	}
	if failed != 0 || notRun != 3 {
		t.Errorf("failed = %d, not run = %d, want 0 and 3", failed, notRun)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if launches := strings.Count(string(data), "launched"); launches != 2 {
		t.Errorf("the browser was launched %d time(s), want 2: once, and once again", launches)
	}
}
