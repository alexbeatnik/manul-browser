// Package browser — WebDriver BiDi backend (Firefox).
package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/alexbeatnik/manul-browser/core/pkg/bidi"
	"github.com/alexbeatnik/manul-browser/core/pkg/pagejs"
)

// Compile-time proof that the BiDi backend satisfies the same contracts the
// CDP one does. A Page method added to the interface must be implemented here
// too, or this file stops building.
var (
	_ Backend = (*BiDiBrowser)(nil)
	_ Page    = (*BiDiPage)(nil)
)

// BiDiBrowser is the WebDriver BiDi implementation of Backend, used for
// Firefox. Firefox dropped CDP in version 141, so BiDi is not an alternative
// there — it is the protocol.
type BiDiBrowser struct {
	endpoint string
}

// NewBiDiBrowser creates a BiDiBrowser for the given endpoint, which is either
// a BiDi WebSocket URL ("ws://127.0.0.1:9222/session") or an HTTP endpoint to
// discover one from.
func NewBiDiBrowser(endpoint string) *BiDiBrowser {
	return &BiDiBrowser{endpoint: endpoint}
}

// Firefox permits exactly one WebDriver session per browser, and a session is
// bound to its socket. A second connection would therefore fail session.new
// rather than open a second view of the same browser — so every page of one
// endpoint shares a single connection, and pages address themselves by
// browsing-context id instead of by socket (the CDP backend's model).
var (
	sharedConnMu sync.Mutex
	sharedConns  = map[string]*bidi.Conn{}
	// unansweredSessions holds the endpoints whose session.new went
	// unanswered.
	unansweredSessions = map[string]bool{}
)

func sharedConn(ctx context.Context, endpoint string) (*bidi.Conn, error) {
	sharedConnMu.Lock()
	defer sharedConnMu.Unlock()
	if c, ok := sharedConns[endpoint]; ok {
		if !c.Closed() {
			return c, nil
		}
		// The browser behind it went away (killed, crashed, or a previous run
		// on the same port). Drop it and dial the current one.
		delete(sharedConns, endpoint)
	}
	// Shared by every page of the browser, so not bound to the context of
	// whoever asked first: LaunchFirefox's, or one call's with a timeout.
	c, err := bidi.ConnectShared(ctx, endpoint)
	if err != nil {
		// A Firefox too busy to answer session.new in time makes the session
		// all the same, and keeps it when the socket closes, so it refuses
		// every later one: "Maximum number of active sessions". That is the
		// browser that did not answer, and is said so, for a run to launch
		// it again; the hunt was dropped as not run.
		if errors.Is(err, bidi.ErrNoAnswer) {
			unansweredSessions[endpoint] = true
		} else if unansweredSessions[endpoint] && strings.Contains(err.Error(), "session not created") {
			err = fmt.Errorf("%w the first session.new, and refuses another: %w", bidi.ErrNoAnswer, err)
		}
		return nil, fmt.Errorf("browser: connect bidi %q: %w", endpoint, err)
	}
	delete(unansweredSessions, endpoint)
	sharedConns[endpoint] = c
	return c, nil
}

// newBiDiPage binds a page to its browsing context and asks Firefox, once and
// for the page's lifetime, to report the responses it receives.
//
// Firefox reports a response only for a request that started while a
// subscription was in place. WAIT FOR RESPONSE used to subscribe when it began,
// after the click that sent the request, so the response it waited for was
// never reported and every such wait timed out. WaitForResponse now only
// listens; the subscription is here.
func newBiDiPage(ctx context.Context, conn *bidi.Conn, contextID string) (*BiDiPage, error) {
	netSub, err := bidi.SubscribeEvents(ctx, conn, []string{bidi.ResponseCompleted}, []string{contextID})
	if err != nil {
		return nil, fmt.Errorf("browser: subscribe %s: %w", bidi.ResponseCompleted, err)
	}
	// Best effort, as on CDP: see pagejs.RequestWatchFunction.
	preload, _ := bidi.AddPreloadScript(ctx, conn, pagejs.RequestWatchFunction, []string{contextID})
	return &BiDiPage{conn: conn, contextID: contextID, netSub: netSub, preload: preload}, nil
}

