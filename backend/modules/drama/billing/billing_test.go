package billing

import (
	"errors"
	"testing"

	"bashart/backend/modules/drama/api"
)

func TestDecideDefersUntilBillingSettlesAndTailFrameReady(t *testing.T) {
	d, err := Decide(Observation{TaskStatus: "succeeded", BillingStatus: "settled"})
	if err != nil || d.Action != ActionComplete {
		t.Fatalf("settled success must complete: %+v %v", d, err)
	}
	d, err = Decide(Observation{TaskStatus: "succeeded", BillingStatus: "running"})
	if err != nil || d.Action != ActionDefer || d.Reason != "billing_not_settled" {
		t.Fatalf("unsettled billing must defer: %+v %v", d, err)
	}
	d, err = Decide(Observation{TaskStatus: "succeeded", BillingStatus: "settled", TailFramePending: true})
	if err != nil || d.Action != ActionDefer || d.Reason != "tail_frame_pending" {
		t.Fatalf("pending tail frame must defer: %+v %v", d, err)
	}
	d, err = Decide(Observation{TaskStatus: "failed", BillingStatus: "reserved"})
	if err != nil || d.Action != ActionDefer {
		t.Fatalf("failed task with unsettled billing must defer: %+v %v", d, err)
	}
	d, err = Decide(Observation{TaskStatus: "failed", BillingStatus: "refunded"})
	if err != nil || d.Action != ActionFail {
		t.Fatalf("failed task after refund completes as failed: %+v %v", d, err)
	}
	d, err = Decide(Observation{TaskStatus: "running"})
	if err != nil || d.Action != ActionContinue {
		t.Fatalf("running task continues: %+v %v", d, err)
	}
	if _, err := Decide(Observation{TaskStatus: "teleported"}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unknown task status must be invalid, got %v", err)
	}
}

func TestBalanceAndReceiptRules(t *testing.T) {
	if err := CheckBalance(100, 100); err != nil {
		t.Fatalf("equal balance must pass: %v", err)
	}
	if err := CheckBalance(99, 100); !errors.Is(err, api.ErrInsufficientBalance) {
		t.Fatalf("short balance must fail classified, got %v", err)
	}
	if !ReceiptApplies("h1", "h1") {
		t.Fatal("matching input hash must apply")
	}
	if ReceiptApplies("h2", "h1") {
		t.Fatal("late receipt for an older input must not apply")
	}
	if ReceiptApplies("", "") {
		t.Fatal("empty input hashes never match")
	}
	if NextState(api.BillingSubmitted, Observation{TaskStatus: "succeeded", BillingStatus: "settled"}) != api.BillingSettled {
		t.Fatal("settled billing maps to settled")
	}
	if NextState(api.BillingSubmitted, Observation{TaskStatus: "succeeded", BillingStatus: "reserved"}) != api.BillingAwaiting {
		t.Fatal("reserved billing maps to awaiting")
	}
	if NextState("custom", Observation{}) != "custom" {
		t.Fatal("no observation keeps the current state")
	}
	if !RetryAllowed(api.JobFailed) || RetryAllowed(api.JobSucceeded) || RetryAllowed(api.JobRunning) {
		t.Fatal("only failed/canceled jobs may be retried")
	}
}
