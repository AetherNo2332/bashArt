package runlife

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestFailurePlansPreserveDistinctTerminalContracts(t *testing.T) {
	message := strings.Repeat("错", 1100)
	// The legacy kernel helper appends three ASCII dots after the rune limit.
	// Pin the actual old wire text, including its suffix, rather than treating
	// that limit as the final string length or a byte count.
	truncatedFailure := strings.Repeat("错", 1000) + "..."
	droppedInterjections := "本轮已结束：" + strings.Repeat("错", 120) + "..."
	execution := PlanFailure(ExecutionFailure, message)
	if execution.Status != "failed" || execution.Message != message || execution.Cleanup == nil || !*execution.Cleanup || execution.ClearApproval || execution.RefundHolding || execution.Reason != "" || execution.FailureMessage != truncatedFailure || execution.DropInterjections != droppedInterjections {
		t.Fatalf("execution contract changed: status=%q cleanup=%v clearApproval=%t refund=%t reason=%q messageMatch=%t failureMatch=%t dropMatch=%t failureRunes=%d dropRunes=%d", execution.Status, execution.Cleanup, execution.ClearApproval, execution.RefundHolding, execution.Reason, execution.Message == message, execution.FailureMessage == truncatedFailure, execution.DropInterjections == droppedInterjections, len([]rune(execution.FailureMessage)), len([]rune(execution.DropInterjections)))
	}
	tool := PlanFailure(ToolAdmissionFailure, message)
	if tool.Status != "failed" || tool.Message != message || tool.Cleanup != nil || !tool.ClearApproval || tool.RefundHolding || tool.FailureMessage != message || tool.Reason != "tool_admission_failed" || tool.DropInterjections != "" {
		t.Fatal("tool-admission terminal semantics changed")
	}
	first := PlanFailure(FirstStepAdmissionFailure, message)
	if first.Status != "failed" || first.Message != message || !first.RefundHolding || first.Cleanup == nil || !*first.Cleanup || first.ClearApproval || first.Reason != "first_step_admission_failed" || first.FailureMessage != truncatedFailure || first.DropInterjections != "" {
		t.Fatal("first-step terminal semantics changed")
	}
}

func TestFailurePlanKeepsMessagesAtTruncationBoundaries(t *testing.T) {
	for _, size := range []int{0, 120, 1000} {
		message := strings.Repeat("错", size)
		execution := PlanFailure(ExecutionFailure, message)
		if execution.FailureMessage != message || execution.Message != message {
			t.Fatalf("message at %d runes was altered", size)
		}
		if size <= 120 && execution.DropInterjections != "本轮已结束："+message {
			t.Fatalf("interjection reason at %d runes acquired a truncation suffix", size)
		}
		first := PlanFailure(FirstStepAdmissionFailure, message)
		if first.FailureMessage != message || first.Message != message {
			t.Fatalf("first-step message at %d runes was altered", size)
		}
	}
}

func TestCommitFailureRefundStopsTerminalWriteAndKeepsCause(t *testing.T) {
	cause := errors.New("refund failed")
	var order []string
	ports := FailurePorts{
		RefundHolding: func() error { order = append(order, "refund"); return fmt.Errorf("reserve: %w", cause) },
		Apply:         func(FailurePlan) error { order = append(order, "apply"); return nil },
		Save:          func() error { order = append(order, "save"); return nil },
	}
	plan := PlanFailure(FirstStepAdmissionFailure, "失败")
	if err := CommitFailure(plan, ports); !errors.Is(err, cause) {
		t.Fatalf("error chain = %v", err)
	}
	if !reflect.DeepEqual(order, []string{"refund"}) {
		t.Fatalf("stages = %v", order)
	}
	order = nil
	ports.RefundHolding = func() error { order = append(order, "refund"); return nil }
	if err := CommitFailure(plan, ports); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(order, []string{"refund", "apply", "save"}) {
		t.Fatalf("stages = %v", order)
	}
	if err := CommitFailure(plan, FailurePorts{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("missing ports = %v", err)
	}
}