// FirstPage attaches to the first top-level browsing context.
func (b *BiDiBrowser) FirstPage(ctx context.Context) (Page, error) {
	conn, err := sharedConn(ctx, b.endpoint)
	if err != nil {
		return nil, err
	}
	contexts, err := bidi.GetTree(ctx, conn, "")
	if err != nil {
		return nil, fmt.Errorf("browser: get context tree: %w", err)
	}
	if len(contexts) == 0 {
		return nil, fmt.Errorf("browser: no browsing context found")
	}
	return newBiDiPage(ctx, conn, contexts[0].ID)
}

// PageMatching attaches to the first top-level context whose URL contains the
// given substring (case-insensitive), falling back to FirstPage for an empty
// substring — the same contract the CDP backend offers.
func (b *BiDiBrowser) PageMatching(ctx context.Context, urlSubstr string) (Page, error) {
	if urlSubstr == "" {
		return b.FirstPage(ctx)
	}
	conn, err := sharedConn(ctx, b.endpoint)
	if err != nil {
		return nil, err
	}
	contexts, err := bidi.GetTree(ctx, conn, "")
	if err != nil {
		return nil, fmt.Errorf("browser: get context tree: %w", err)
	}
	needle := strings.ToLower(urlSubstr)
	for _, c := range contexts {
		if strings.Contains(strings.ToLower(c.URL), needle) {
			return newBiDiPage(ctx, conn, c.ID)
		}
	}
	return nil, fmt.Errorf("browser: no page with URL containing %q (found %d contexts)", urlSubstr, len(contexts))
}

// PageByID attaches to the top-level context with the given id.
func (b *BiDiBrowser) PageByID(ctx context.Context, id string) (Page, error) {
	conn, err := sharedConn(ctx, b.endpoint)
	if err != nil {
		return nil, err
	}
	contexts, err := bidi.GetTree(ctx, conn, "")
	if err != nil {
		return nil, fmt.Errorf("browser: get context tree: %w", err)
	}
	for _, c := range contexts {
		if c.ID == id {
			return newBiDiPage(ctx, conn, id)
		}
	}
	return nil, fmt.Errorf("browser: no page %s (found %d contexts)", id, len(contexts))
}

// NewPage opens a fresh blank tab.
func (b *BiDiBrowser) NewPage(ctx context.Context) (Page, error) {
	page, _, err := b.OpenTarget(ctx, "about:blank")
	return page, err
}

// IsolatedPage opens a tab in a new user context (browser.createUserContext),
// which Close removes with the tab.
func (b *BiDiBrowser) IsolatedPage(ctx context.Context) (Page, error) {
	conn, err := sharedConn(ctx, b.endpoint)
	if err != nil {
		return nil, err
	}
	user, err := bidi.CreateUserContext(ctx, conn)
	if err != nil {
		return nil, fmt.Errorf("browser: %w", err)
	}
	release := func() {
		done, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = bidi.RemoveUserContext(done, conn, user)
	}
	contextID, err := bidi.CreateContextIn(ctx, conn, user)
	if err != nil {
		release()
		return nil, fmt.Errorf("browser: create context: %w", err)
	}
	page, err := newBiDiPage(ctx, conn, contextID)
	if err != nil {
		release()
		return nil, err
	}
	page.release, page.isolated = release, true
	return page, nil
}

