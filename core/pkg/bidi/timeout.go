package bidi

import (
	"context"
	"errors"
	"sync/atomic"
	"time"
)

// DefaultResponseTimeout is how long a call waits for the browser's answer
// when its context has no deadline of its own: config `response_timeout`.
const DefaultResponseTimeout = 30 * time.Second

// quietWait is how long a call waits once a call on the same connection has
// gone unanswered and nothing has come from the browser since: after a step
// failed on a hung page, the screenshot, the reads and the close that follow
// waited the whole timeout each.
var quietWait = time.Second

// ErrNoAnswer is a command the browser took and never answered.
var ErrNoAnswer = errors.New("the browser did not answer")

var responseTimeout atomic.Int64

func init() { responseTimeout.Store(int64(DefaultResponseTimeout)) }

// ResponseTimeout is how long a call without a deadline waits for an answer.
func ResponseTimeout() time.Duration { return time.Duration(responseTimeout.Load()) }

// SetResponseTimeout sets how long a call whose context has no deadline waits
// for the browser to answer before it fails with ErrNoAnswer. A call whose
// context has a deadline keeps its own. A value of zero or less is ignored.
//
// A call without one waited for ever: manul run sat more than seven minutes
// on a hung Chrome and wrote nothing, with `timeout` 8000 in the config,
// which bounds waiting for an element and not one command (found testing
// Freetter). The setting is the process's: one engine has one configuration.
func SetResponseTimeout(d time.Duration) {
	if d > 0 {
		responseTimeout.Store(int64(d))
	}
}

// answerWait is the channel a call also waits on, and how long it waits: on a
// connection gone quiet, quietWait, whatever the call's own deadline — the
// screenshot after a failed step has one, and waited it out on a page that
// had stopped answering; otherwise ResponseTimeout for a context without a
// deadline, and nil (never: the deadline decides) for one with a deadline.
func answerWait(ctx context.Context, quiet bool) (<-chan time.Time, time.Duration, func()) {
	_, hasDeadline := ctx.Deadline()
	if hasDeadline && !quiet {
		return nil, 0, func() {}
	}
	d := ResponseTimeout()
	if quiet && quietWait < d {
		d = quietWait
	}
	t := time.NewTimer(d)
	return t.C, d, func() { t.Stop() }
}
