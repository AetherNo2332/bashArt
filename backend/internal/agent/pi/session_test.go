package pi

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	agent "yingce/backend/internal/agent"
)

type memorySessionStore struct {
	sessions map[string]Session
}

func (s *memorySessionStore) LoadSession(_ context.Context, scope agent.Scope) (Session, error) {
	session, ok := s.sessions[scope.OwnerID+"/"+scope.BusinessID]
	if !ok {
		return Session{}, errors.New("session missing")
	}
	return session, nil
}

func (s *memorySessionStore) SaveSession(_ context.Context, session Session) error {
	if session.Scope.OwnerID == "" || session.Scope.BusinessID == "" {
		return errors.New("session scope required")
	}
	s.sessions[session.Scope.OwnerID+"/"+session.Scope.BusinessID] = session
	return nil
}

// 端口只依赖根包的最小身份与原始 JSON，适配器无需 import repository 或业务域。
func TestPiSessionStoreIsImplementableWithoutPersistence(t *testing.T) {
	store := &memorySessionStore{sessions: map[string]Session{}}
	scope := agent.Scope{OwnerID: "user-1", BusinessType: "canvas", BusinessID: "conv-1"}
	session := Session{Scope: scope, Revision: 1, ActiveLeafID: "leaf", Entries: []json.RawMessage{json.RawMessage(`{"type":"message"}`)}}
	if err := store.SaveSession(context.Background(), session); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.LoadSession(context.Background(), scope)
	if err != nil || loaded.ActiveLeafID != "leaf" || loaded.Revision != 1 {
		t.Fatalf("LoadSession() = %#v, %v", loaded, err)
	}
}