// OpenTarget creates a new tab at url and returns it with its context id, for
// CloseTarget to reap later.
func (b *BiDiBrowser) OpenTarget(ctx context.Context, url string) (Page, string, error) {
	conn, err := sharedConn(ctx, b.endpoint)
	if err != nil {
		return nil, "", err
	}
	contextID, err := bidi.CreateContext(ctx, conn)
	if err != nil {
		return nil, "", fmt.Errorf("browser: create context: %w", err)
	}
	page, err := newBiDiPage(ctx, conn, contextID)
	if err != nil {
		_ = bidi.CloseContext(context.Background(), conn, contextID)
		return nil, "", err
	}
	if url != "" && url != "about:blank" {
		if err := bidi.Navigate(ctx, conn, contextID, url); err != nil {
			_ = bidi.CloseContext(context.Background(), conn, contextID)
			return nil, "", fmt.Errorf("browser: navigate new context: %w", err)
		}
	}
	return page, contextID, nil
}

// CloseTarget closes a tab by context id.
func (b *BiDiBrowser) CloseTarget(ctx context.Context, targetID string) error {
	conn, err := sharedConn(ctx, b.endpoint)
	if err != nil {
		return err
	}
	return bidi.CloseContext(ctx, conn, targetID)
}

// Close is a no-op: the connection is shared by every page of this endpoint
// and outlives any one Browser handle, exactly as CDPBrowser.Close does not
// kill the browser it is pointed at.
func (b *BiDiBrowser) Close() error { return nil }

// ── BiDiPage ──────────────────────────────────────────────────────────────────

// BiDiPage is the BiDi implementation of Page. It is a browsing-context id on
// a shared connection, not a socket of its own.
type BiDiPage struct {
	conn      *bidi.Conn
	contextID string
	// mocks is nil until the first MOCK: no request is blocked before then.
	mocks *mockTable
	// intercept and mockSub are what the first MOCK set up, for Close to
	// take away again.
	intercept string
	mockSub   *bidi.Subscription
	// mockSubID is the browser's subscription to blocked requests, which
	// the first MOCK made.
	mockSubID string
	// netSub and preload are the subscription to answered requests and the
	// request watch's preload script that every page adds when it opens.
	// The connection is the browser's: a page of a tab that outlives it
	// (attached, or not isolated) left both behind, one more of each for
	// every hunt a serve or a daemon ran there.
	netSub, preload string
	// release, when set, disposes of what the page was opened in: the user
	// context of an IsolatedPage, with its tab.
	release func()
	// isolated: see CDPPage.
	isolated bool
}

// Engine is the browser this page is in: Firefox, over WebDriver BiDi.
func (p *BiDiPage) Engine() string { return EngineFirefox }

// ContextID exposes the browsing-context id this page drives.
func (p *BiDiPage) ContextID() string { return p.contextID }

func (p *BiDiPage) eval(ctx context.Context, expr string) (interface{}, error) {
	return bidi.Evaluate(ctx, p.conn, p.contextID, expr)
}

func (p *BiDiPage) Navigate(ctx context.Context, url string) error {
	if err := bidi.Navigate(ctx, p.conn, p.contextID, url); err != nil {
		return err
	}
	// browsingContext.navigate already waits for the load, but the readyState
	// poll is what the rest of the engine treats as "ready" — a page that
	// finished loading during the navigate call passes it immediately.
	return p.WaitForLoad(ctx)
}

func (p *BiDiPage) EvalJS(ctx context.Context, expr string) ([]byte, error) {
	raw, err := p.eval(ctx, autoInvoke(expr))
	if err != nil {
		return nil, err
	}
	return marshalEvalResult(raw)
}

func (p *BiDiPage) CallProbe(ctx context.Context, fn string, arg any) ([]byte, error) {
	raw, err := bidi.CallFunction(ctx, p.conn, p.contextID, fn, arg)
	if err != nil {
		return nil, err
	}
	return marshalEvalResult(raw)
}

func (p *BiDiPage) Click(ctx context.Context, x, y float64) error {
	target, x, y := p.routePoint(ctx, x, y)
	return bidi.Click(ctx, p.conn, target, x, y)
}

func (p *BiDiPage) Focus(ctx context.Context, id int, xpath string) error {
	_, err := p.eval(ctx, pagejs.Focus(id, xpath))
	return err
}

func (p *BiDiPage) SetInputValue(ctx context.Context, id int, xpath, value string) error {
	_, err := p.eval(ctx, pagejs.SetInputValue(id, xpath, value))
	return err
}

