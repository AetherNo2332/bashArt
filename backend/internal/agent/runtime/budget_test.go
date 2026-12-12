package runtime

import (
	"strings"
	"testing"
)

func TestAgentRunBudgetForKeepsWindowAndOutputSeparate(t *testing.T) {
	budget := BudgetFor(1_000_000, 64_000, "channel-model")
	if budget.ContextWindowTokens != 1_000_000 || budget.MaxOutputTokens != 64_000 {
		t.Fatalf("budget = %#v", budget)
	}
	if budget.InputBudgetTokens <= 900_000 || budget.CompactAtTokens >= budget.InputBudgetTokens {
		t.Fatalf("input budget did not preserve large model window: %#v", budget)
	}
	if budget.Source != "channel-model" || !budget.Configured {
		t.Fatalf("source/configured = %q/%v", budget.Source, budget.Configured)
	}
	if budget.Version != BudgetVersion || budget.Digest == "" || budget.Seal().Digest != budget.Digest {
		t.Fatalf("sealed identity is unstable: %#v", budget)
	}
}

func TestAgentRunBudgetForUnknownWindowFallsBackUnconfigured(t *testing.T) {
	budget := BudgetFor(0, 8_000, "default")
	if budget.Configured {
		t.Fatal("zero window must not be reported as configured")
	}
	if budget.ContextWindowTokens != DefaultContextWindowTokens {
		t.Fatalf("window = %d", budget.ContextWindowTokens)
	}
	defaultBudget := DefaultBudget()
	if defaultBudget.Configured || defaultBudget.ContextWindowTokens != DefaultContextWindowTokens {
		t.Fatalf("default budget = %#v", defaultBudget)
	}
}

func TestAgentRunBudgetForClampsOutputThatWouldConsumeWindow(t *testing.T) {
	budget := BudgetFor(8_192, 32_768, "channel-model")
	if budget.MaxOutputTokens >= budget.ContextWindowTokens/2+1 {
		t.Fatalf("output reserve did not clamp: %#v", budget)
	}
	if budget.InputBudgetTokens < MinInputTokens {
		t.Fatalf("input budget fell below floor: %#v", budget)
	}
	if got := budget.ContextWindowTokens - budget.ReservedOutputTokens - budget.OverheadTokens; got != budget.InputBudgetTokens {
		t.Fatalf("budget is inconsistent: %d != %d", got, budget.InputBudgetTokens)
	}
}

func TestAgentRunEffectiveOutputReserve(t *testing.T) {
	if got := EffectiveOutputReserve(1_000_000, 64_000); got != 64_000 {
		t.Fatalf("declared output = %d", got)
	}
	if got := EffectiveOutputReserve(1_000_000, 0); got != 32_768 {
		t.Fatalf("window-based output = %d", got)
	}
	if got := EffectiveOutputReserve(0, 0); got != DefaultMaxOutputTokens {
		t.Fatalf("default output = %d", got)
	}
}

func TestAgentRunRouteIntersectionUsesPerRouteInputCapacity(t *testing.T) {
	routes := []RouteCapacity{
		{ContextWindowTokens: 512_000, MaxOutputTokens: 64_000},
		{ContextWindowTokens: 1_000_000, MaxOutputTokens: 16_000},
	}
	budget, ok := RouteIntersectionBudget(routes)
	if !ok {
		t.Fatal("two declared routes must produce a budget")
	}
	const smallestRouteCapacity = 512_000 - 64_000 - 20_480
	if budget.InputBudgetTokens != smallestRouteCapacity {
		t.Fatalf("input budget = %d, want %d", budget.InputBudgetTokens, smallestRouteCapacity)
	}
	if budget.ContextWindowTokens != 512_000 || budget.ReservedOutputTokens != 64_000 || budget.MaxOutputTokens != 16_000 {
		t.Fatalf("budget must come from the constraining route, got %#v", budget)
	}
	if !budget.Configured {
		t.Fatal("declared windows must be marked configured")
	}
}

func TestAgentRunRouteIntersectionIsOrderIndependentAndRejectsUnknownWindows(t *testing.T) {
	forward := []RouteCapacity{
		{ContextWindowTokens: 512_000, MaxOutputTokens: 64_000},
		{ContextWindowTokens: 1_000_000, MaxOutputTokens: 16_000},
	}
	reverse := []RouteCapacity{forward[1], forward[0]}
	first, okFirst := RouteIntersectionBudget(forward)
	second, okSecond := RouteIntersectionBudget(reverse)
	if !okFirst || !okSecond || first != second {
		t.Fatalf("route order changed the budget: %+v vs %+v", first, second)
	}
	if _, ok := RouteIntersectionBudget([]RouteCapacity{{ContextWindowTokens: 0, MaxOutputTokens: 1_000}}); ok {
		t.Fatal("route without a declared window must not produce a budget")
	}
}

func TestAgentRunEstimatedTokensIsConservativeForChinese(t *testing.T) {
	english := EstimatedTokens([]byte(strings.Repeat("word ", 1000)))
	chinese := EstimatedTokens([]byte(strings.Repeat("中文", 1000)))
	if chinese <= english {
		t.Fatalf("Chinese estimate = %d, English estimate = %d", chinese, english)
	}
}

func TestAgentRunEstimatedRequestTokensRejectsUnencodablePayload(t *testing.T) {
	if _, err := EstimatedRequestTokens(map[string]any{"bad": func() {}}); err == nil {
		t.Fatal("unencodable request must fail")
	}
}

func TestAgentRunFirstStepContractRequiresPlaceholderTask(t *testing.T) {
	contract := NewFirstStepContract("run-1")
	if !contract.Valid() || contract.ContractVersion != ContractVersionFirstStep || contract.Phase != PhaseAwaitingFirstStep {
		t.Fatalf("contract = %#v", contract)
	}
	if NewFirstStepContract("  ").Valid() || (FirstStepContract{}).Valid() {
		t.Fatal("empty placeholder task must be rejected")
	}
}

func TestAgentRunTerminalStatus(t *testing.T) {
	for _, status := range []string{StatusCompleted, StatusFailed, StatusCancelled, StatusRejected} {
		if !TerminalStatus(status) {
			t.Fatalf("%q must be terminal", status)
		}
	}
	for _, status := range []string{"", "queued", "running", "waiting_approval"} {
		if TerminalStatus(status) {
			t.Fatalf("%q must not be terminal", status)
		}
	}
}

func TestAgentRunFormatTokenCount(t *testing.T) {
	if got := FormatTokenCount(999); got != "999" {
		t.Fatalf("FormatTokenCount(999) = %q", got)
	}
	if got := FormatTokenCount(475_520); got != "475K" {
		t.Fatalf("FormatTokenCount(475520) = %q", got)
	}
}
