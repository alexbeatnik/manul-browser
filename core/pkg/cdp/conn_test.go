package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// startMockCDP spins up a local WebSocket endpoint that echoes JSON-RPC
// requests back as responses and lets tests inject CDP events.
func startMockCDP(t *testing.T) (wsURL string, eventsIn chan<- json.RawMessage, stop func()) {
	t.Helper()
	upgrader := websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 1024,
	}
	events := make(chan json.RawMessage, 16)
	var (
		mu       sync.Mutex
		liveConn *websocket.Conn
		// writeMu: an event and a reply are written from two goroutines, and
		// a websocket takes one writer at a time.
		writeMu sync.Mutex
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		mu.Lock()
		liveConn = conn
		mu.Unlock()

		go func() {
			for ev := range events {
				mu.Lock()
				c := liveConn
				mu.Unlock()
				if c == nil {
					return
				}
				writeMu.Lock()
				_ = c.WriteMessage(websocket.TextMessage, ev)
				writeMu.Unlock()
			}
		}()

		for {
			_, msg, err := conn.ReadMessage()
			if err != nil {
				mu.Lock()
				liveConn = nil
				mu.Unlock()
				return
			}
			var req msgReq
			if err := json.Unmarshal(msg, &req); err != nil {
				continue
			}
			resp := msgResp{ID: req.ID, Result: json.RawMessage(`{"ok":true}`)}
			b, _ := json.Marshal(resp)
			writeMu.Lock()
			_ = conn.WriteMessage(websocket.TextMessage, b)
			writeMu.Unlock()
		}
	}))

	wsURL = "ws" + strings.TrimPrefix(srv.URL, "http")
	stop = func() {
		close(events)
		srv.Close()
	}
	return wsURL, events, stop
}

func TestConn_CallReturnsResult(t *testing.T) {
	wsURL, _, stop := startMockCDP(t)
	defer stop()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := DialTarget(ctx, wsURL)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	res, err := c.Call(ctx, "Test.method", nil)
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if string(res) != `{"ok":true}` {
		t.Fatalf("unexpected result: %s", string(res))
	}
}

func TestConn_ParallelCallsUniqueIDs(t *testing.T) {
	wsURL, _, stop := startMockCDP(t)
	defer stop()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := DialTarget(ctx, wsURL)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	const N = 64
	var wg sync.WaitGroup
	errs := make(chan error, N)
	for i := 0; i < N; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.Call(ctx, "Test.method", nil); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("call err: %v", err)
	}
}

func TestConn_SubscribeReceivesEvents(t *testing.T) {
	wsURL, events, stop := startMockCDP(t)
	defer stop()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := DialTarget(ctx, wsURL)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	sub := c.Subscribe()
	defer sub.Close()

	// Give the connection a moment to be live on the server side.
	time.Sleep(50 * time.Millisecond)
	events <- json.RawMessage(`{"method":"Test.event","params":{"k":"v"}}`)

	select {
	case ev, ok := <-sub.C():
		if !ok {
			t.Fatalf("subscription closed unexpectedly")
		}
		if ev.Method != "Test.event" {
			t.Fatalf("unexpected event method: %s", ev.Method)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("did not receive event")
	}
}

func TestConn_SubscriptionCloseIdempotent(t *testing.T) {
	wsURL, _, stop := startMockCDP(t)
	defer stop()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := DialTarget(ctx, wsURL)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	sub := c.Subscribe()
	sub.Close()
	sub.Close() // must not panic
}

func TestConn_CloseUnblocksSubscribers(t *testing.T) {
	wsURL, _, stop := startMockCDP(t)
	defer stop()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := DialTarget(ctx, wsURL)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	sub := c.Subscribe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range sub.C() {
		}
	}()

	_ = c.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("subscriber did not exit after Close()")
	}
}

func TestConn_CloseIsIdempotent(t *testing.T) {
	wsURL, _, stop := startMockCDP(t)
	defer stop()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := DialTarget(ctx, wsURL)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	if err := c.Close(); err != nil {
		t.Fatalf("first close: %v", err)
	}
	// Second close must not panic and must return without error.
	if err := c.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
}

func TestConn_ParentCtxCancelTearsDownConn(t *testing.T) {
	wsURL, _, stop := startMockCDP(t)
	defer stop()

	parent, cancel := context.WithCancel(context.Background())
	c, err := DialTarget(parent, wsURL)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	cancel()

	// Pending Call must observe connection closure.
	_, err = c.Call(context.Background(), "Test.method", nil)
	if err == nil {
		t.Fatalf("expected error after parent cancel")
	}
}