func (p *BiDiPage) SetChecked(ctx context.Context, id int, xpath string, checked bool) error {
	_, err := p.eval(ctx, pagejs.SetChecked(id, xpath, checked))
	return err
}

func (p *BiDiPage) ScrollIntoView(ctx context.Context, id int, xpath string) error {
	_, err := p.eval(ctx, pagejs.ScrollIntoView(id, xpath))
	return err
}

func (p *BiDiPage) ScrollPage(ctx context.Context, direction, container string) error {
	_, err := p.eval(ctx, pagejs.ScrollPage(direction, container))
	return err
}

func (p *BiDiPage) DoubleClick(ctx context.Context, x, y float64) error {
	target, x, y := p.routePoint(ctx, x, y)
	return bidi.DoubleClick(ctx, p.conn, target, x, y)
}

func (p *BiDiPage) RightClick(ctx context.Context, x, y float64) error {
	target, x, y := p.routePoint(ctx, x, y)
	return bidi.RightClick(ctx, p.conn, target, x, y)
}

func (p *BiDiPage) Hover(ctx context.Context, x, y float64) error {
	target, x, y := p.routePoint(ctx, x, y)
	return bidi.Hover(ctx, p.conn, target, x, y)
}

// DragAndDrop is routed by where it starts. The HTML5 drag events are
// dispatched in the innermost frame under both ends, same-origin or not —
// from the top, elementFromPoint sees only the <iframe>, and a draggable in a
// same-origin frame got the pointer, which starts no drag in Firefox. The
// pointer itself goes where routePoint sends it. A drag whose two ends are in
// different frames cannot be one sequence in either, so it is sent to the
// page as it is.
func (p *BiDiPage) DragAndDrop(ctx context.Context, fromX, fromY, toX, toY float64) error {
	doc, dfx, dfy := p.routeAnyFrame(ctx, fromX, fromY)
	dropDoc, dtx, dty := p.routeAnyFrame(ctx, toX, toY)
	if doc != dropDoc {
		doc, dfx, dfy, dtx, dty = p.contextID, fromX, fromY, toX, toY
	}
	target, fx, fy := p.routePoint(ctx, fromX, fromY)
	dropTarget, tx, ty := p.routePoint(ctx, toX, toY)
	if target != dropTarget {
		target, fx, fy, tx, ty = p.contextID, fromX, fromY, toX, toY
	}
	eval := func(ctx context.Context, expr string) (interface{}, error) {
		return bidi.Evaluate(ctx, p.conn, doc, expr)
	}
	return dragHTML5First(ctx, eval, dfx, dfy, dtx, dty, func() error {
		return bidi.DragAndDrop(ctx, p.conn, target, fx, fy, tx, ty)
	})
}

// dragHTML5First drags an element with draggable="true" by dispatching the
// HTML5 drag events in the page (pagejs.HTML5DragAt) — Firefox starts no drag
// session from WebDriver actions — and anything else with the pointer, which
// is what pointer-event drag libraries listen to. Chromium's backend needs
// none of this: its mouse events start a real drag.
func dragHTML5First(ctx context.Context, eval func(context.Context, string) (interface{}, error), fromX, fromY, toX, toY float64, pointer func() error) error {
	done, err := eval(ctx, pagejs.HTML5DragAt(fromX, fromY, toX, toY))
	if err != nil {
		return fmt.Errorf("html5 drag: %w", err)
	}
	if s, _ := done.(string); s == "1" {
		return nil
	}
	return pointer()
}

// SetFileInput resolves the file input with the shared page JS and hands the
// node reference to input.setFiles — BiDi's counterpart of CDP's
// DOM.setFileInputFiles.
func (p *BiDiPage) SetFileInput(ctx context.Context, id int, xpath string, filePaths []string) error {
	sharedID, err := bidi.EvaluateNode(ctx, p.conn, p.contextID, pagejs.FileInput(id, xpath))
	if err != nil {
		return fmt.Errorf("SetFileInput: resolve file input: %w", err)
	}
	return bidi.SetFiles(ctx, p.conn, p.contextID, sharedID, filePaths)
}

