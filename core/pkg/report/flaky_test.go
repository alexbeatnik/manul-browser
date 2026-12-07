package report

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexbeatnik/manul-browser/core/pkg/explain"
)

// run_history.jsonl is read by other tools, and "flaky" is one of the statuses
// its contract lists. It was never written: nothing retried, so nothing could
// be flaky.
func TestAppendRunHistory_Statuses(t *testing.T) {
	dir := t.TempDir()
	results := []*explain.HuntResult{
		{HuntFile: "a.hunt", Success: true},
		{HuntFile: "b.hunt", Success: false},
		{HuntFile: "c.hunt", Success: true, SoftErrors: []string{"soft"}},
		{HuntFile: "d.hunt", Success: true, Flaky: true, Attempts: 2},
		{HuntFile: "e.hunt", Success: true, Flaky: true, Attempts: 3, SoftErrors: []string{"soft"}},
	}
	for _, r := range results {
		if err := AppendRunHistory(dir, r); err != nil {
			t.Fatal(err)
		}
	}

	raw, err := os.ReadFile(filepath.Join(dir, RunHistoryFile))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var entry RunHistoryEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("unreadable history line %q: %v", line, err)
		}
		got = append(got, entry.Status)
	}
	if want := "pass,fail,warning,flaky,flaky"; strings.Join(got, ",") != want {
		t.Errorf("statuses = %v, want %s", got, want)
	}
}

// The history is JSON Lines, a record a line, and its name says so. Named
// run_history.json, JSON.parse on it failed (found testing Freetter). A
// history an older engine kept under that name moves to the new one, and the
// next record follows it.
func TestAppendRunHistory_IsJSONLinesUnderItsName(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "run_history.json")
	earlier := `{"file":"/x/a.hunt","name":"a.hunt","timestamp":"2026-12-01T10:00:00.000000+00:00","status":"pass","duration_ms":12}` + "\n"
	if err := os.WriteFile(old, []byte(earlier), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AppendRunHistory(dir, &explain.HuntResult{HuntFile: "b.hunt", Success: true}); err != nil {
		t.Fatal(err)
	}
	if RunHistoryFile != "run_history.jsonl" {
		t.Errorf("the history is %s", RunHistoryFile)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("the old history is still there: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, RunHistoryFile))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"a.hunt"`) || !strings.Contains(lines[1], `"b.hunt"`) {
		t.Errorf("history:\n%s", raw)
	}

	// Both there — a run of each version: the old one is left alone.
	if err := os.WriteFile(old, []byte(earlier), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AppendRunHistory(dir, &explain.HuntResult{HuntFile: "c.hunt", Success: true}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(old); string(got) != earlier {
		t.Errorf("the old history changed: %s", got)
	}
}

func TestGenerateHTML_SaysWhenAHuntWasFlaky(t *testing.T) {
	dir := t.TempDir()
	path, err := GenerateHTML(&explain.HuntResult{Title: "checkout", Success: true, Flaky: true, Attempts: 2}, dir)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := os.ReadFile(path)
	if !strings.Contains(string(page), "Flaky: passed on attempt 2") {
		t.Error("the report does not mention the retry")
	}
}