// scriptedCDP is a CDP endpoint that records every call, answers the methods
// it was given results for (anything else gets `{}`), and can push events.
type scriptedCDP struct {
	t       *testing.T
	results map[string]string
	// beforeReply, if set, runs before a call is answered — where Chrome
	// sends the events a command announces.
	beforeReply func(method string)

	mu    sync.Mutex
	calls []scriptedCall
	conn  *websocket.Conn
}

type scriptedCall struct {
	Method string
	Params json.RawMessage
}

func startScriptedCDP(t *testing.T, results map[string]string) (*scriptedCDP, *Conn, context.Context) {
	t.Helper()
	s := &scriptedCDP{t: t, results: results}
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		s.mu.Lock()
		s.conn = conn
		s.mu.Unlock()
		for {
			_, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var req struct {
				ID     int64           `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if err := json.Unmarshal(msg, &req); err != nil {
				continue
			}
			result := json.RawMessage(`{}`)
			if r, ok := s.results[req.Method]; ok {
				result = json.RawMessage(r)
			}
			if s.beforeReply != nil {
				s.beforeReply(req.Method)
			}
			b, _ := json.Marshal(msgResp{ID: req.ID, Result: result})
			s.mu.Lock()
			s.calls = append(s.calls, scriptedCall{req.Method, req.Params})
			_ = conn.WriteMessage(websocket.TextMessage, b)
			s.mu.Unlock()
		}
	}))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	c, err := DialTarget(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return s, c, ctx
}

// push sends an event to the client.
func (s *scriptedCDP) push(event string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.conn.WriteMessage(websocket.TextMessage, []byte(event)); err != nil {
		s.t.Errorf("push: %v", err)
	}
}

func (s *scriptedCDP) methods() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := make([]string, 0, len(s.calls))
	for _, c := range s.calls {
		names = append(names, c.Method)
	}
	return strings.Join(names, ",")
}

// await waits for a call to method and decodes its params into out.
func (s *scriptedCDP) await(method string, out any) {
	s.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		for _, c := range s.calls {
			if c.Method == method {
				s.mu.Unlock()
				if err := json.Unmarshal(c.Params, out); err != nil {
					s.t.Fatalf("%s params: %v", method, err)
				}
				return
			}
		}
		s.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	s.t.Fatalf("%s was never called; saw %s", method, s.methods())
}

// DOM.requestNode only answers once the DOM agent has been handed the
// document, which nothing in this package does — so it returned node 0 and
// every UPLOAD failed with "Could not find node with given id". The input is
// addressed by the object id the evaluate already produced.
func TestSetFileInput_AddressesTheInputByObjectID(t *testing.T) {
	s, c, ctx := startScriptedCDP(t, map[string]string{
		"Runtime.evaluate": `{"result":{"type":"object","objectId":"obj-7"}}`,
	})

	if err := c.SetFileInput(ctx, 3, "/html/body/input[1]", []string{`C:\tmp\a.txt`}); err != nil {
		t.Fatalf("SetFileInput: %v", err)
	}
	if got := s.methods(); got != "Runtime.evaluate,DOM.setFileInputFiles" {
		t.Errorf("calls = %s", got)
	}
	var sent struct {
		ObjectID string   `json:"objectId"`
		Files    []string `json:"files"`
	}
	s.await("DOM.setFileInputFiles", &sent)
	if sent.ObjectID != "obj-7" || len(sent.Files) != 1 || sent.Files[0] != `C:\tmp\a.txt` {
		t.Errorf("setFileInputFiles params = %+v", sent)
	}
}

// Nothing listened for a dialog, and a dialog blocks the page: the click that
// opened an alert never returned, and the session with it.
func TestAcceptDialogs_AnswersWhatThePageOpens(t *testing.T) {
	s, c, ctx := startScriptedCDP(t, nil)

	if err := AcceptDialogs(ctx, c); err != nil {
		t.Fatalf("AcceptDialogs: %v", err)
	}
	// Chrome only announces dialogs to a client that enabled the Page domain.
	if got := s.methods(); got != "Page.enable" {
		t.Fatalf("calls = %s", got)
	}

	s.push(`{"method":"Page.javascriptDialogOpening","params":{"type":"prompt","message":"Name?","defaultPrompt":"Ada"}}`)

	var answer struct {
		Accept     bool   `json:"accept"`
		PromptText string `json:"promptText"`
	}
	s.await("Page.handleJavaScriptDialog", &answer)
	if !answer.Accept || answer.PromptText != "Ada" {
		t.Errorf("answer = %+v, want accepted with the prompt's default", answer)
	}
}

func TestOnRequestPaused_HandsOverTheRequestAndFulfilsIt(t *testing.T) {
	s, c, ctx := startScriptedCDP(t, nil)

	paused := make(chan PausedRequest, 1)
	OnRequestPaused(c, func(req PausedRequest) { paused <- req })
	if err := InterceptRequests(ctx, c, []string{"*/api/users"}); err != nil {
		t.Fatalf("InterceptRequests: %v", err)
	}
	var enabled struct {
		Patterns []struct {
			URLPattern   string `json:"urlPattern"`
			RequestStage string `json:"requestStage"`
		} `json:"patterns"`
	}
	s.await("Fetch.enable", &enabled)
	if len(enabled.Patterns) != 1 || enabled.Patterns[0].URLPattern != "*/api/users" || enabled.Patterns[0].RequestStage != "Request" {
		t.Errorf("Fetch.enable patterns = %+v", enabled.Patterns)
	}
	// A cached response never becomes a request, so it could not be paused.
	var cache struct {
		CacheDisabled bool `json:"cacheDisabled"`
	}
	s.await("Network.setCacheDisabled", &cache)
	if !cache.CacheDisabled {
		t.Error("the cache was left on")
	}

	s.push(`{"method":"Fetch.requestPaused","params":{"requestId":"req-1","request":{"url":"https://x.test/api/users","method":"GET","headers":{"Origin":"https://x.test"}}}}`)

	var req PausedRequest
	select {
	case req = <-paused:
	case <-time.After(3 * time.Second):
		t.Fatal("the paused request was never handed over")
	}
	if req.ID != "req-1" || req.Method != "GET" || req.URL != "https://x.test/api/users" || req.Headers["Origin"] != "https://x.test" {
		t.Errorf("paused request = %+v", req)
	}

	if err := FulfillRequest(ctx, c, req.ID, 200, [][2]string{{"Content-Type", "application/json"}}, []byte(`{"ok":1}`)); err != nil {
		t.Fatalf("FulfillRequest: %v", err)
	}
	var fulfilled struct {
		RequestID       string              `json:"requestId"`
		ResponseCode    int                 `json:"responseCode"`
		ResponseHeaders []map[string]string `json:"responseHeaders"`
		Body            string              `json:"body"`
	}
	s.await("Fetch.fulfillRequest", &fulfilled)
	// The body travels base64-encoded: {"ok":1}.
	if fulfilled.RequestID != "req-1" || fulfilled.ResponseCode != 200 || fulfilled.Body != "eyJvayI6MX0=" ||
		len(fulfilled.ResponseHeaders) != 1 || fulfilled.ResponseHeaders[0]["name"] != "Content-Type" {
		t.Errorf("fulfilment = %+v", fulfilled)
	}
}

// Chrome answers Page.navigate successfully for a page it could not load and
// reports the failure in the reply. Unread, a NAVIGATE to a host that does not
// resolve passed, and the hunt carried on against chrome-error://.
func TestNavigate_ReportsWhatChromeCouldNotLoad(t *testing.T) {
	for reply, wantErr := range map[string]string{
		`{"frameId":"F1","loaderId":"L1"}`:                           "",
		`{"frameId":"F1","errorText":"net::ERR_NAME_NOT_RESOLVED"}`:  "net::ERR_NAME_NOT_RESOLVED",
		`{"frameId":"F1","errorText":"net::ERR_CONNECTION_REFUSED"}`: "net::ERR_CONNECTION_REFUSED",
		// Became a download, or a Chrome that does not say whether it did.
		`{"frameId":"F1","loaderId":"L1","errorText":"net::ERR_ABORTED","isDownload":true}`: "",
		`{"frameId":"F1","loaderId":"L1","errorText":"net::ERR_ABORTED"}`:                   "",
		// The app refused it, or the server sent no page. It passed, with the
		// page still where it was (found testing Krok).
		`{"frameId":"F1","loaderId":"L1","errorText":"net::ERR_ABORTED","isDownload":false}`: "net::ERR_ABORTED",
	} {
		_, c, ctx := startScriptedCDP(t, map[string]string{"Page.navigate": reply})
		err := Navigate(ctx, c, "https://example.test/")
		switch {
		case wantErr == "" && err != nil:
			t.Errorf("%s: unexpected error %v", reply, err)
		case wantErr != "" && (err == nil || !strings.Contains(err.Error(), wantErr)):
			t.Errorf("%s: want an error naming %s, got %v", reply, wantErr, err)
		}
	}
}

// Pressed without a move, Chrome delivers mouseenter in the middle of the
// press, and a link that replaces itself on mouseenter lost the click. Every
// click starts by moving the pointer, as BiDi's action sequence does.
func TestClicks_MoveThePointerBeforePressing(t *testing.T) {
	for name, click := range map[string]func(context.Context, *Conn, float64, float64) error{
		"Click": Click, "DoubleClick": DoubleClick, "RightClick": RightClick,
	} {
		s, c, ctx := startScriptedCDP(t, nil)
		if err := click(ctx, c, 10, 20); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		s.mu.Lock()
		var types []string
		for _, call := range s.calls {
			var p struct {
				Type string `json:"type"`
			}
			_ = json.Unmarshal(call.Params, &p)
			types = append(types, p.Type)
		}
		s.mu.Unlock()
		if len(types) < 3 || types[0] != "mouseMoved" || types[1] != "mousePressed" {
			t.Errorf("%s dispatched %v; want mouseMoved before mousePressed", name, types)
		}
	}
}

// A browser that goes away — restarted under an attached session — closes the
// socket from its end. The next call wrote to it and failed with "cdp write:
// … use of closed network connection", which nothing that recovers from a lost
// browser recognised: manul-mcp ran every step after that into the same
// error. It is a closed connection, and says so.
func TestConn_ACallAfterTheBrowserWentAwaySaysTheConnectionClosed(t *testing.T) {
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		_ = conn.Close()
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := DialTarget(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	deadline := time.Now().Add(2 * time.Second)
	for c.ctx.Err() == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	_, err = c.Call(ctx, "Runtime.evaluate", nil)
	if err == nil || !strings.Contains(err.Error(), "cdp connection closed") {
		t.Fatalf("want a closed connection, got %v", err)
	}
}

// The error names why the browser let go of the connection. The read loop knew
// and said nothing, and the call after it wrote to the dead socket: "use of
// closed network connection" was all two lost runs of an Electron app left
// behind (found testing Krok).
func TestConn_AClosedConnectionSaysWhy(t *testing.T) {
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		_ = conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseGoingAway, "the target is gone"), time.Now().Add(time.Second))
		_ = conn.Close()
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := DialTarget(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	<-c.ctx.Done()
	_, err = c.Call(ctx, "Runtime.evaluate", nil)
	if err == nil || !strings.Contains(err.Error(), "cdp connection closed") || !strings.Contains(err.Error(), "the target is gone") {
		t.Fatalf("want a closed connection and why, got %v", err)
	}
}

// A browser that takes commands and never answers — a page stuck in a script,
// or the browser hung. A call whose context has no deadline of its own waited
// for ever: manul run sat more than seven minutes on a hung Chrome and wrote
// nothing (found testing Freetter). It now waits ResponseTimeout and fails
// saying the browser did not answer; a call with a deadline keeps it.
func TestConn_ABrowserThatNeverAnswersFailsTheCall(t *testing.T) {
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")

	defer SetResponseTimeout(ResponseTimeout())
	SetResponseTimeout(150 * time.Millisecond)
	dialCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ctx := dialCtx
	c, err := DialTarget(ctx, url)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	start := time.Now()
	_, err = c.Call(context.Background(), "Runtime.evaluate", nil)
	if err == nil || !strings.Contains(err.Error(), "the browser did not answer Runtime.evaluate in 150ms") {
		t.Fatalf("want the browser not answering, got %v", err)
	}
	if waited := time.Since(start); waited > 2*time.Second {
		t.Errorf("waited %v", waited)
	}

	// A deadline of the caller's own is the caller's: a NAVIGATE under a
	// nav_timeout longer than ResponseTimeout waits it out. (On a fresh
	// connection: c has gone quiet, and a quiet one waits quietWait.)
	fresh, err := DialTarget(ctx, url)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer fresh.Close()
	own, cancelOwn := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancelOwn()
	start = time.Now()
	_, err = fresh.Call(own, "Runtime.evaluate", nil)
	if err == nil || time.Since(start) < 350*time.Millisecond {
		t.Errorf("a call with its own deadline returned after %v: %v", time.Since(start), err)
	}
}

// After one call went unanswered, the next waits quietWait, not the whole
// timeout again: the screenshot and the close after a step failed on a hung
// page waited it out each. A message from the browser ends that.
func TestConn_AQuietBrowserIsNotWaitedOutTwice(t *testing.T) {
	upgrader := websocket.Upgrader{}
	speak := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		go func() {
			for range speak {
				_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"method":"Runtime.consoleAPICalled","params":{}}`))
			}
		}()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	defer close(speak)
	url := "ws" + strings.TrimPrefix(srv.URL, "http")

	defer SetResponseTimeout(ResponseTimeout())
	SetResponseTimeout(600 * time.Millisecond)
	defer func(d time.Duration) { quietWait = d }(quietWait)
	quietWait = 50 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := DialTarget(ctx, url)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	waited := func() time.Duration {
		start := time.Now()
		if _, err := c.Call(context.Background(), "Runtime.evaluate", nil); !errors.Is(err, ErrNoAnswer) {
			t.Fatalf("want ErrNoAnswer, got %v", err)
		}
		return time.Since(start)
	}
	if d := waited(); d < 550*time.Millisecond {
		t.Errorf("the first call waited only %v", d)
	}
	if d := waited(); d > 400*time.Millisecond {
		t.Errorf("the second call waited %v, as long as the first", d)
	}
	speak <- struct{}{}
	time.Sleep(100 * time.Millisecond)
	if d := waited(); d < 550*time.Millisecond {
		t.Errorf("after the browser spoke a call waited only %v", d)
	}
}

