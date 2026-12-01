package agent

import (
	"fmt"
	"strings"
)

// DescribePageChange renders a before/after page comparison that ALWAYS says
// something — unlike DiffPageState, which returns "" when nothing changed.
// An explicit "nothing changed" line is exactly the signal a small model
// needs to realize its click was swallowed instead of declaring victory.
func DescribePageChange(before, after PageState) string {
	if before.Title == after.Title && before.URL == after.URL {
		where := after.URL
		if where == "" {
			where = "the same page"
		}
		return fmt.Sprintf("The page did NOT change — still %q at %s. The last action most likely had NO effect (the click was swallowed or the form never submitted).",
			after.Title, where)
	}
	var b strings.Builder
	b.WriteString("The page CHANGED:\n")
	fmt.Fprintf(&b, "  before: %q (%s)\n", before.Title, before.URL)
	fmt.Fprintf(&b, "  after:  %q (%s)", after.Title, after.URL)
	return b.String()
}
