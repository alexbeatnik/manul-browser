package record

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
)

func TestEventToDSL(t *testing.T) {
	tests := []struct {
		ev   Event
		want string
	}{
		{Event{Type: "click", Data: map[string]interface{}{"target": "Login", "tag": "BUTTON"}}, "Click the 'Login' button"},
		{Event{Type: "click", Data: map[string]interface{}{"target": "Home", "tag": "A"}}, "Click the 'Home' link"},
		{Event{Type: "fill", Data: map[string]interface{}{"target": "Email", "value": "a@b.com"}}, "Fill 'Email' field with 'a@b.com'"},
		{Event{Type: "press", Data: map[string]interface{}{"key": "Enter"}}, "PRESS Enter"},
		{Event{Type: "press", Data: map[string]interface{}{"key": "Escape"}}, "PRESS Escape"},
		{Event{Type: "unknown", Data: map[string]interface{}{}}, ""},
		{Event{Type: "click", Data: map[string]interface{}{"target": "Submit", "tag": "INPUT"}}, "Click the 'Submit' button"},
		{Event{Type: "click", Data: map[string]interface{}{"target": "About Us", "tag": "A"}}, "Click the 'About Us' link"},
	}
	for _, tt := range tests {
		got := eventToDSL(tt.ev)
		if got != tt.want {
			t.Fatalf("eventToDSL(%+v) = %q, want %q", tt.ev, got, tt.want)
		}
	}
}

func TestBuildHunt(t *testing.T) {
	url := "https://example.com"
	events := []Event{
		{Type: "click", Data: map[string]interface{}{"target": "Login", "tag": "BUTTON"}},
		{Type: "fill", Data: map[string]interface{}{"target": "Email", "value": "a@b.com"}},
	}
	hunt := buildHunt(url, events)
	if !strings.Contains(hunt, "NAVIGATE to https://example.com") {
		t.Fatal("missing NAVIGATE")
	}
	if !strings.Contains(hunt, "Click the 'Login' button") {
		t.Fatal("missing click action")
	}
	if !strings.Contains(hunt, "Fill 'Email' field with 'a@b.com'") {
		t.Fatal("missing fill action")
	}
}

func TestBuildHunt_NoEvents(t *testing.T) {
	hunt := buildHunt("https://empty.com", nil)
	if !strings.Contains(hunt, "NAVIGATE to https://empty.com") {
		t.Fatal("missing NAVIGATE")
	}
	if !strings.Contains(hunt, "DONE.") {
		t.Fatal("missing DONE")
	}
	// Should only have STEP 1 (NAVIGATE) and no other steps
	c := strings.Count(hunt, "STEP")
	if c != 1 {
		t.Fatalf("expected 1 STEP for empty events, got %d", c)
	}
}

func TestBuildHunt_DeduplicatesFills(t *testing.T) {
	events := []Event{
		{Type: "fill", Data: map[string]interface{}{"target": "Email", "value": "first"}},
		{Type: "fill", Data: map[string]interface{}{"target": "Email", "value": "second"}},
	}
	hunt := buildHunt("https://example.com", events)
	c := strings.Count(hunt, "Fill 'Email'")
	if c != 1 {
		t.Fatalf("expected 1 Fill 'Email' after dedup, got %d", c)
	}
}

func TestBuildHunt_PreservesOrder(t *testing.T) {
	events := []Event{
		{Type: "click", Data: map[string]interface{}{"target": "A", "tag": "BUTTON"}},
		{Type: "click", Data: map[string]interface{}{"target": "B", "tag": "BUTTON"}},
		{Type: "click", Data: map[string]interface{}{"target": "C", "tag": "BUTTON"}},
	}
	hunt := buildHunt("https://example.com", events)
	idxA := strings.Index(hunt, "Click the 'A' button")
	idxB := strings.Index(hunt, "Click the 'B' button")
	idxC := strings.Index(hunt, "Click the 'C' button")
	if idxA == -1 || idxB == -1 || idxC == -1 {
		t.Fatal("missing expected actions")
	}
	if !(idxA < idxB && idxB < idxC) {
		t.Fatal("actions not in expected order")
	}
}

