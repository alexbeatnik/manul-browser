// Package daemon implements the `manul daemon <directory>` subcommand.
//
// It monitors a directory for .hunt files with @schedule: directives and
// runs them on their specified cadence.
package daemon

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/alexbeatnik/manul-browser/core/pkg/browser"
	"github.com/alexbeatnik/manul-browser/core/pkg/config"
	"github.com/alexbeatnik/manul-browser/core/pkg/data"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/explain"
	"github.com/alexbeatnik/manul-browser/core/pkg/report"
	"github.com/alexbeatnik/manul-browser/core/pkg/runtime"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

// weekdays maps a day name to its time.Weekday number (Sunday = 0), which is
// what NextRunDelay compares it against. Numbered from Monday instead, every
// weekly schedule fired a day early: "every monday" ran on Sunday.
var weekdays = map[string]int{
	"sunday": int(time.Sunday), "monday": int(time.Monday), "tuesday": int(time.Tuesday),
	"wednesday": int(time.Wednesday), "thursday": int(time.Thursday),
	"friday": int(time.Friday), "saturday": int(time.Saturday),
}

// Schedule is a parsed @schedule expression.
type Schedule struct {
	Raw             string
	IntervalSeconds int
	DailyAt         *time.Time
	WeeklyDay       int
	WeeklyHour      int
	WeeklyMinute    int
}

// ParseSchedule converts expressions like "every 5 minutes" into a Schedule.
func ParseSchedule(expr string) (*Schedule, error) {
	s := strings.ToLower(strings.TrimSpace(expr))
	if s == "" {
		return nil, fmt.Errorf("empty schedule expression")
	}

	// every N minutes/seconds/hours
	reEveryN := regexp.MustCompile(`^every\s+(\d+)\s+(second|seconds|minute|minutes|hour|hours)$`)
	if m := reEveryN.FindStringSubmatch(s); m != nil {
		n, err := strconv.Atoi(m[1])
		if err != nil || n <= 0 {
			// "every 0 minutes" was taken, and with no interval the hunt
			// fell through to the weekly rule: every Sunday at midnight.
			return nil, fmt.Errorf("invalid interval in schedule: %q", expr)
		}
		unit := strings.TrimSuffix(m[2], "s")
		multiplier := map[string]int{"second": 1, "minute": 60, "hour": 3600}[unit]
		return &Schedule{Raw: expr, IntervalSeconds: n * multiplier}, nil
	}

	// every minute/hour/second
	reEveryUnit := regexp.MustCompile(`^every\s+(second|minute|hour)$`)
	if m := reEveryUnit.FindStringSubmatch(s); m != nil {
		multiplier := map[string]int{"second": 1, "minute": 60, "hour": 3600}[m[1]]
		return &Schedule{Raw: expr, IntervalSeconds: multiplier}, nil
	}

	// daily at HH:MM
	reDaily := regexp.MustCompile(`^daily\s+at\s+(\d{1,2}):(\d{2})$`)
	if m := reDaily.FindStringSubmatch(s); m != nil {
		hh, _ := strconv.Atoi(m[1])
		mm, _ := strconv.Atoi(m[2])
		if hh < 0 || hh > 23 || mm < 0 || mm > 59 {
			return nil, fmt.Errorf("invalid time in schedule: %q", expr)
		}
		t := time.Date(0, 1, 1, hh, mm, 0, 0, time.Local)
		return &Schedule{Raw: expr, DailyAt: &t}, nil
	}

	// every monday [at HH:MM]
	reWeekly := regexp.MustCompile(`^every\s+(` + strings.Join(keys(weekdays), "|") + `)(?:\s+at\s+(\d{1,2}):(\d{2}))?$`)
	if m := reWeekly.FindStringSubmatch(s); m != nil {
		day := weekdays[m[1]]
		hh, mm := 0, 0
		if m[2] != "" {
			hh, _ = strconv.Atoi(m[2])
			mm, _ = strconv.Atoi(m[3])
			if hh > 23 || mm > 59 {
				return nil, fmt.Errorf("invalid time in schedule: %q", expr)
			}
		}
		return &Schedule{Raw: expr, WeeklyDay: day, WeeklyHour: hh, WeeklyMinute: mm}, nil
	}

	return nil, fmt.Errorf("unrecognised schedule expression: %q", expr)
}

func keys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// NextRunDelay returns seconds until the next scheduled execution.
func NextRunDelay(s *Schedule) time.Duration {
	return nextRunDelay(s, time.Now())
}

