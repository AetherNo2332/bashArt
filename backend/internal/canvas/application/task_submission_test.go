package application

import (
	"context"
	"testing"

	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	tasks "yingce/backend/internal/task/canvasbinding"
)

type testTaskTransaction struct {
	policy      platform.RuntimePolicySetting
	price       string
	priceCalls  int
	quotaCalls  int
	commitCalls int
	bindingHits int
	submissions int
}

func (tx *testTaskTransaction) SystemChannel(string) (*model.ModelChannel, error) { return nil, nil }
func (tx *testTaskTransaction) ChannelModelByKey(string, string) (*model.ChannelModel, error) {
	return nil, nil
}
func (tx *testTaskTransaction) CreationPriceSignature(*model.Task, string, string) (string, error) {
	tx.priceCalls++
	return tx.price, nil
}
func (tx *testTaskTransaction) RuntimePolicy() (platform.RuntimePolicySetting, error) {
	return tx.policy, nil
}
func (tx *testTaskTransaction) ValidateTaskQuota(string, int64, platform.RuntimeResourcePolicy) error {
	tx.quotaCalls++
	return nil
}
func (tx *testTaskTransaction) CommitPreparedTask(*model.Task, *model.BillingOrder, int) error {
	tx.commitCalls++
	return nil
}
func (tx *testTaskTransaction) CreateTaskControlBinding(*model.TaskControlBinding) error {
	tx.bindingHits++
	return nil
}
func (tx *testTaskTransaction) InsertPlatformSubmission(*model.Task) error {
	tx.submissions++
	return nil
}

type testTaskSubmitter struct {
	commitCalls int
	tx          TaskTransaction
}

func (s *testTaskSubmitter) Prepare(context.Context, identity.Principal, tasks.TaskRequest) (tasks.PreparedTask, error) {
	return tasks.PreparedTask{}, nil
}

func (s *testTaskSubmitter) PrepareWithAdmission(context.Context, identity.Principal, tasks.TaskRequest, *cpapp.Admission) (tasks.PreparedTask, error) {
	return tasks.PreparedTask{}, nil
}

func (s *testTaskSubmitter) Commit(_ context.Context, tx TaskTransaction, _ tasks.PreparedTask) error {
	s.commitCalls++
	s.tx = tx
	return nil
}

func (s *testTaskSubmitter) Wake() {}

func TestCanvasTaskInputPreservesLegacyConfigRules(t *testing.T) {
	input, err := decodeCanvasTaskInput(`{"config":{"channelId":" ch ","model":7}}`)
	if err != nil {
		t.Fatal(err)
	}
	if input.Config.ChannelID != "ch" || input.Config.Model != "" {
		t.Fatalf("config = %+v, want trimmed channel and empty model", input.Config)
	}
	input, err = decodeCanvasTaskInput(`{"config":"not-an-object"}`)
	if err != nil {
		t.Fatal(err)
	}
	if input.Config.ChannelID != "" || input.Config.Model != "" {
		t.Fatalf("non-object config = %+v, want zero values", input.Config)
	}
}

func TestCanvasTaskCommitRunsOnCallerTransaction(t *testing.T) {
	tx := &testTaskTransaction{policy: platform.RuntimePolicySetting{Task: platform.RuntimeTaskPolicy{ActiveTaskLimit: 2}}}
	prepared := tasks.PreparedTask{Task: model.Task{ID: "task", UserID: "owner", Status: model.TaskStatusQueued}}
	if err := (&canvasSubmitter{}).Commit(context.Background(), tx, prepared); err != nil {
		t.Fatal(err)
	}
	if tx.quotaCalls != 1 || tx.commitCalls != 1 || tx.bindingHits != 0 || tx.submissions != 1 {
		t.Fatalf("calls = quota:%d commit:%d binding:%d submission:%d", tx.quotaCalls, tx.commitCalls, tx.bindingHits, tx.submissions)
	}
}

func TestFrozenStoryboardCommitRechecksPriceOnCallerTransaction(t *testing.T) {
	plan := &StoryboardSplitPlan{
		Prepared:  tasks.PreparedTask{Task: model.Task{ID: "task", Prompt: "prompt", InputJSON: `{"config":{"channelId":"ch","model":"m"}}`}},
		Signature: "sig",
	}
	tx := &testTaskTransaction{price: "sig"}
	inner := &testTaskSubmitter{}
	if err := (frozenStoryboard{plan: plan, submitter: inner}).Commit(context.Background(), tx, plan.Prepared); err != nil {
		t.Fatal(err)
	}
	if tx.priceCalls != 1 || inner.commitCalls != 1 || inner.tx != tx {
		t.Fatalf("calls = price:%d commit:%d sameTx:%v", tx.priceCalls, inner.commitCalls, inner.tx == tx)
	}

	changed := &testTaskTransaction{price: "changed"}
	rejected := &testTaskSubmitter{}
	if err := (frozenStoryboard{plan: plan, submitter: rejected}).Commit(context.Background(), changed, plan.Prepared); err == nil {
		t.Fatal("changed price signature must be rejected")
	}
	if rejected.commitCalls != 0 {
		t.Fatal("changed price signature must not commit")
	}
}