// A result that does not decode is an error, not a nil value with a nil
// error: CallFunctionOn's caller took nothing for an answer.
func TestCallFunctionOn_AResultThatDoesNotDecodeIsAnError(t *testing.T) {
	_, c, ctx := startScriptedCDP(t, map[string]string{"Runtime.evaluate": `[1, 2]`})
	v, err := CallFunctionOn(ctx, c, "() => 1", nil)
	if err == nil {
		t.Fatalf("got %v and no error", v)
	}
}

// A browser that takes the connection for its endpoint and never answers
// fails the request after the response timeout. It was waited for for ever:
// a Chrome that never answered /json/version held a run for two and a half
// hours, with no error.
func TestDiscovery_ABrowserThatNeverAnswersIsNotWaitedForForEver(t *testing.T) {
	defer SetResponseTimeout(ResponseTimeout())
	SetResponseTimeout(150 * time.Millisecond)

	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	defer srv.Close()
	defer close(release)

	for name, ask := range map[string]func() error{
		"/json/version": func() error { _, err := BrowserWSURL(context.Background(), srv.URL); return err },
		"/json/list":    func() error { _, err := ListTargets(context.Background(), srv.URL); return err },
	} {
		started := time.Now()
		done := make(chan error, 1)
		go func() { done <- ask() }()
		select {
		case err := <-done:
			if !errors.Is(err, ErrNoAnswer) {
				t.Errorf("%s: %v, want ErrNoAnswer", name, err)
			}
			if waited := time.Since(started); waited > 2*time.Second {
				t.Errorf("%s: waited %s", name, waited)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: still waiting after 5s", name)
		}
	}
}

// A response whose address has a query matches the pattern of its path:
// '/api/users' waited out its timeout for '/api/users?page=2'.
func TestWaitForResponse_MatchesAnAddressWithAQuery(t *testing.T) {
	wsURL, events, stop := startMockCDP(t)
	defer stop()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := DialTarget(ctx, wsURL)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	done := make(chan error, 1)
	go func() { done <- WaitForResponse(ctx, c, "/api/users", 2*time.Second) }()
	deadline := time.Now().Add(2 * time.Second)
	for {
		c.subsMu.Lock()
		n := len(c.eventSubs)
		c.subsMu.Unlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the wait never started listening")
		}
		time.Sleep(10 * time.Millisecond)
	}
	events <- json.RawMessage(`{"method":"Network.responseReceived","params":{"response":{"url":"https://x.test/api/users?page=2"}}}`)
	if err := <-done; err != nil {
		t.Fatalf("wait: %v", err)
	}
}