// nextRunDelay counts days on the calendar, not as 24 hours: on the night the
// clocks change, "daily at 09:00" ran at 08:00 or 10:00.
func nextRunDelay(s *Schedule, now time.Time) time.Duration {
	if s.IntervalSeconds > 0 {
		return time.Duration(s.IntervalSeconds) * time.Second
	}
	if s.DailyAt != nil {
		target := time.Date(now.Year(), now.Month(), now.Day(), s.DailyAt.Hour(), s.DailyAt.Minute(), 0, 0, now.Location())
		if !target.After(now) {
			target = target.AddDate(0, 0, 1)
		}
		return target.Sub(now)
	}
	if s.WeeklyDay >= 0 {
		daysAhead := (s.WeeklyDay - int(now.Weekday()) + 7) % 7
		target := time.Date(now.Year(), now.Month(), now.Day(), s.WeeklyHour, s.WeeklyMinute, 0, 0, now.Location())
		target = target.AddDate(0, 0, daysAhead)
		if !target.After(now) {
			target = target.AddDate(0, 0, 7)
		}
		return target.Sub(now)
	}
	return time.Hour
}

// ScheduledHunt is a hunt file that has a @schedule directive.
type ScheduledHunt struct {
	Path     string
	Schedule *Schedule
	Hunt     *dsl.Hunt
}

// CollectScheduledHunts recursively scans dir for .hunt files with @schedule: headers.
func CollectScheduledHunts(dir string) ([]ScheduledHunt, error) {
	return CollectScheduledHuntsWithVars(dir, nil)
}

// CollectScheduledHuntsWithVars is CollectScheduledHunts with variables given
// for the whole run (`manul daemon --var`, MANUL_VAR_*), parsed in as
// `manul run` parses them: see dsl.ParseFileWithVars.
func CollectScheduledHuntsWithVars(dir string, runVars map[string]string) ([]ScheduledHunt, error) {
	var out []ScheduledHunt
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".hunt") {
			return nil
		}
		hunt, err := dsl.ParseFileWithVars(path, runVars)
		if err != nil {
			// A hunt that cannot be read is not scheduled, and says why, as one
			// with a bad @schedule does. A mistyped @import made a scheduled
			// hunt vanish without a word.
			fmt.Fprintf(os.Stderr, "⚠️  %s: %v\n", d.Name(), err)
			return nil
		}
		if hunt.Schedule != "" {
			sched, err := ParseSchedule(hunt.Schedule)
			if err != nil {
				fmt.Fprintf(os.Stderr, "⚠️  %s: invalid @schedule: %v\n", d.Name(), err)
				return nil
			}
			// The same preparation `manul run` does. Without it a scheduled
			// hunt that says USE fails on its first run, every run.
			if err := dsl.ResolveImports(hunt); err != nil {
				fmt.Fprintf(os.Stderr, "⚠️  %s: %v\n", d.Name(), err)
				return nil
			}
			if err := hunt.Expand(); err != nil {
				fmt.Fprintf(os.Stderr, "⚠️  %s: %v\n", d.Name(), err)
				return nil
			}
			out = append(out, ScheduledHunt{Path: path, Schedule: sched, Hunt: hunt})
		}
		return nil
	})
	return out, err
}

// Run starts the daemon loop for scheduled hunts in dir.
func Run(ctx context.Context, dir string, cfg config.Config, logger *utils.Logger) error {
	return RunWithVars(ctx, dir, cfg, logger, nil)
}

// RunWithVars is Run with variables given for the whole run; see
// CollectScheduledHuntsWithVars.
func RunWithVars(ctx context.Context, dir string, cfg config.Config, logger *utils.Logger, runVars map[string]string) error {
	hunts, err := CollectScheduledHuntsWithVars(dir, runVars)
	if err != nil {
		return err
	}
	if len(hunts) == 0 {
		return fmt.Errorf("no scheduled .hunt files found in %q", dir)
	}

	fmt.Fprintf(os.Stderr, "👹 Manul Daemon — %d scheduled hunt(s) in %s\n", len(hunts), dir)

	var wg sync.WaitGroup
	for _, h := range hunts {
		wg.Add(1)
		go func(sh ScheduledHunt) {
			defer wg.Done()
			runJob(ctx, sh, cfg, logger)
		}(h)
	}

	<-ctx.Done()
	fmt.Fprintln(os.Stderr, "\n🛑 Daemon shutting down…")
	wg.Wait()
	return nil
}

