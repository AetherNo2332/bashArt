// Package store binds Agent wake delivery to the repository and its PostgreSQL
// notification channel. The runtime owns subscriber and watermark state.
package store

import (
	"context"

	"github.com/jackc/pgx/v5"
	agentwake "yingce/backend/internal/agent/wake"
	"yingce/backend/internal/repository"
)

type Store struct{ repo *repository.Repository }

type Listener struct{ conn *pgx.Conn }

var _ agentwake.Store = (*Store)(nil)
var _ agentwake.Listener = (*Listener)(nil)

func New(repo *repository.Repository) *Store { return &Store{repo: repo} }

func (s *Store) OpenAgentWakeListener(ctx context.Context) (agentwake.Listener, error) {
	conn, err := s.repo.OpenAgentWakeListener(ctx)
	if err != nil {
		return nil, err
	}
	return &Listener{conn: conn}, nil
}

func (s *Store) AgentWakeHighWater(ctx context.Context) (int64, error) {
	return s.repo.AgentWakeHighWater(ctx)
}

func (s *Store) AgentWakeDeliveries(ctx context.Context, after int64) ([]agentwake.Delivery, error) {
	rows, err := s.repo.AgentWakeDeliveries(ctx, after)
	if err != nil {
		return nil, err
	}
	out := make([]agentwake.Delivery, 0, len(rows))
	for _, row := range rows {
		out = append(out, agentwake.Delivery{AgentWakeEvent: row.AgentWakeEvent, Broadcast: row.Broadcast})
	}
	return out, nil
}

func (l *Listener) Wait(ctx context.Context) error {
	_, err := l.conn.WaitForNotification(ctx)
	return err
}

func (l *Listener) Ping(ctx context.Context) error  { return l.conn.Ping(ctx) }
func (l *Listener) Close(ctx context.Context) error { return l.conn.Close(ctx) }
