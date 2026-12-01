package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alexbeatnik/manul-browser/core/pkg/runtime"
)

func TestPageState_ReadsTitleAndURL(t *testing.T) {
	sess := newTestSession(&runtime.MockPage{URL: "https://example.com/watch", Title: "A Video — Example"})
	ps, err := sess.PageState(context.Background())
	if err != nil {
		t.Fatalf("PageState failed: %v", err)
	}
	if ps.URL != "https://example.com/watch" {
		t.Errorf("URL not read: %q", ps.URL)
	}
	if ps.Title != "A Video — Example" {
		t.Errorf("Title not read: %q", ps.Title)
	}
}

func TestPageState_OnClosedSession(t *testing.T) {
	sess := newTestSession(&runtime.MockPage{URL: "https://example.com"})
	_ = sess.Close()
	if _, err := sess.PageState(context.Background()); err == nil {
		t.Errorf("expected error on closed session")
	}
}

func TestDiffPageState(t *testing.T) {
	// No change → empty report.
	same := PageState{Title: "T", URL: "u"}
	if got := DiffPageState(same, same); got != "" {
		t.Errorf("expected empty diff for identical state, got %q", got)
	}

	// URL change is surfaced.
	got := DiffPageState(
		PageState{Title: "Results", URL: "https://x/results"},
		PageState{Title: "Video", URL: "https://x/watch"},
	)
	if !strings.Contains(got, "results") || !strings.Contains(got, "watch") {
		t.Errorf("url change not reported: %q", got)
	}
	if !strings.Contains(got, "Results") || !strings.Contains(got, "Video") {
		t.Errorf("title change not reported: %q", got)
	}
}

// TestAlive covers the dead-Chrome detection an embedding app relies on to
// know when its cached Session must be reconnected: alive while the endpoint
// answers, dead once Chrome is gone (user closed the window), and never alive
// without an endpoint or after Close.
func TestAlive(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/json/version" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))

	sess := newTestSession(&runtime.MockPage{URL: "https://example.com"})
	if sess.Alive(context.Background()) {
		t.Errorf("session without an endpoint must not be alive")
	}

	sess.endpoint = srv.URL
	if !sess.Alive(context.Background()) {
		t.Errorf("expected alive while endpoint %s answers", srv.URL)
	}

	srv.Close() // Chrome "exits": the endpoint stops answering
	if sess.Alive(context.Background()) {
		t.Errorf("expected dead once the endpoint stops answering")
	}
}

func TestAlive_ClosedSession(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	sess := newTestSession(&runtime.MockPage{URL: "https://example.com"})
	sess.endpoint = srv.URL
	_ = sess.Close()
	if sess.Alive(context.Background()) {
		t.Errorf("closed session must not be alive even with a live endpoint")
	}
}

func TestCDPReachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/json/version" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	if !cdpReachable(context.Background(), srv.URL) {
		t.Errorf("expected reachable for live server %s", srv.URL)
	}
	if cdpReachable(context.Background(), "http://127.0.0.1:1") {
		t.Errorf("expected unreachable for dead endpoint")
	}
}
