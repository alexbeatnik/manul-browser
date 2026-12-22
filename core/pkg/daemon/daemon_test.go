package daemon

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexbeatnik/manul-browser/core/pkg/browser"
	"github.com/alexbeatnik/manul-browser/core/pkg/cdp"
	"github.com/alexbeatnik/manul-browser/core/pkg/config"
	"github.com/alexbeatnik/manul-browser/core/pkg/data"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/explain"
	"github.com/alexbeatnik/manul-browser/core/pkg/runtime"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

func TestParseSchedule(t *testing.T) {
	tests := []struct {
		expr    string
		wantErr bool
		iv      int
	}{
		{"every 5 minutes", false, 300},
		{"every 30 seconds", false, 30},
		{"every 2 hours", false, 7200},
		{"every minute", false, 60},
		{"every hour", false, 3600},
		{"every second", false, 1},
		{"every 1 second", false, 1},
		{"daily at 09:00", false, 0},
		{"daily at 23:59", false, 0},
		{"every monday", false, 0},
		{"every friday at 14:30", false, 0},
		{"every sunday at 00:00", false, 0},
		{"", true, 0},
		{"foo bar", true, 0},
		{"every", true, 0},
		{"daily at 25:00", true, 0},
		{"every foo at 12:00", true, 0},
	}
	for _, tt := range tests {
		s, err := ParseSchedule(tt.expr)
		if tt.wantErr {
			if err == nil {
				t.Fatalf("ParseSchedule(%q) expected error", tt.expr)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseSchedule(%q) unexpected error: %v", tt.expr, err)
		}
		if s.IntervalSeconds != tt.iv {
			t.Fatalf("ParseSchedule(%q) interval = %d, want %d", tt.expr, s.IntervalSeconds, tt.iv)
		}
	}
}

func TestParseSchedule_CaseInsensitive(t *testing.T) {
	cases := []string{
		"EVERY 5 MINUTES",
		"Every 5 Minutes",
		"every 5 MiNuTeS",
	}
	for _, c := range cases {
		s, err := ParseSchedule(c)
		if err != nil {
			t.Fatalf("ParseSchedule(%q) error: %v", c, err)
		}
		if s.IntervalSeconds != 300 {
			t.Fatalf("ParseSchedule(%q) = %d, want 300", c, s.IntervalSeconds)
		}
	}
}

func TestParseSchedule_DailyAt(t *testing.T) {
	s, err := ParseSchedule("daily at 14:30")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.DailyAt == nil {
		t.Fatal("expected DailyAt to be set")
	}
	if s.DailyAt.Hour() != 14 || s.DailyAt.Minute() != 30 {
		t.Fatalf("DailyAt = %02d:%02d, want 14:30", s.DailyAt.Hour(), s.DailyAt.Minute())
	}
}

func TestParseSchedule_Weekly(t *testing.T) {
	s, err := ParseSchedule("every tuesday at 10:15")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.WeeklyDay != int(time.Tuesday) {
		t.Fatalf("WeeklyDay = %d, want %d (tuesday)", s.WeeklyDay, int(time.Tuesday))
	}
	if s.WeeklyHour != 10 || s.WeeklyMinute != 15 {
		t.Fatalf("Weekly time = %02d:%02d, want 10:15", s.WeeklyHour, s.WeeklyMinute)
	}
}

func TestNextRunDelay_Interval(t *testing.T) {
	s := &Schedule{IntervalSeconds: 120}
	d := NextRunDelay(s)
	if d != 2*time.Minute {
		t.Fatalf("expected 2m, got %v", d)
	}
}

func TestNextRunDelay_DailyAt(t *testing.T) {
	now := time.Now()
	// Set target to 10 minutes from now (truncate to minute because DailyAt has 0 seconds)
	target := now.Truncate(time.Minute).Add(10 * time.Minute)
	s := &Schedule{DailyAt: &target}
	d := NextRunDelay(s)
	// Should be roughly 10 minutes (allow 2m tolerance for test execution time and clock skew)
	if d < 8*time.Minute || d > 12*time.Minute {
		t.Fatalf("expected ~10m, got %v", d)
	}
}

func TestNextRunDelay_DailyAtTomorrow(t *testing.T) {
	now := time.Now()
	// Set target to 10 minutes ago (should be tomorrow)
	target := now.Truncate(time.Minute).Add(-10 * time.Minute)
	s := &Schedule{DailyAt: &target}
	d := NextRunDelay(s)
	// Should be roughly 23h50m
	if d < 23*time.Hour+30*time.Minute {
		t.Fatalf("expected ~23h50m, got %v", d)
	}
}

func TestNextRunDelay_Weekly(t *testing.T) {
	now := time.Now()
	// Same day, 1 minute from now
	s := &Schedule{WeeklyDay: int(now.Weekday()), WeeklyHour: now.Hour(), WeeklyMinute: now.Minute() + 1}
	d := NextRunDelay(s)
	if d < 0 || d > 2*time.Minute {
		t.Fatalf("expected ~1m, got %v", d)
	}
}

func TestCollectScheduledHunts(t *testing.T) {
	dir := t.TempDir()
	content := `@context: test
@schedule: every 1 minute

STEP 1:
    NAVIGATE to https://example.com

DONE.
`
	_ = os.WriteFile(filepath.Join(dir, "test.hunt"), []byte(content), 0644)
	_ = os.WriteFile(filepath.Join(dir, "no_schedule.hunt"), []byte("STEP 1:\n    WAIT 1\nDONE.\n"), 0644)

	hunts, err := CollectScheduledHunts(dir)
	if err != nil {
		t.Fatalf("CollectScheduledHunts error: %v", err)
	}
	if len(hunts) != 1 {
		t.Fatalf("expected 1 scheduled hunt, got %d", len(hunts))
	}
	if hunts[0].Schedule.IntervalSeconds != 60 {
		t.Fatalf("expected 60s interval, got %d", hunts[0].Schedule.IntervalSeconds)
	}
}

func TestCollectScheduledHunts_Subdirectories(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	_ = os.MkdirAll(sub, 0755)

	_ = os.WriteFile(filepath.Join(dir, "root.hunt"), []byte("@schedule: every 5 minutes\nSTEP 1:\n    WAIT 1\nDONE.\n"), 0644)
	_ = os.WriteFile(filepath.Join(sub, "nested.hunt"), []byte("@schedule: every 10 minutes\nSTEP 1:\n    WAIT 1\nDONE.\n"), 0644)

	hunts, err := CollectScheduledHunts(dir)
	if err != nil {
		t.Fatalf("CollectScheduledHunts error: %v", err)
	}
	if len(hunts) != 2 {
		t.Fatalf("expected 2 scheduled hunts, got %d", len(hunts))
	}
	// Verify paths include subdirectories. The separator has to come from
	// filepath: the walk produces sub\nested.hunt on Windows, and a literal
	// "sub/nested.hunt" here fails there while the code under test is correct.
	nested := filepath.Join("sub", "nested.hunt")
	foundNested := false
	for _, h := range hunts {
		if strings.Contains(h.Path, nested) {
			foundNested = true
		}
	}
	if !foundNested {
		t.Fatal("expected to find nested hunt in subdirectory")
	}
}

func TestCollectScheduledHunts_InvalidSchedule(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "bad.hunt"), []byte("@schedule: invalid schedule\nSTEP 1:\n    WAIT 1\nDONE.\n"), 0644)

	hunts, err := CollectScheduledHunts(dir)
	if err != nil {
		t.Fatalf("CollectScheduledHunts error: %v", err)
	}
	if len(hunts) != 0 {
		t.Fatalf("expected 0 scheduled hunts (invalid schedule skipped), got %d", len(hunts))
	}
}

