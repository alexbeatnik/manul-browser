package bidi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// sentCmd is one command the mock browser received.
type sentCmd struct {
	Method string
	Params json.RawMessage
}

// mockBrowser is a WebSocket endpoint that speaks enough BiDi to drive the
// client: it replies to commands from a scripted table and can push events.
//
// A result string starting with "!" is replied as a protocol error, which is
// how a test asks for the failure path.
type mockBrowser struct {
	srv     *httptest.Server
	events  chan json.RawMessage
	mu      sync.Mutex
	sent    []sentCmd
	results map[string]string
}

func startMockBrowser(t *testing.T, results map[string]string) *mockBrowser {
	t.Helper()
	m := &mockBrowser{
		events:  make(chan json.RawMessage, 16),
		results: results,
	}
	upgrader := websocket.Upgrader{ReadBufferSize: 1024, WriteBufferSize: 1024}
	var writeMu sync.Mutex

	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		go func() {
			for ev := range m.events {
				writeMu.Lock()
				_ = conn.WriteMessage(websocket.TextMessage, ev)
				writeMu.Unlock()
			}
		}()
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var in cmd
			if err := json.Unmarshal(raw, &in); err != nil {
				continue
			}
			params, _ := json.Marshal(in.Params)
			m.mu.Lock()
			m.sent = append(m.sent, sentCmd{Method: in.Method, Params: params})
			result, ok := m.results[in.Method]
			m.mu.Unlock()
			if !ok {
				result = "{}"
			}

			var reply []byte
			if strings.HasPrefix(result, "!") {
				reply, _ = json.Marshal(map[string]any{
					"type": "error", "id": in.ID,
					"error": "unknown command", "message": strings.TrimPrefix(result, "!"),
				})
			} else {
				reply = []byte(`{"type":"success","id":` + strconv.FormatInt(in.ID, 10) + `,"result":` + result + `}`)
			}
			writeMu.Lock()
			_ = conn.WriteMessage(websocket.TextMessage, reply)
			writeMu.Unlock()
		}
	}))
	t.Cleanup(func() {
		close(m.events)
		m.srv.Close()
	})
	return m
}

func (m *mockBrowser) wsURL() string {
	return "ws" + strings.TrimPrefix(m.srv.URL, "http")
}

// paramsFor returns the params of the first command with the given method.
func (m *mockBrowser) paramsFor(method string) map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.sent {
		if c.Method == method {
			var out map[string]any
			_ = json.Unmarshal(c.Params, &out)
			return out
		}
	}
	return nil
}

func (m *mockBrowser) methods() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.sent))
	for _, c := range m.sent {
		out = append(out, c.Method)
	}
	return out
}

// waitForMethod blocks until the mock has received the named command, so a
// test can push events only once the client is listening for them.
func waitForMethod(t *testing.T, m *mockBrowser, method string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, got := range m.methods() {
			if got == method {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s was never sent", method)
}

func dialMock(t *testing.T, m *mockBrowser) (*Conn, context.Context) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	c, err := Dial(ctx, m.wsURL())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, ctx
}

func TestConn_CallReturnsResult(t *testing.T) {
	m := startMockBrowser(t, map[string]string{"session.status": `{"ready":true}`})
	c, ctx := dialMock(t, m)

	res, err := c.Call(ctx, "session.status", nil)
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if !strings.Contains(string(res), `"ready":true`) {
		t.Fatalf("unexpected result: %s", res)
	}
}

// An error reply carries the same id as the command it answers. It must
// surface as an error rather than be routed to event subscribers or, worse,
// leave the caller waiting for a success that never comes.
func TestConn_CallSurfacesProtocolError(t *testing.T) {
	m := startMockBrowser(t, map[string]string{"browsingContext.navigate": "!no such frame"})
	c, ctx := dialMock(t, m)

	_, err := c.Call(ctx, "browsingContext.navigate", map[string]any{"context": "x"})
	if err == nil {
		t.Fatal("expected an error reply to fail the call")
	}
	if !strings.Contains(err.Error(), "no such frame") {
		t.Fatalf("error lost the message: %v", err)
	}
}

func TestConn_SubscribeReceivesEvents(t *testing.T) {
	m := startMockBrowser(t, nil)
	c, _ := dialMock(t, m)

	sub := c.Subscribe()
	defer sub.Close()

	m.events <- json.RawMessage(`{"type":"event","method":"network.responseCompleted","params":{"response":{"url":"https://example.com/api"}}}`)

	select {
	case ev := <-sub.C():
		if ev.Method != "network.responseCompleted" {
			t.Fatalf("unexpected event method %q", ev.Method)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("event never arrived")
	}
}

func TestConn_ClosedReportsTeardown(t *testing.T) {
	m := startMockBrowser(t, nil)
	c, _ := dialMock(t, m)

	if c.Closed() {
		t.Fatal("a live connection reported itself closed")
	}
	if err := c.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if !c.Closed() {
		t.Fatal("a closed connection reported itself live")
	}
	// Closed connections are what the browser backend keys its reconnect on,
	// so a second Close must stay harmless.
	if err := c.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
}

func TestNewSession_StoresSessionID(t *testing.T) {
	m := startMockBrowser(t, map[string]string{"session.new": `{"sessionId":"abc-123","capabilities":{}}`})
	c, ctx := dialMock(t, m)

	if err := NewSession(ctx, c); err != nil {
		t.Fatalf("session.new: %v", err)
	}
	if c.SessionID() != "abc-123" {
		t.Fatalf("session id = %q, want abc-123", c.SessionID())
	}
	// Commands must always carry a params object; Firefox rejects a bare
	// command outright.
	if p := m.paramsFor("session.new"); p == nil {
		t.Fatal("session.new was sent without params")
	} else if _, ok := p["capabilities"]; !ok {
		t.Fatalf("session.new params missing capabilities: %v", p)
	}
}

// As over CDP: a call after the browser closed the socket says the connection
// closed, not "use of closed network connection".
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
	c, err := Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	deadline := time.Now().Add(2 * time.Second)
	for !c.Closed() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	_, err = c.Call(ctx, "session.status", nil)
	if err == nil || !strings.Contains(err.Error(), "bidi connection closed") {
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
	c, err := Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	<-c.ctx.Done()
	_, err = c.Call(ctx, "session.status", nil)
	if err == nil || !strings.Contains(err.Error(), "bidi connection closed") || !strings.Contains(err.Error(), "the target is gone") {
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
	c, err := Dial(ctx, url)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	start := time.Now()
	_, err = c.Call(context.Background(), "script.evaluate", nil)
	if err == nil || !strings.Contains(err.Error(), "the browser did not answer script.evaluate in 150ms") {
		t.Fatalf("want the browser not answering, got %v", err)
	}
	if waited := time.Since(start); waited > 2*time.Second {
		t.Errorf("waited %v", waited)
	}

	// A deadline of the caller's own is the caller's: a NAVIGATE under a
	// nav_timeout longer than ResponseTimeout waits it out. (On a fresh
	// connection: c has gone quiet, and a quiet one waits quietWait.)
	fresh, err := Dial(ctx, url)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer fresh.Close()
	own, cancelOwn := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancelOwn()
	start = time.Now()
	_, err = fresh.Call(own, "script.evaluate", nil)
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
				_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"event","method":"log.entryAdded","params":{}}`))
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
	c, err := Dial(ctx, url)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	waited := func() time.Duration {
		start := time.Now()
		if _, err := c.Call(context.Background(), "script.evaluate", nil); !errors.Is(err, ErrNoAnswer) {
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
