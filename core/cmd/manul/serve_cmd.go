package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/alexbeatnik/manul-browser/core/pkg/config"
	"github.com/alexbeatnik/manul-browser/core/pkg/serve"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

// cmdServe runs the persistent session server. Language bindings spawn this and
// speak NDJSON over stdio rather than paying process + attach cost per step —
// and, more importantly, so DSL variables survive between steps.
func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	stdio := fs.Bool("stdio", true, "speak the protocol over stdin/stdout (currently the only transport)")
	verbose := fs.Bool("verbose", false, "enable verbose logging on stderr")
	cdpEndpoint := fs.String("cdp", "", "CDP endpoint to attach to; implies --attach")
	attach := fs.Bool("attach", false, "drive an already-running Chrome")
	launch := fs.Bool("launch", false, "start a new Chrome (default)")
	headless := fs.Bool("headless", false, "run a launched Chrome headless")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: manul serve [--stdio] [--attach|--launch] [--cdp <url>]\n\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := flagsOnly(fs, args); err != nil {
		return err
	}
	if !*stdio {
		return fmt.Errorf("serve: only --stdio is supported")
	}
	if *attach && *launch {
		return fmt.Errorf("serve: --attach and --launch are mutually exclusive")
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("serve: load config: %w", err)
	}
	serveMode(&cfg, *cdpEndpoint, *attach, *launch)
	// A flag overrides the configuration only when it was passed, and then
	// either way: copied across only when true, --headless=false could not
	// turn off a configured headless, as under manul run.
	passed := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { passed[f.Name] = true })
	if passed["headless"] {
		cfg.Headless = *headless
	}
	if passed["verbose"] {
		cfg.Verbose = *verbose
	}
	// The debugger prompts on stdout and reads its answers from stdin, and both
	// belong to the protocol here. Left on by MANUL_DEBUG or a config file meant
	// for `manul run`, it would write pause markers into the reply stream and
	// consume the client's next request as a debugger command.
	cfg.DebugMode = false
	cfg.BreakLines = nil

	// stdout carries the protocol and nothing else, so logs go to stderr.
	level := utils.LogLevelInfo
	if cfg.Verbose {
		level = utils.LogLevelDebug
	}
	logger := utils.NewLoggerTo(os.Stderr, nil).WithLevel(level)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return serve.Serve(ctx, os.Stdin, os.Stdout, serve.Options{
		EngineVersion: version,
		Schema:        engineSchema,
		Config:        cfg,
		Logger:        logger,
	})
}

// serveMode applies serve's --cdp, --attach and --launch to the
// configuration. --cdp implies --attach, as its help says and as under
// manul-mcp; it was only implied when the configuration named no mode, so
// with browser_mode launch in manul.config.json --cdp launched a browser.
func serveMode(cfg *config.Config, cdp string, attach, launch bool) {
	if cdp != "" {
		cfg.CDPEndpoint = cdp
	}
	switch {
	case attach || (cdp != "" && !launch):
		cfg.BrowserMode = config.ModeAttach
	case launch:
		cfg.BrowserMode = config.ModeLaunch
	}
}
