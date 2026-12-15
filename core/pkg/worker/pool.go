package worker

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/alexbeatnik/manul-browser/core/pkg/browser"
	"github.com/alexbeatnik/manul-browser/core/pkg/config"
	"github.com/alexbeatnik/manul-browser/core/pkg/data"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/explain"
	"github.com/alexbeatnik/manul-browser/core/pkg/lifecycle"
	"github.com/alexbeatnik/manul-browser/core/pkg/runtime"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

// WorkerFactory constructs a Worker given a context and Options. The default
// factory (used when PoolOptions.Factory is nil) is NewWorker, which launches
// a real Chrome process. Override in tests to inject mock pages via AdoptWorker
// and avoid Chrome launches.
type WorkerFactory func(ctx context.Context, opts Options) (*Worker, error)

// PoolOptions configures a WorkerPool.
type PoolOptions struct {
	// Concurrency is the maximum number of Workers (and browser processes)
	// active at once. Required, must be >= 1.
	Concurrency int

	// Config is the engine-wide config inherited by every Worker.
	Config config.Config

	// Logger is the parent logger. Each Worker derives its own prefixed
	// child via utils.WithPrefix.
	Logger *utils.Logger

	// Allocator hands out CDP debug ports. Required.
	Allocator *PortAllocator

	// LaunchOptions are passed to each Worker's browser launch (Port is
	// always overridden by the Allocator).
	LaunchOptions browser.LaunchOptions

	// FailFast cancels the shared context as soon as any hunt errors,
	// causing other in-flight workers to abort their current step.
	// When false, all hunts run to completion regardless of failures.
	FailFast bool

	// Factory constructs Workers for the pool. If nil, NewWorker is used.
	// Override in tests to inject mock pages via AdoptWorker.
	Factory WorkerFactory

	// Lifecycle carries suite-level hook state. When set, each hunt is
	// bracketed by its matching group hooks and every worker's Runtime is
	// seeded with the suite's global variables. Nil skips both, which is what
	// a run with no hooks registered wants.
	//
	// Group hooks fire concurrently here, once per hunt — the same handler may
	// run on several goroutines at once, exactly as custom controls do.
	Lifecycle *lifecycle.GlobalContext
}

// PoolResult bundles a hunt's outcome with the worker that ran it.
type PoolResult struct {
	WorkerID int
	Hunt     *dsl.Hunt
	// Result is the hunt's result. For a data-driven hunt it is the first row
	// that failed, or the last row when none did.
	Result *explain.HuntResult
	// Rows holds one result per data row, in order, when the hunt declares
	// @data:. Nil otherwise.
	Rows []*explain.HuntResult
	Err  error
}

// WorkerPool dispatches hunts to a bounded set of Workers running in parallel.
type WorkerPool struct {
	opts PoolOptions
}

// NewPool returns a WorkerPool with the given options.
func NewPool(opts PoolOptions) (*WorkerPool, error) {
	if opts.Concurrency < 1 {
		return nil, errors.New("worker: PoolOptions.Concurrency must be >= 1")
	}
	if opts.Allocator == nil {
		return nil, errors.New("worker: PoolOptions.Allocator is required")
	}
	return &WorkerPool{opts: opts}, nil
}

// Run executes every hunt across the worker pool. It returns one PoolResult
// per input hunt, in input order. The error return is non-nil if any hunt
// failed (the first error encountered, errors-style); per-hunt errors are
// also embedded in their PoolResult.
//
// If PoolOptions.FailFast is true, the context shared with all workers is
// cancelled on the first failure, so in-flight hunts will abort.
func (p *WorkerPool) Run(ctx context.Context, hunts []*dsl.Hunt) ([]PoolResult, error) {
	if len(hunts) == 0 {
		return nil, nil
	}

	results := make([]PoolResult, len(hunts))
	jobs := make(chan int, len(hunts))
	for i := range hunts {
		jobs <- i
	}
	close(jobs)

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		wg       sync.WaitGroup
		errMu    sync.Mutex
		firstErr error
	)
	recordErr := func(err error) {
		if err == nil {
			return
		}
		errMu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		errMu.Unlock()
		if p.opts.FailFast {
			cancel()
		}
	}

	factory := p.opts.Factory
	if factory == nil {
		factory = NewWorker
	}

	concurrency := p.opts.Concurrency
	if concurrency > len(hunts) {
		concurrency = len(hunts)
	}

	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		workerSlot := w + 1
		go func() {
			defer wg.Done()
			worker, err := factory(runCtx, Options{
				ID:            workerSlot,
				Config:        p.opts.Config,
				Logger:        p.opts.Logger,
				Allocator:     p.opts.Allocator,
				LaunchOptions: p.opts.LaunchOptions,
			})
			if err != nil {
				// Don't drain the jobs channel — let other successfully-spawned
				// workers continue at reduced concurrency. Draining would race
				// with healthy goroutines and prevent them from processing hunts.
				err = fmt.Errorf("pool: spawn worker %d: %w", workerSlot, err)
				recordErr(err)
				return
			}
			defer worker.Close()

			for idx := range jobs {
				if runCtx.Err() != nil {
					results[idx] = PoolResult{
						WorkerID: worker.ID(),
						Hunt:     hunts[idx],
						Err:      fmt.Errorf("%w: %w", runtime.ErrNotRun, runCtx.Err()),
					}
					recordErr(runCtx.Err())
					continue
				}
				hunt := hunts[idx]

				// A failing before-group hook skips this hunt and only this
				// hunt: the group's precondition is broken, the rest of the
				// suite is not.
				if p.opts.Lifecycle != nil {
					if err := lifecycle.RunBeforeGroup(runCtx, hunt.Tags, p.opts.Lifecycle); err != nil {
						results[idx] = PoolResult{WorkerID: worker.ID(), Hunt: hunt, Err: err}
						recordErr(err)
						continue
					}
				}

				res, rows, runErr := p.runHunt(runCtx, worker, hunt)

				if p.opts.Lifecycle != nil {
					for _, err := range lifecycle.RunAfterGroup(runCtx, hunt.Tags, p.opts.Lifecycle) {
						if p.opts.Logger != nil {
							p.opts.Logger.Warn("%v", err)
						}
					}
				}

				results[idx] = PoolResult{
					WorkerID: worker.ID(),
					Hunt:     hunt,
					Result:   res,
					Rows:     rows,
					Err:      runErr,
				}
				recordErr(runErr)
			}
		}()
	}

	wg.Wait()
	// Backfill any hunts that were never processed because all workers
	// failed to spawn before draining the jobs channel.
	if firstErr != nil {
		for i := range results {
			if results[i].Hunt == nil {
				results[i] = PoolResult{WorkerID: 0, Hunt: hunts[i], Err: fmt.Errorf("%w: %w", runtime.ErrNotRun, firstErr)}
			}
		}
	}
	return results, firstErr
}

