package browser

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alexbeatnik/manul-browser/core/pkg/bidi"
	"github.com/gorilla/websocket"
)

// startBiDiAnswering is a WebDriver BiDi endpoint that answers every command
// with success, session.new with a session.
func startBiDiAnswering(t *testing.T) string {
	t.Helper()
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var cmd struct {
				ID     int64  `json:"id"`
				Method string `json:"method"`
			}
			_ = json.Unmarshal(raw, &cmd)
			result := `{}`
			if cmd.Method == "session.new" {
				result = `{"sessionId":"s1","capabilities":{}}`
			}
			_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"success","id":`+itoa(cmd.ID)+`,"result":`+result+`}`))
		}
	}))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/session"
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

// The connection every page of one Firefox shares outlives the context that
// first asked for it. LaunchFirefox opened it with its own context, which
// bounds only the launch, and a caller's timeout ending — or the launch's
// context being cancelled — closed it for every page of the browser.
func TestSharedConn_OutlivesTheContextThatOpenedIt(t *testing.T) {
	endpoint := startBiDiAnswering(t)
	t.Cleanup(func() {
		sharedConnMu.Lock()
		if c, ok := sharedConns[endpoint]; ok {
			_ = c.Close()
			delete(sharedConns, endpoint)
		}
		sharedConnMu.Unlock()
	})

	ctx, cancel := context.WithCancel(context.Background())
	c, err := sharedConn(ctx, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	time.Sleep(100 * time.Millisecond)
	if c.Closed() {
		t.Fatal("cancelling the context that opened it closed the connection every page shares")
	}
	again, err := sharedConn(context.Background(), endpoint)
	if err != nil || again != c {
		t.Fatalf("the next page got %p (%v), not the shared %p", again, err, c)
	}
	if _, err := c.Call(context.Background(), "browsingContext.getTree", nil); err != nil {
		t.Errorf("the shared connection no longer answers: %v", err)
	}
}

// startBiDiRefusing is a Firefox that has its one session already: it leaves
// the first unanswered calls of session.new without an answer, and refuses
// the rest.
func startBiDiRefusing(t *testing.T, unanswered int32) string {
	t.Helper()
	var asked atomic.Int32
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var cmd struct {
				ID int64 `json:"id"`
			}
			_ = json.Unmarshal(raw, &cmd)
			if asked.Add(1) <= unanswered {
				continue
			}
			_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"error","id":`+itoa(cmd.ID)+`,"error":"session not created","message":"Maximum number of active sessions"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/session"
}

// A Firefox that did not answer session.new in time still made the session,
// and refused the next one. The refusal was not taken for a browser that does
// not answer, so a run did not launch it again and its hunt was not run
// (found retesting 0.2.2 on a busy machine). A Firefox another client has the
// session of is refused as before: launching again would not help there.
func TestSharedConn_ARefusalAfterAnUnansweredSessionIsNoAnswer(t *testing.T) {
	was := bidi.ResponseTimeout()
	bidi.SetResponseTimeout(100 * time.Millisecond)
	t.Cleanup(func() { bidi.SetResponseTimeout(was) })

	busy := startBiDiRefusing(t, 1)
	if _, err := sharedConn(context.Background(), busy); !Unanswered(err) {
		t.Fatalf("session.new with no answer: %v", err)
	}
	if _, err := sharedConn(context.Background(), busy); !Unanswered(err) || !strings.Contains(err.Error(), "Maximum number of active sessions") {
		t.Errorf("the refusal after it: %v", err)
	}

	taken := startBiDiRefusing(t, 0)
	if _, err := sharedConn(context.Background(), taken); err == nil || Unanswered(err) {
		t.Errorf("a Firefox another client drives: %v", err)
	}
}
