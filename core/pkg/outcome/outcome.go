// Package outcome is what a step, a run, a read and a map come back as, and
// how each is told to a model in plain language.
//
// It is a leaf: it imports nothing of the engine. pkg/agent produces these
// values and aliases every type, so the Go API is unchanged; manul-mcp, which
// does not carry the engine, decodes them from manul serve and renders them
// the way manul mcp did.
package outcome

import (
	"errors"
	"fmt"
	"strings"
)

// Reason is the agent-facing, machine-readable classification of a step's
// outcome. It mirrors explain.FailureReason but is owned by the agent API so
// callers depend on a stable surface, not on internal runtime types.
type Reason string

const (
	ReasonOK           Reason = "ok"
	ReasonNotFound     Reason = "not_found"
	ReasonAmbiguous    Reason = "ambiguous"
	ReasonTimeout      Reason = "timeout"
	ReasonVerifyFailed Reason = "verify_failed"
	ReasonActionFailed Reason = "action_failed"
)

// Cand is a compact candidate: just the human-visible label and its score.
// Surfaced on a failed/low-confidence Step so an agent can retarget ("you
// almost matched 'Log In' at 0.18") without a follow-up page scan.
type Cand struct {
	Text  string  `json:"text"`
	Score float64 `json:"score"`
}

// StepOutcome is the compact result of one Step — the agent-facing subset of
// explain.ExecutionResult, with the full scorer breakdown deliberately dropped.
type StepOutcome struct {
	// OK is true when the step succeeded.
	OK bool `json:"ok"`
	// Step is the raw DSL line that was executed (e.g. "CLICK 'Login'").
	// Carried so DescribeForLLM can echo the exact command back to a model.
	Step string `json:"step,omitempty"`
	// Action is the lowercase command kind (click, fill, navigate, …).
	Action string `json:"action"`
	// Value is the value used/extracted (fill value, extracted text, URL).
	Value string `json:"value,omitempty"`
	// URL is the page URL after the step ran.
	URL string `json:"url,omitempty"`
	// Page is what pages/ calls that page, when it has a name for it.
	Page string `json:"page,omitempty"`
	// Reason classifies the outcome — ReasonOK on success.
	Reason Reason `json:"reason"`
	// Error is the raw error message when OK is false (for logs/diagnostics).
	Error string `json:"error,omitempty"`
	// Score is the winning candidate's score (0 when no target was resolved).
	Score float64 `json:"score,omitempty"`
	// Near lists the top candidates, populated only when the step failed to
	// resolve a target or matched with low confidence. Empty otherwise.
	Near []Cand `json:"near,omitempty"`
}

// RunOutcome is the compact aggregate of running a whole hunt script.
type RunOutcome struct {
	OK         bool          `json:"ok"`
	URL        string        `json:"url,omitempty"`
	Page       string        `json:"page,omitempty"`
	TotalSteps int           `json:"total_steps"`
	Passed     int           `json:"passed"`
	Failed     int           `json:"failed"`
	Results    []StepOutcome `json:"results,omitempty"`
	Duration   int64         `json:"duration_ms"`
}

// Value is the result of a Read.
type Value struct {
	// Text is the extracted, trimmed text. Empty when Found is false, and
	// when the target is a form control that holds nothing.
	Text string
	// Found reports whether the target resolved: to non-empty text, or to a
	// form control, whose current value Text then carries even if empty.
	Found bool
	// Reason classifies the outcome — ReasonOK when Found, ReasonNotFound
	// otherwise. Lets a caller branch without string-matching. (Read uses the
	// dedicated extraction probe, not the scorer pipeline, so it cannot offer
	// Near candidates — use Step/Map to retarget after a miss.)
	Reason Reason
}

// MapBudget bounds a Map call so the result stays cheap for an LLM prompt.
type MapBudget struct {
	// MaxPerGroup caps how many elements are returned per landmark group.
	// 0 → DefaultMaxPerGroup.
	MaxPerGroup int
	// IncludeUnlabeled keeps elements with no human-visible label. Off by
	// default — unlabeled controls are rarely useful targets for an agent.
	IncludeUnlabeled bool
}

// DefaultMaxPerGroup is the per-group cap when MapBudget.MaxPerGroup is 0.
const DefaultMaxPerGroup = 8

// MapElement is one interactive element in a PageMap group.
type MapElement struct {
	Label string `json:"label"`
	Role  string `json:"role"`
	// Editable marks inputs an agent can FILL (omitted when false).
	Editable bool `json:"editable,omitempty"`
}

// MapGroup is a landmark region and its (budgeted) elements.
type MapGroup struct {
	// Name is the landmark label ("Page", "Main", "Nav: …", "… [shadow]").
	Name string `json:"name"`
	// Elements are the kept, deduped, capped elements in this group.
	Elements []MapElement `json:"elements"`
	// Truncated is how many elements were dropped by the per-group cap.
	Truncated int `json:"truncated,omitempty"`
}

// PageMap is the landmark-grouped, budgeted view of the current page. Groups
// are ordered for an agent: Page first, then useful landmarks (Main / forms /
// results), then chrome (header / nav / footer), then the rest alphabetically.
type PageMap struct {
	URL    string     `json:"url,omitempty"`
	Page   string     `json:"page,omitempty"`
	Groups []MapGroup `json:"groups"`
}

// ErrBadSelector is returned by ReadText for a selector that is not valid CSS.
var ErrBadSelector = errors.New("not a valid CSS selector")

// TruncateText caps text to maxChars (counted by rune), appending a short
// "[+N chars truncated]" marker so a consumer knows the read was budgeted.
// maxChars <= 0 returns s unchanged. This is the cheap way for an LLM caller
// to bound how much page prose lands in a prompt.
func TruncateText(s string, maxChars int) string {
	if maxChars <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= maxChars {
		return s
	}
	dropped := len(runes) - maxChars
	return strings.TrimRight(string(runes[:maxChars]), " \n") +
		fmt.Sprintf("\n[+%d chars truncated]", dropped)
}
