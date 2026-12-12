package context

import (
	"errors"
	"strings"
	"testing"

	agentbudget "yingce/backend/internal/agent/budget"
	"yingce/backend/internal/generation"
)

// fitMigrationPort mirrors the bootstrap adapter over the canonical request:
// the estimate is derived from the same message payload that Remove mutates.
type fitMigrationPort struct {
	request *generation.CanonicalAgentRequest
	removed [][2]int
}

func (p *fitMigrationPort) EstimatedTokens() (int, error) {
	return agentbudget.EstimatedRequestTokens(p.request)
}

func (p *fitMigrationPort) MessageCount() int { return len(p.request.Messages) }

func (p *fitMigrationPort) Role(index int) string {
	role, _ := p.request.Messages[index]["role"].(string)
	return role
}

func (p *fitMigrationPort) Remove(start, end int) {
	p.request.Messages = append(p.request.Messages[:start:start], p.request.Messages[end:]...)
	p.removed = append(p.removed, [2]int{start, end})
}

func TestFitModelContextChineseRequestHonorsInputBudget(t *testing.T) {
	request := &generation.CanonicalAgentRequest{Messages: []map[string]any{
		{"role": "user", "content": strings.Repeat("中文", 5000)},
	}}
	port := &fitMigrationPort{request: request}
	estimated, err := port.EstimatedTokens()
	if err != nil {
		t.Fatal(err)
	}
	if estimated <= 1_000 || estimated > 20_000 {
		t.Fatalf("estimated tokens = %d, want between the two budgets", estimated)
	}
	if err := FitModelContext(port, 1_000); err == nil {
		t.Fatal("expected token budget error")
	} else if !errors.Is(err, ErrContextOverBudget) {
		t.Fatalf("err = %v, want ErrContextOverBudget", err)
	}
	if len(port.removed) != 0 {
		t.Fatalf("over-budget request without a tool round was trimmed: %v", port.removed)
	}
	if err := FitModelContext(port, 20_000); err != nil {
		t.Fatalf("large token budget should pass: %v", err)
	}
}

func TestFitModelContextRemovesWholeToolRound(t *testing.T) {
	request := &generation.CanonicalAgentRequest{Messages: []map[string]any{
		{"role": "user", "content": "goal"},
		{"role": "assistant", "content": "call"},
		{"role": "tool", "content": strings.Repeat("中文", 5000)},
		{"role": "user", "content": "continue"},
		{"role": "assistant", "content": "next"},
		{"role": "user", "content": "tail"},
	}}
	port := &fitMigrationPort{request: request}
	if err := FitModelContext(port, 1_000); err != nil {
		t.Fatalf("fit should remove the oversized tool round: %v", err)
	}
	if len(port.removed) != 1 || port.removed[0] != [2]int{1, 3} {
		t.Fatalf("removed = %v, want a single whole round [1 3]", port.removed)
	}
	want := []struct{ role, content string }{
		{"user", "goal"},
		{"user", "continue"},
		{"assistant", "next"},
		{"user", "tail"},
	}
	if len(request.Messages) != len(want) {
		t.Fatalf("messages = %d, want %d", len(request.Messages), len(want))
	}
	for index, item := range want {
		role, _ := request.Messages[index]["role"].(string)
		content, _ := request.Messages[index]["content"].(string)
		if role != item.role || content != item.content {
			t.Fatalf("message %d = %s/%s, want %s/%s", index, role, content, item.role, item.content)
		}
	}
}

type fitEstimateErrorPort struct{ err error }

func (p fitEstimateErrorPort) EstimatedTokens() (int, error) { return 0, p.err }
func (fitEstimateErrorPort) MessageCount() int               { return 0 }
func (fitEstimateErrorPort) Role(int) string                 { return "" }
func (fitEstimateErrorPort) Remove(int, int)                 {}

func TestFitModelContextPropagatesEstimateError(t *testing.T) {
	want := errors.New("estimate unavailable")
	if err := FitModelContext(fitEstimateErrorPort{err: want}, 1_000); !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}
