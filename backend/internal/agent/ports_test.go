package agent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

type memoryStore struct {
	records map[string]Record
}

func (s *memoryStore) Load(_ context.Context, scope Scope) (Record, error) {
	record, ok := s.records[scope.OwnerID+"/"+scope.BusinessType+"/"+scope.BusinessID]
	if !ok {
		return Record{}, errors.New("record not found")
	}
	return record, nil
}

func (s *memoryStore) Save(_ context.Context, record Record) error {
	s.records[record.Scope.OwnerID+"/"+record.Scope.BusinessType+"/"+record.Scope.BusinessID] = record
	return nil
}

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

type denyAllPolicy struct{}

func (denyAllPolicy) Allow(context.Context, Scope, string) error {
	return errors.New("agent action denied")
}

// 端口只依赖根包的最小类型，业务适配器无需 import 业务域即可实现。
func TestPortsAreImplementableWithoutBusinessDomain(t *testing.T) {
	ctx := context.Background()
	store := &memoryStore{records: map[string]Record{}}
	scope := Scope{OwnerID: "user-1", BusinessType: "canvas", BusinessID: "canvas-1"}
	record := Record{Scope: scope, Revision: 1, Payload: json.RawMessage(`{"entries":[]}`)}
	if err := store.Save(ctx, record); err != nil {
		t.Fatalf("Save() failed: %v", err)
	}
	loaded, err := store.Load(ctx, scope)
	if err != nil || loaded.Revision != 1 {
		t.Fatalf("Load() = %+v, %v", loaded, err)
	}
	var clock Clock = fixedClock{now: time.Unix(0, 0)}
	if clock.Now().IsZero() {
		t.Fatal("Clock port returned zero time")
	}
	var policy Policy = denyAllPolicy{}
	if err := policy.Allow(ctx, scope, "memory.write"); err == nil {
		t.Fatal("deny-all policy allowed an action")
	}
}