func runJob(ctx context.Context, sh ScheduledHunt, cfg config.Config, logger *utils.Logger) {
	filename := filepath.Base(sh.Path)
	for {
		delay := NextRunDelay(sh.Schedule)
		next := time.Now().Add(delay)
		fmt.Fprintf(os.Stderr, "⏰ [%s] next run at %s (in %.0fs) — %s\n",
			filename, next.Format("2006-01-02 15:04:05"), delay.Seconds(), sh.Schedule.Raw)

		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}

		fmt.Fprintf(os.Stderr, "\n🚀 [%s] scheduled run starting — %s\n",
			filename, time.Now().Format("15:04:05"))

		// One browser at a time. Every run launches on the default debug port,
		// so two that overlap would not get a browser each — the second would
		// find the port answering and drive the first one's tab.
		runMu.Lock()
		err := executeHunt(ctx, sh.Hunt, cfg, logger)
		runMu.Unlock()
		if err != nil {
			fmt.Fprintf(os.Stderr, "💥 [%s] crashed — %v\n", filename, err)
		} else {
			fmt.Fprintf(os.Stderr, "🏁 [%s] finished\n", filename)
		}
	}
}

// runMu serialises scheduled runs; see runJob.
var runMu sync.Mutex

// daemonLaunchOptions is the browser a scheduled run launches: the one the
// configuration describes, as manul run launches it.
func daemonLaunchOptions(cfg config.Config) browser.LaunchOptions {
	opts := browser.DefaultLaunchOptions()
	opts.Browser = cfg.Browser
	opts.Headless = cfg.Headless
	if cfg.ExecutablePath != nil && *cfg.ExecutablePath != "" {
		opts.ExecutablePath = *cfg.ExecutablePath
	}
	if cfg.Channel != nil && *cfg.Channel != "" {
		opts.Channel = *cfg.Channel
	}
	opts.Locale = cfg.Locale
	opts.PlayAudio = !cfg.MuteAudio
	opts.Args = cfg.BrowserArgs
	return opts
}

func executeHunt(ctx context.Context, hunt *dsl.Hunt, cfg config.Config, logger *utils.Logger) error {
	proc, err := browser.Launch(ctx, daemonLaunchOptions(cfg))
	if err != nil {
		return fmt.Errorf("launch browser: %w", err)
	}
	defer proc.Close()

	b := browser.Connect(proc.Endpoint())
	page, err := b.FirstPage(ctx)
	if err != nil {
		return fmt.Errorf("connect to page: %w", err)
	}
	defer page.Close()

	rows, err := data.RowsFor(hunt.DataFile, hunt.SourcePath)
	if err != nil {
		return fmt.Errorf("load data file %q: %w", hunt.DataFile, err)
	}

	isolated := func(ctx context.Context) (browser.Page, error) { return b.IsolatedPage(ctx) }
	return runRows(ctx, hunt, rows, cfg, logger, page, isolated, func(result *explain.HuntResult) {
		_ = report.AppendRunHistory("reports", result)
		if cfg.HTMLReport {
			_, _ = report.GenerateHTML(result, "reports")
		}
	})
}

// runRows runs hunt once for each row on page, or on a page of its own when
// cfg.Isolate says so, and gives record every result.
//
// A failed row is run again up to cfg.Retries times, each attempt on a fresh
// runtime, as `manul run` and the worker pool do; the daemon ran it once
// whatever retries said. A browser that does not answer ends the run: the
// rows after it are not run, and the next run at the hunt's time launches a
// browser of its own. Each row waited out the browser in turn.
func runRows(ctx context.Context, hunt *dsl.Hunt, rows []data.Row, cfg config.Config, logger *utils.Logger,
	page browser.Page, isolated func(context.Context) (browser.Page, error), record func(*explain.HuntResult)) error {
	var firstErr error
	for i, row := range rows {
		result, err := runtime.RunWithRetries(ctx, cfg.Retries, func(attempt int) (*explain.HuntResult, error) {
			if attempt > 1 {
				logger.Warn("retry %d/%d for %s", attempt-1, cfg.Retries, filepath.Base(hunt.SourcePath))
			}
			// Each row starts clean, as in `manul run` (config.Isolate).
			on := page
			if cfg.Isolate {
				fresh, ierr := isolated(ctx)
				if ierr != nil {
					return nil, fmt.Errorf("%w: open a browser context for the hunt: %w", runtime.ErrNotRun, ierr)
				}
				defer fresh.Close()
				on = fresh
			}
			rt := runtime.New(cfg, on, logger)
			defer rt.Close()
			// A failed run is the one the history most needs, and RunHunt
			// returns the partial result alongside its error.
			return rt.RunHunt(ctx, hunt, row)
		})
		if result != nil {
			record(result)
		}
		if err != nil && firstErr == nil {
			firstErr = err
		}
		if browser.Unanswered(err) {
			if left := len(rows) - i - 1; left > 0 {
				logger.Error("the browser does not answer: %d row(s) of %s not run", left, filepath.Base(hunt.SourcePath))
			}
			break
		}
	}
	return firstErr
}
