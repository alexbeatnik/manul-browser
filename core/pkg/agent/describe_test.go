package agent

import (
	"strings"
	"testing"
)

func TestDescribePageChange(t *testing.T) {
	same := PageState{Title: "Results", URL: "https://x/results"}
	out := DescribePageChange(same, same)
	if !strings.Contains(out, "did NOT change") || !strings.Contains(out, "NO effect") {
		t.Errorf("no-change case must be explicit: %q", out)
	}

	out = DescribePageChange(same, PageState{Title: "Video", URL: "https://x/watch"})
	if !strings.Contains(out, "CHANGED") ||
		!strings.Contains(out, "https://x/results") || !strings.Contains(out, "https://x/watch") {
		t.Errorf("change case must show before/after: %q", out)
	}
}