// setFileInputInFrame resolves the node in the frame's own context and sets
// the files there: a node reference belongs to the context it came from.
func (p *BiDiPage) setFileInputInFrame(ctx context.Context, frameIndex, id int, xpath string, filePaths []string) error {
	contextID, err := p.frameContextID(ctx, frameIndex)
	if err != nil {
		return err
	}
	sharedID, err := bidi.EvaluateNode(ctx, p.conn, contextID, pagejs.FileInput(id, xpath))
	if err != nil {
		return fmt.Errorf("SetFileInput: resolve file input: %w", err)
	}
	return bidi.SetFiles(ctx, p.conn, contextID, sharedID, filePaths)
}

func (p *BiDiPage) Screenshot(ctx context.Context) ([]byte, error) {
	return bidi.CaptureScreenshot(ctx, p.conn, p.contextID)
}

func (p *BiDiPage) Mock(ctx context.Context, rule MockRule) error {
	if p.mocks == nil {
		// Listen, then subscribe, then intercept: each step can produce an
		// event the one before it has to be ready for, and a blocked request
		// nobody hears about is a page that never finishes loading.
		sub := p.conn.Subscribe()
		subID, err := bidi.SubscribeEvents(ctx, p.conn, []string{bidi.BeforeRequestSent}, []string{p.contextID})
		if err != nil {
			sub.Close()
			return fmt.Errorf("browser: subscribe %s: %w", bidi.BeforeRequestSent, err)
		}
		p.mockSubID = subID
		intercept, err := bidi.AddIntercept(ctx, p.conn, p.contextID)
		if err != nil {
			sub.Close()
			return err
		}
		// Older Firefox has no cache control over BiDi; the mock still works
		// for everything not already cached.
		_ = bidi.BypassCache(ctx, p.conn, p.contextID)
		p.mocks = &mockTable{}
		p.intercept, p.mockSub = intercept, sub
		go p.answerBlocked(sub, intercept)
	}
	p.mocks.set(rule)
	return nil
}

// ClearMocks forgets every MOCK rule given to this page. The intercept stays
// in place; with no rule left to match, each blocked request is sent on.
func (p *BiDiPage) ClearMocks() {
	if p.mocks != nil {
		p.mocks.clear()
	}
}

// answerBlocked gives every request blocked by intercept its mock, or sends it
// on its way, until the connection closes.
func (p *BiDiPage) answerBlocked(sub *bidi.Subscription, intercept string) {
	defer sub.Close()
	for ev := range sub.C() {
		if ev.Method != bidi.BeforeRequestSent {
			continue
		}
		var blocked struct {
			IsBlocked  bool     `json:"isBlocked"`
			Intercepts []string `json:"intercepts"`
			Request    struct {
				ID      string `json:"request"`
				URL     string `json:"url"`
				Method  string `json:"method"`
				Headers []struct {
					Name  string `json:"name"`
					Value struct {
						Value string `json:"value"`
					} `json:"value"`
				} `json:"headers"`
			} `json:"request"`
		}
		if err := json.Unmarshal(ev.Params, &blocked); err != nil || !blocked.IsBlocked {
			continue
		}
		// The connection is shared by every page of this Firefox; a request
		// blocked for another page's intercept is that page's to answer.
		ours := false
		for _, id := range blocked.Intercepts {
			ours = ours || id == intercept
		}
		if !ours {
			continue
		}
		// Off this goroutine, which has to keep draining the subscription.
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), mockAnswerTimeout)
			defer cancel()
			header := func(name string) string {
				for _, h := range blocked.Request.Headers {
					if strings.EqualFold(h.Name, name) {
						return h.Value.Value
					}
				}
				return ""
			}
			req := blocked.Request
			if a := p.mocks.answer(req.Method, req.URL, header); a != nil {
				_ = bidi.ProvideResponse(ctx, p.conn, req.ID, a.Status, a.Headers, a.Body)
				return
			}
			_ = bidi.ContinueRequest(ctx, p.conn, req.ID)
		}()
	}
}

