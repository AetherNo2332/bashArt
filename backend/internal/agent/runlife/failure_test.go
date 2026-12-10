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
	execution := PlanFailure(ExecutionFailure, message)
	if execution.Cleanup == nil || !*execution.Cleanup || execution.ClearApproval || execution.RefundHolding || len([]rune(execution.FailureMessage)) != 1000 || len([]rune(execution.DropInterjections)) != 126 {
		t.Fatalf("execution plan = %+v", execution)
	}
	tool := PlanFailure(ToolAdmissionFailure, message)
	if tool.Cleanup != nil || !tool.ClearApproval || tool.FailureMessage != message || tool.Reason != "tool_admission_failed" || tool.DropInterjections != "" {
		t.Fatal("tool-admission terminal semantics changed")
	}
	first := PlanFailure(FirstStepAdmissionFailure, message)
	if !first.RefundHolding || first.Cleanup == nil || !*first.Cleanup || first.ClearApproval || first.Reason != "first_step_admission_failed" {
		t.Fatal("first-step terminal semantics changed")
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
