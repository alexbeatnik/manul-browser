package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/alexbeatnik/manul-browser/core/pkg/config"
	"github.com/alexbeatnik/manul-browser/core/pkg/dom"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/explain"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

func TestRuntime_Conditionals(t *testing.T) {
	mock := &MockPage{
		Elements: []dom.ElementSnapshot{
			{ID: 1, Tag: "button", VisibleText: "Save", IsVisible: true, Rect: dom.Rect{Top: 10, Left: 10, Width: 100, Height: 30}},
		},
	}
	mock.Elements[0].Normalize()

	cfg := config.Config{}
	logger := utils.NewLogger(nil)
	rt := New(cfg, mock, logger)
	ctx := context.Background()

	tests := []struct {
		name      string
		condition string
		expected  bool
	}{
		{"ExistsTrue", "button 'Save' exists", true},
		{"ExistsFalse", "button 'Cancel' exists", false},
		{"NotExistsTrue", "button 'Cancel' not exists", true},
		{"NotExistsFalse", "button 'Save' not exists", false},
		{"TextPresentTrue", "text 'Save' is present", true},
		{"TextPresentFalse", "text 'Cancel' is present", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := rt.evaluateCondition(ctx, tc.condition)
			if err != nil {
				t.Fatalf("evaluateCondition failed: %v", err)
			}
			if got != tc.expected {
				t.Errorf("condition %q: got %v, want %v", tc.condition, got, tc.expected)
			}
		})
	}
}

func TestRuntime_Loops(t *testing.T) {
	mock := &MockPage{}
	cfg := config.Config{}
	logger := utils.NewLogger(nil)
	rt := New(cfg, mock, logger)
	ctx := context.Background()

	// 1. REPEAT loop
	hunt := &dsl.Hunt{
		Commands: []dsl.Command{
			{
				Type:        dsl.CmdRepeat,
				RepeatCount: 3,
				RepeatVar:   "i",
				Body: []dsl.Command{
					{Type: dsl.CmdPrint, PrintText: "Iteration {i}"},
				},
			},
		},
	}

	_, err := rt.RunHunt(ctx, hunt)
	if err != nil {
		t.Fatalf("REPEAT hunt failed: %v", err)
	}
	// The counter belongs to the loop and is not left behind it.
	if val, ok := rt.vars.Resolve("i"); ok {
		t.Errorf("i = %q after the loop, want it gone", val)
	}

	// 2. WHILE loop
	rt.vars.Set("counter", "0", LevelGlobal)
	huntWhile := &dsl.Hunt{
		Commands: []dsl.Command{
			{
				Type:           dsl.CmdWhile,
				WhileCondition: "{counter} != '3'",
				Body: []dsl.Command{
					{Type: dsl.CmdPrint, PrintText: "While {counter}"},
					{Type: dsl.CmdSet, SetVar: "counter", SetValue: "3"}, // Break manually for now as we don't have math
				},
			},
		},
	}
	_, err = rt.RunHunt(ctx, huntWhile)
	if err != nil {
		t.Fatalf("WHILE hunt failed: %v", err)
	}

	// 3. FOR EACH loop
	rt.vars.Set("products", "Laptop, Headphones, Mouse", LevelGlobal)
	huntForEach := &dsl.Hunt{
		Commands: []dsl.Command{
			{
				Type:              dsl.CmdForEach,
				ForEachVar:        "product",
				ForEachCollection: "products",
				Body: []dsl.Command{
					{Type: dsl.CmdPrint, PrintText: "Product: {product}"},
				},
			},
		},
	}
	resForEach, err := rt.RunHunt(ctx, huntForEach)
	if err != nil {
		t.Fatalf("FOR EACH hunt failed: %v", err)
	}
	// Every product, in order; and the loop's variable is gone after it, as
	// a REPEAT's counter is (it was left at Mouse until 0.2.0).
	var products []string
	for _, r := range resForEach.Results {
		if r.CommandType == string(dsl.CmdPrint) {
			products = append(products, r.ActionValue)
		}
	}
	if strings.Join(products, ",") != "Product: Laptop,Product: Headphones,Product: Mouse" {
		t.Errorf("printed %v", products)
	}
	if val, ok := rt.vars.Resolve("product"); ok {
		t.Errorf("product is still %q after the loop", val)
	}

	// 4. Nested loops
	huntNested := &dsl.Hunt{
		Commands: []dsl.Command{
			{
				Type:        dsl.CmdRepeat,
				RepeatCount: 2,
				RepeatVar:   "i",
				Body: []dsl.Command{
					{
						Type:              dsl.CmdForEach,
						ForEachVar:        "item",
						ForEachCollection: "products",
						Body: []dsl.Command{
							{Type: dsl.CmdPrint, PrintText: "i={i} item={item}"},
						},
					},
				},
			},
		},
	}
	_, err = rt.RunHunt(ctx, huntNested)
	if err != nil {
		t.Fatalf("Nested loop hunt failed: %v", err)
	}
}

// TestRuntime_LoopBodyStepsRecorded guards against loop/IF bodies executing
// their steps without recording them in the HuntResult — which previously
// dropped every body step from reports and the onStep callback.
func TestRuntime_LoopBodyStepsRecorded(t *testing.T) {
	mock := &MockPage{}
	cfg := config.Config{}
	logger := utils.NewLogger(nil)
	rt := New(cfg, mock, logger)
	ctx := context.Background()

	var streamed int
	rt.SetOnStep(func(explain.ExecutionResult) { streamed++ })

	hunt := &dsl.Hunt{
		Commands: []dsl.Command{
			{
				Type:        dsl.CmdRepeat,
				RepeatCount: 3,
				RepeatVar:   "i",
				Body: []dsl.Command{
					{Type: dsl.CmdPrint, PrintText: "Iteration {i}"},
				},
			},
		},
	}

	res, err := rt.RunHunt(ctx, hunt)
	if err != nil {
		t.Fatalf("hunt failed: %v", err)
	}

	// 3 body PRINTs + 1 REPEAT container step, which is recorded and
	// streamed but is not a step of its own in the counts.
	const wantSteps = 4
	if len(res.Results) != wantSteps {
		t.Errorf("expected %d recorded results, got %d", wantSteps, len(res.Results))
	}
	if res.TotalSteps != 3 {
		t.Errorf("expected TotalSteps=3, got %d", res.TotalSteps)
	}
	if streamed != wantSteps {
		t.Errorf("expected onStep to fire %d times, got %d", wantSteps, streamed)
	}
}