func TestBuildHunt_MixedEvents(t *testing.T) {
	events := []Event{
		{Type: "click", Data: map[string]interface{}{"target": "Login", "tag": "BUTTON"}},
		{Type: "fill", Data: map[string]interface{}{"target": "Email", "value": "a@b.com"}},
		{Type: "press", Data: map[string]interface{}{"key": "Enter"}},
		{Type: "click", Data: map[string]interface{}{"target": "Submit", "tag": "BUTTON"}},
	}
	hunt := buildHunt("https://example.com", events)
	checks := []string{
		"Click the 'Login' button",
		"Fill 'Email' field with 'a@b.com'",
		"PRESS Enter",
		"Click the 'Submit' button",
	}
	for _, check := range checks {
		if !strings.Contains(hunt, check) {
			t.Fatalf("missing action: %s", check)
		}
	}
}

func TestBuildHunt_SkipsUnknownEvents(t *testing.T) {
	events := []Event{
		{Type: "click", Data: map[string]interface{}{"target": "Login", "tag": "BUTTON"}},
		{Type: "scroll", Data: map[string]interface{}{"direction": "down"}},
		{Type: "press", Data: map[string]interface{}{"key": "Enter"}},
	}
	hunt := buildHunt("https://example.com", events)
	if strings.Contains(hunt, "scroll") {
		t.Fatal("unknown event type should not appear in hunt")
	}
}

// Typing "admin" arrives as five input events. The recording has to say
// "admin", not the "a" the first of them carried.
func TestBuildHunt_KeepsTheLastValueTyped(t *testing.T) {
	var events []Event
	for _, v := range []string{"a", "ad", "adm", "admi", "admin"} {
		events = append(events, Event{Type: "fill", Data: map[string]interface{}{"target": "Username", "value": v}})
	}
	events = append(events,
		Event{Type: "click", Data: map[string]interface{}{"target": "Next", "tag": "BUTTON"}},
		Event{Type: "fill", Data: map[string]interface{}{"target": "Username", "value": "root"}},
	)

	hunt := buildHunt("https://example.com", events)
	want := "STEP 2:\n    Fill 'Username' field with 'admin'\n\n" +
		"STEP 3:\n    Click the 'Next' button\n\n" +
		"STEP 4:\n    Fill 'Username' field with 'root'\n"
	if !strings.Contains(hunt, want) {
		t.Fatalf("recording does not replay what was typed:\n%s", hunt)
	}
}

// What the recorder writes reads back as what was done. A value ending in an
// apostrophe lost it between single quotes, and a text area's line break
// split the step in two, the second half not a command.
func TestBuildHunt_ReadsBackAsRecorded(t *testing.T) {
	events := []Event{
		{Type: "click", Data: map[string]any{"target": "Don't save", "tag": "BUTTON"}},
		{Type: "fill", Data: map[string]any{"target": "Name", "value": "O'Brien"}},
		{Type: "fill", Data: map[string]any{"target": "Note", "value": "ends with '"}},
		{Type: "fill", Data: map[string]any{"target": "The Boys' Club", "value": "Ada"}},
		{Type: "fill", Data: map[string]any{"target": "Bio", "value": "line one\nline two"}},
	}
	h, err := dsl.Parse(strings.NewReader(buildHunt("http://x.test/", events)))
	if err != nil {
		t.Fatal(err)
	}
	type step struct{ typ, target, value string }
	want := []step{
		{"NAVIGATE", "", ""},
		{"CLICK", "Don't save", ""},
		{"FILL", "Name", "O'Brien"},
		{"FILL", "Note", "ends with '"},
		{"FILL", "The Boys' Club", "Ada"},
		{"FILL", "Bio", "line one line two"},
	}
	if len(h.Commands) != len(want) {
		t.Fatalf("got %d commands, want %d: %+v", len(h.Commands), len(want), h.Commands)
	}
	for i, w := range want {
		c := h.Commands[i]
		if string(c.Type) != w.typ || c.Target != w.target || c.Value != w.value {
			t.Errorf("step %d: %s %q %q, want %s %q %q", i, c.Type, c.Target, c.Value, w.typ, w.target, w.value)
		}
	}
}

// The wait for Enter ends with the run. It read on after a cancelled run.
func TestWaitForEnter_EndsWithTheContext(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- waitForEnter(ctx, r) }()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting for Enter after the run ended")
	}
	if err := waitForEnter(context.Background(), strings.NewReader("\n")); err != nil {
		t.Errorf("Enter: %v", err)
	}
}