// runHunt runs one hunt on a worker the way a sequential run would: once per
// @data: row, each row retried as configured, every attempt on a fresh Runtime.
//
// The Runtime is rebuilt and reseeded per attempt rather than once per worker,
// so an attempt neither inherits what the previous one left behind nor misses
// what this hunt's before-group hook just published.
func (p *WorkerPool) runHunt(ctx context.Context, w *Worker, hunt *dsl.Hunt) (*explain.HuntResult, []*explain.HuntResult, error) {
	rows, err := data.RowsFor(hunt.DataFile, hunt.SourcePath)
	if err != nil {
		return nil, nil, fmt.Errorf("load data file %q: %w", hunt.DataFile, err)
	}

	var (
		all         []*explain.HuntResult
		last        *explain.HuntResult
		firstFailed *explain.HuntResult
		firstErr    error
		anyFailed   bool
		// ran is false while no row got a page: the hunt did not run.
		ran bool
	)
	for _, row := range rows {
		res, runErr := runtime.RunWithRetries(ctx, p.opts.Config.Retries, func(int) (*explain.HuntResult, error) {
			if err := w.resetRuntime(ctx); err != nil {
				return nil, err
			}
			if p.opts.Lifecycle != nil {
				w.Runtime().SetGlobalVars(p.opts.Lifecycle.Vars())
			}
			return w.Run(ctx, hunt, row)
		})
		all = append(all, res)
		last = res
		ran = ran || res != nil || !errors.Is(runErr, runtime.ErrNotRun)
		if (runErr != nil || res == nil || !res.Success) && !anyFailed {
			anyFailed, firstFailed, firstErr = true, res, runErr
		}
	}

	if hunt.DataFile == "" {
		all = nil
	}
	if !ran {
		return nil, all, firstErr
	}
	if anyFailed {
		return firstFailed, all, firstErr
	}
	return last, all, nil
}

// RunHuntsInParallel is a zero-config convenience wrapper around WorkerPool.Run.
// It constructs an internal PortAllocator over the inclusive range
// [9222, 9222+concurrency*2] and runs all hunts. For FailFast, custom port
// ranges, or a mock WorkerFactory use NewPool directly.
//
// gctx carries suite-level hooks; pass nil when none are registered.
func RunHuntsInParallel(ctx context.Context, cfg config.Config, hunts []*dsl.Hunt, concurrency int, baseLogger *utils.Logger, gctx *lifecycle.GlobalContext) ([]PoolResult, error) {
	alloc := NewPortAllocator(9222, 9222+concurrency*2)
	launchOpts := browser.DefaultLaunchOptions()
	launchOpts.Browser = cfg.Browser
	launchOpts.Headless = cfg.Headless
	launchOpts.Args = cfg.BrowserArgs
	if cfg.Channel != nil && *cfg.Channel != "" {
		launchOpts.Channel = *cfg.Channel
	}
	if cfg.ExecutablePath != nil && *cfg.ExecutablePath != "" {
		launchOpts.ExecutablePath = *cfg.ExecutablePath
	}
	pool, err := NewPool(PoolOptions{
		Concurrency:   concurrency,
		Config:        cfg,
		Logger:        baseLogger,
		Allocator:     alloc,
		LaunchOptions: launchOpts,
		Lifecycle:     gctx,
	})
	if err != nil {
		return nil, err
	}
	return pool.Run(ctx, hunts)
}