func (p *BiDiPage) WaitForResponse(ctx context.Context, urlPattern string, timeout time.Duration) error {
	return bidi.WaitForResponse(ctx, p.conn, p.contextID, urlPattern, timeout)
}

func (p *BiDiPage) HighlightElement(ctx context.Context, id int, xpath string, durationMS int) error {
	_, err := p.eval(ctx, pagejs.Highlight(id, xpath, durationMS))
	return err
}

func (p *BiDiPage) ClearHighlight(ctx context.Context) error {
	_, err := p.eval(ctx, pagejs.ClearHighlight())
	return err
}

func (p *BiDiPage) GetElementCenter(ctx context.Context, id int, xpath string) (float64, float64, error) {
	val, err := p.eval(ctx, pagejs.ElementCenter(id, xpath))
	if err != nil {
		return 0, 0, err
	}
	var coords struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	}
	if err := decodeJSONString(val, &coords); err != nil {
		return 0, 0, err
	}
	return coords.X, coords.Y, nil
}

func (p *BiDiPage) GetDragCenters(ctx context.Context, srcID int, srcXPath string, dstID int, dstXPath string) (float64, float64, float64, float64, error) {
	val, err := p.eval(ctx, pagejs.DragCenters(srcID, srcXPath, dstID, dstXPath))
	if err != nil {
		return 0, 0, 0, 0, err
	}
	var coords struct {
		X1 float64 `json:"x1"`
		Y1 float64 `json:"y1"`
		X2 float64 `json:"x2"`
		Y2 float64 `json:"y2"`
	}
	if err := decodeJSONString(val, &coords); err != nil {
		return 0, 0, 0, 0, fmt.Errorf("drag centres: %w", err)
	}
	return coords.X1, coords.Y1, coords.X2, coords.Y2, nil
}

// decodeJSONString unpacks the JSON.stringify results the coordinate probes in
// pkg/pagejs return: the value arrives as a JS string, not an object.
func decodeJSONString(val interface{}, out interface{}) error {
	s, ok := val.(string)
	if !ok {
		return fmt.Errorf("unexpected evaluate result format: %T", val)
	}
	return json.Unmarshal([]byte(s), out)
}

// DispatchKey goes to the context that holds the focus, which is a
// cross-origin frame's own when a field inside one has it.
func (p *BiDiPage) DispatchKey(ctx context.Context, key string, modifiers int) error {
	return bidi.DispatchKey(ctx, p.conn, p.routeFocus(ctx), normalizeKeyName(key), modifiers)
}

func (p *BiDiPage) CurrentURL(ctx context.Context) (string, error) {
	val, err := p.eval(ctx, pagejs.CurrentURL)
	if err != nil {
		return "", err
	}
	if s, ok := val.(string); ok {
		return s, nil
	}
	return "", fmt.Errorf("unexpected evaluation result for URL: %v", val)
}