func TestCollectScheduledHunts_EmptyDir(t *testing.T) {
	dir := t.TempDir()
	hunts, err := CollectScheduledHunts(dir)
	if err != nil {
		t.Fatalf("CollectScheduledHunts error: %v", err)
	}
	if len(hunts) != 0 {
		t.Fatalf("expected 0 scheduled hunts in empty dir, got %d", len(hunts))
	}
}

func TestCollectScheduledHunts_ParseError(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "broken.hunt"), []byte("this is not valid hunt syntax!!!\n"), 0644)

	hunts, err := CollectScheduledHunts(dir)
	if err != nil {
		t.Fatalf("CollectScheduledHunts error: %v", err)
	}
	if len(hunts) != 0 {
		t.Fatalf("expected 0 scheduled hunts (parse error skipped), got %d", len(hunts))
	}
}

// The day a schedule names and the day it fires on have to be the same day.
// They were numbered from different ends of the week.
func TestWeeklySchedule_FiresOnTheDayItNames(t *testing.T) {
	names := []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}
	for _, name := range names {
		s, err := ParseSchedule("every " + name + " at 09:30")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		// NextRunDelay measures from its own reading of the clock. Adding the
		// delay to a reading taken before it lands a few nanoseconds short of
		// the minute wherever the clock is fine enough to tell the two apart —
		// Linux, not Windows — so read afterwards, and round the remainder off.
		delay := NextRunDelay(s)
		next := time.Now().Add(delay).Round(time.Second)
		if got := strings.ToLower(next.Weekday().String()); got != name {
			t.Errorf("every %s fires on %s", name, got)
		}
		if next.Hour() != 9 || next.Minute() != 30 {
			t.Errorf("every %s at 09:30 fires at %02d:%02d", name, next.Hour(), next.Minute())
		}
	}
}

