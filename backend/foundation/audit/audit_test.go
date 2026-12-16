package audit

import (
	"context"
	"testing"
	"time"

	"bashart/backend/foundation/tx"
)

type sinkTx struct{}

func (sinkTx) Exec(context.Context, string, ...any) (int64, error)    { return 0, nil }
func (sinkTx) Query(context.Context, string, ...any) (tx.Rows, error) { return nil, nil }

type sink struct{ entries []Entry }

func (s *sink) AppendTx(_ context.Context, txn tx.Tx, entry Entry) error {
	if txn == nil {
		panic("nil tx")
	}
	s.entries = append(s.entries, entry)
	return nil
}

func TestSink_AcceptsAnEntryInsideATransaction(t *testing.T) {
	var s Sink = &sink{}
	err := s.AppendTx(context.Background(), sinkTx{}, Entry{
		ID: "e1", ActorUserID: "admin", Action: "x", TargetType: "user",
		Reason: "why", RequestID: "r1", TraceID: "t1", CreatedAt: time.Unix(1, 0).UTC(),
	})
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	if got := len(s.(*sink).entries); got != 1 {
		t.Fatalf("entries = %d", got)
	}
}