func (p *BiDiPage) WaitForLoad(ctx context.Context) error {
	const pollInterval = 150 * time.Millisecond
	for {
		raw, err := p.eval(ctx, pagejs.ReadyState)
		if err == nil && raw != nil {
			if state, ok := raw.(string); ok && state == "complete" {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

func (p *BiDiPage) Wait(ctx context.Context, duration time.Duration) error {
	select {
	case <-time.After(duration):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Frames returns the main frame followed by its iframes, depth-first. BiDi
// gives every frame a browsing-context id of its own, so there is no realm
// bookkeeping to do — the tree is the answer.
func (p *BiDiPage) Frames(ctx context.Context) ([]FrameRef, error) {
	contexts, err := p.frameContexts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]FrameRef, 0, len(contexts))
	for i, c := range contexts {
		// Name is left empty: getTree reports no frame name, and nothing in the
		// engine reads it — frames are addressed by index.
		out = append(out, FrameRef{Index: i, URL: c.URL})
	}
	return out, nil
}

func (p *BiDiPage) EvalJSInFrame(ctx context.Context, frameIndex int, expr string) ([]byte, error) {
	if frameIndex == 0 {
		return p.EvalJS(ctx, expr)
	}
	contextID, err := p.frameContextID(ctx, frameIndex)
	if err != nil {
		return nil, err
	}
	raw, err := bidi.Evaluate(ctx, p.conn, contextID, autoInvoke(expr))
	if err != nil {
		return nil, err
	}
	return marshalEvalResult(raw)
}

func (p *BiDiPage) CallProbeInFrame(ctx context.Context, frameIndex int, fn string, arg any) ([]byte, error) {
	if frameIndex == 0 {
		return p.CallProbe(ctx, fn, arg)
	}
	contextID, err := p.frameContextID(ctx, frameIndex)
	if err != nil {
		return nil, err
	}
	raw, err := bidi.CallFunction(ctx, p.conn, contextID, fn, arg)
	if err != nil {
		return nil, err
	}
	return marshalEvalResult(raw)
}

// frameContexts flattens the page's context tree depth-first, main frame first.
func (p *BiDiPage) frameContexts(ctx context.Context) ([]bidi.Context, error) {
	tree, err := bidi.GetTree(ctx, p.conn, p.contextID)
	if err != nil {
		return nil, err
	}
	var flat []bidi.Context
	var walk func(nodes []bidi.Context)
	walk = func(nodes []bidi.Context) {
		for _, n := range nodes {
			flat = append(flat, n)
			walk(n.Children)
		}
	}
	walk(tree)
	if len(flat) == 0 {
		return nil, fmt.Errorf("browser: context %s has no frames", p.contextID)
	}
	return flat, nil
}

// frameContextID resolves a frame index to its browsing-context id. The tree is
// re-read on every call: an iframe that navigated gets a new context, and a
// stale id evaluates into a document that no longer exists.
func (p *BiDiPage) frameContextID(ctx context.Context, frameIndex int) (string, error) {
	contexts, err := p.frameContexts(ctx)
	if err != nil {
		return "", err
	}
	if frameIndex < 0 || frameIndex >= len(contexts) {
		return "", fmt.Errorf("browser: frame index %d out of range (%d frames)", frameIndex, len(contexts))
	}
	return contexts[frameIndex].ID, nil
}

// Close releases the page handle. The connection stays open because it is
// shared with every other page of this browser; the tab itself is closed by
// CloseTarget, and the browser by Process.Close.
// Close ends what this page set up on the browser. It leaves the connection
// open: every page of this Firefox shares it.
//
// A run gives each hunt a page of its own on the same tab. The intercept the
// last one's MOCK made stayed on the tab, and its rules went on answering:
// a hunt that mocked the quotes API made every hunt after it, in the same
// Firefox, read the mocked quotes. Over CDP each page has a connection of its
// own, and closing it ends its interception.
func (p *BiDiPage) Close() error {
	if p.release != nil {
		defer func() {
			p.release()
			p.release = nil
		}()
	}
	ctx, cancel := context.WithTimeout(context.Background(), mockAnswerTimeout)
	defer cancel()
	var err error
	if p.mockSub != nil {
		// The intercept goes first, and the listener after it: a request the
		// browser blocked in between had nobody to send it on, and the page
		// waited for it until it closed. With no rule left, answerBlocked
		// sends on whatever is still blocked.
		p.mocks.clear()
		err = bidi.RemoveIntercept(ctx, p.conn, p.intercept)
		p.mockSub.Close()
		_ = bidi.Unsubscribe(ctx, p.conn, p.mockSubID)
		p.mockSub, p.intercept, p.mockSubID = nil, "", ""
	}
	_ = bidi.Unsubscribe(ctx, p.conn, p.netSub)
	_ = bidi.RemovePreloadScript(ctx, p.conn, p.preload)
	p.netSub, p.preload = "", ""
	return err
}