func TestCollectScheduledHunts_ExpandsImports(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "auth.hunt"), []byte("STEP 1: Login\n    PRINT 'in login'\n"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "nightly.hunt"),
		[]byte("@schedule: every 1 hour\n@import: Login from 'auth.hunt'\nUSE Login\n"), 0644)

	hunts, err := CollectScheduledHunts(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(hunts) != 1 {
		t.Fatalf("want 1 scheduled hunt, got %d", len(hunts))
	}
	cmds := hunts[0].Hunt.Commands
	if len(cmds) != 1 || cmds[0].Type != dsl.CmdPrint {
		t.Errorf("USE was not expanded: %+v", cmds)
	}
}

// A scheduled hunt is pointed at staging the way `manul run` is: --var and
// MANUL_VAR_* replace its own @var. The daemon parsed hunts without them.
func TestCollectScheduledHuntsWithVars_TheRunsValueReplacesTheDefault(t *testing.T) {
	dir := t.TempDir()
	src := "@schedule: every 5 minutes\n@var: {site} = http://localhost:8000\nSTEP 1: Look\n    NAVIGATE to {site}/health\nDONE.\n"
	if err := os.WriteFile(filepath.Join(dir, "health.hunt"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	hunts, err := CollectScheduledHuntsWithVars(dir, map[string]string{"site": "https://staging.example.com"})
	if err != nil || len(hunts) != 1 {
		t.Fatalf("hunts = %v, err = %v", hunts, err)
	}
	if got := hunts[0].Hunt.Commands[0].URL; got != "https://staging.example.com/health" {
		t.Errorf("NAVIGATE to %q, want the run's site", got)
	}
	plain, _ := CollectScheduledHunts(dir)
	if got := plain[0].Hunt.Commands[0].URL; got != "http://localhost:8000/health" {
		t.Errorf("without --var: NAVIGATE to %q, want the default", got)
	}
}

// A weekly time is checked as a daily one is. "every monday at 25:99" was
// accepted, and the run was scheduled at whatever time.Date made of it.
func TestParseSchedule_WeeklyRefusesATimeThatDoesNotExist(t *testing.T) {
	for _, expr := range []string{"every monday at 25:00", "every friday at 10:60", "every sunday at 99:99"} {
		if _, err := ParseSchedule(expr); err == nil {
			t.Errorf("%q was accepted", expr)
		}
	}
	if _, err := ParseSchedule("every monday at 23:59"); err != nil {
		t.Errorf("23:59: %v", err)
	}
}

// An interval of nothing is no schedule. "every 0 minutes" was taken, and
// with no interval the hunt fell through to the weekly rule: every Sunday at
// midnight.
func TestParseSchedule_RefusesAnIntervalOfZero(t *testing.T) {
	for _, expr := range []string{"every 0 minutes", "every 0 seconds", "every 00 hours"} {
		if s, err := ParseSchedule(expr); err == nil {
			t.Errorf("%q was accepted: %+v", expr, s)
		}
	}
	if s, err := ParseSchedule("every 1 minute"); err != nil || s.IntervalSeconds != 60 {
		t.Errorf("every 1 minute: %+v, %v", s, err)
	}
}

// A scheduled run launches the browser the configuration describes, as run
// does. channel, executable_path and browser_args were left out, so the
// daemon started the default Chrome with none of the flags it was given.
func TestDaemonLaunchOptions_TakeTheWholeBrowserConfig(t *testing.T) {
	cfg := config.Default()
	channel, exe := "chrome-beta", "/opt/chrome/chrome"
	cfg.Channel, cfg.ExecutablePath = &channel, &exe
	cfg.BrowserArgs = []string{"--disable-gpu"}
	cfg.Browser, cfg.Headless, cfg.Locale, cfg.MuteAudio = "chromium", true, "uk-UA", false
	opts := daemonLaunchOptions(cfg)
	if opts.Channel != channel || opts.ExecutablePath != exe || len(opts.Args) != 1 || opts.Args[0] != "--disable-gpu" {
		t.Errorf("channel %q, executable %q, args %v", opts.Channel, opts.ExecutablePath, opts.Args)
	}
	if opts.Browser != "chromium" || !opts.Headless || opts.Locale != "uk-UA" || !opts.PlayAudio {
		t.Errorf("browser %q, headless %v, locale %q, play audio %v", opts.Browser, opts.Headless, opts.Locale, opts.PlayAudio)
	}
}

// A scheduled hunt that does not parse is named on stderr, as one with a bad
// @schedule is. It disappeared from the schedule without a word.
func TestCollectScheduledHunts_AHuntThatDoesNotParseIsNamed(t *testing.T) {
	dir := t.TempDir()
	// A line longer than the reader takes is one way a hunt fails to parse.
	long := "PRINT '" + strings.Repeat("x", 70*1024) + "'\n"
	_ = os.WriteFile(filepath.Join(dir, "nightly.hunt"), []byte("@schedule: every 5 minutes\nSTEP 1:\n    "+long), 0644)

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = w
	hunts, collectErr := CollectScheduledHunts(dir)
	os.Stderr = stderr
	_ = w.Close()
	said, _ := io.ReadAll(r)

	if collectErr != nil || len(hunts) != 0 {
		t.Fatalf("got %d hunts, %v", len(hunts), collectErr)
	}
	if !strings.Contains(string(said), "nightly.hunt") {
		t.Errorf("stderr does not name the hunt: %q", said)
	}
}

func rowsHunt(t *testing.T, src string) *dsl.Hunt {
	t.Helper()
	h, err := dsl.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	h.SourcePath = "nightly.hunt"
	return h
}

// A scheduled hunt that fails is run again as many times as retries says, as
// `manul run` does. The daemon ran it once whatever retries said.
func TestRunRows_RetriesAFailedRow(t *testing.T) {
	cfg := config.Default()
	cfg.Isolate = false
	cfg.Retries = 2
	var got []*explain.HuntResult
	err := runRows(context.Background(), rowsHunt(t, "FROBNICATE the page\n"), []data.Row{nil}, cfg,
		utils.NewLoggerTo(io.Discard, nil), &runtime.MockPage{}, nil, func(r *explain.HuntResult) { got = append(got, r) })
	if err == nil {
		t.Fatal("the hunt passed")
	}
	if len(got) != 1 || got[0].Attempts != 3 {
		t.Fatalf("recorded %d result(s), attempts %v", len(got), got)
	}
}

// unansweredPage is a page whose browser has stopped answering.
type unansweredPage struct{ *runtime.MockPage }

func (unansweredPage) Navigate(context.Context, string) error {
	return fmt.Errorf("navigate: %w", cdp.ErrNoAnswer)
}

// A browser that does not answer ends the run: the rows after it are not
// run on it. Each one waited out the browser in turn.
func TestRunRows_ABrowserThatDoesNotAnswerEndsTheRun(t *testing.T) {
	rows := []data.Row{{"n": "1"}, {"n": "2"}, {"n": "3"}}
	cfg := config.Default()
	cfg.Isolate = false
	var got []*explain.HuntResult
	err := runRows(context.Background(), rowsHunt(t, "NAVIGATE to http://x.test/\n"), rows, cfg,
		utils.NewLoggerTo(io.Discard, nil), unansweredPage{&runtime.MockPage{}}, nil, func(r *explain.HuntResult) { got = append(got, r) })
	if !browser.Unanswered(err) {
		t.Fatalf("got %v", err)
	}
	if len(got) != 1 {
		t.Errorf("%d rows ran on a browser that does not answer", len(got))
	}
}

// A day is not 24 hours when the clocks change: "daily at 09:00" ran an hour
// off on that day.
func TestNextRunDelay_KeepsTheHourWhenTheClocksChange(t *testing.T) {
	kyiv, err := time.LoadLocation("Europe/Kyiv")
	if err != nil {
		t.Skip(err)
	}
	// The clocks went forward in the night to Sunday, 29 March 2026.
	now := time.Date(2026, 3, 28, 10, 0, 0, 0, kyiv)
	for _, expr := range []string{"daily at 09:00", "every sunday at 09:00"} {
		s, err := ParseSchedule(expr)
		if err != nil {
			t.Fatal(err)
		}
		next := now.Add(nextRunDelay(s, now))
		if want := time.Date(2026, 3, 29, 9, 0, 0, 0, kyiv); !next.Equal(want) {
			t.Errorf("%s: next run %s, want %s", expr, next, want)
		}
	}
}
