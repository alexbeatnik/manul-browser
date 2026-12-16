package browser

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// recordingBiDi is a WebDriver BiDi endpoint that answers what a page sends
// and records the methods. When asked to remove an intercept it first
// reports a request the intercept blocked, as a browser does for one blocked
// just before.
type recordingBiDi struct {
	mu      sync.Mutex
	methods []string
}

func (r *recordingBiDi) saw(method string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, m := range r.methods {
		if m == method {
			return true
		}
	}
	return false
}

func startRecordingBiDi(t *testing.T) (string, *recordingBiDi) {
	t.Helper()
	rec := &recordingBiDi{}
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		conn, err := upgrader.Upgrade(w, req, nil)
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
			rec.mu.Lock()
			rec.methods = append(rec.methods, cmd.Method)
			rec.mu.Unlock()
			result := `{}`
			switch cmd.Method {
			case "session.new":
				result = `{"sessionId":"s1","capabilities":{}}`
			case "session.subscribe":
				result = `{"subscription":"sub-` + itoa(cmd.ID) + `"}`
			case "script.addPreloadScript":
				result = `{"script":"pre-1"}`
			case "network.addIntercept":
				result = `{"intercept":"i1"}`
			case "network.removeIntercept":
				_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"event","method":"network.beforeRequestSent","params":{"context":"c1","isBlocked":true,"intercepts":["i1"],"request":{"request":"r1","url":"https://shop.test/x","method":"GET","headers":[]}}}`))
			}
			_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"success","id":`+itoa(cmd.ID)+`,"result":`+result+`}`))
		}
	}))
	t.Cleanup(srv.Close)
	endpoint := "ws" + strings.TrimPrefix(srv.URL, "http") + "/session"
	t.Cleanup(func() {
		sharedConnMu.Lock()
		if c, ok := sharedConns[endpoint]; ok {
			_ = c.Close()
			delete(sharedConns, endpoint)
		}
		sharedConnMu.Unlock()
	})
	return endpoint, rec
}

// A request the browser blocked while a page with a MOCK was closing is
// sent on. Close stopped listening before it removed the intercept, and such
// a request was answered by nobody.
func TestBiDiPageClose_SendsOnWhatTheInterceptStillBlocked(t *testing.T) {
	endpoint, rec := startRecordingBiDi(t)
	ctx := context.Background()
	conn, err := sharedConn(ctx, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	page, err := newBiDiPage(ctx, conn, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if err := page.Mock(ctx, MockRule{Method: "GET", Pattern: "/cart", Body: []byte("{}")}); err != nil {
		t.Fatal(err)
	}
	if err := page.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for !rec.saw("network.continueRequest") {
		if time.Now().After(deadline) {
			t.Fatal("the request blocked while the page closed was never sent on")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A page takes away the subscription and the preload script it added when
// it opened. The connection is the browser's, and a page of a tab that
// outlives it left one more of each behind for every hunt.
func TestBiDiPageClose_TakesAwayWhatThePageAdded(t *testing.T) {
	endpoint, rec := startRecordingBiDi(t)
	ctx := context.Background()
	conn, err := sharedConn(ctx, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	page, err := newBiDiPage(ctx, conn, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if err := page.Close(); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"session.unsubscribe", "script.removePreloadScript"} {
		if !rec.saw(m) {
			t.Errorf("Close sent no %s", m)
		}
	}
}
