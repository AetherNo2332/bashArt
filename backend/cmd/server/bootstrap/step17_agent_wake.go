package bootstrap

import (
	"context"
	"github.com/jackc/pgx/v5"

	"os"
	agentwake "yingce/backend/internal/agent/wake"
	"yingce/backend/internal/repository"
)

type step17AgentWakeStore struct{ repo *repository.Repository }
type step17AgentWakeListener struct{ conn *pgx.Conn }

var _ agentwake.Store = (*step17AgentWakeStore)(nil)
var _ agentwake.Listener = (*step17AgentWakeListener)(nil)

func newStep17AgentWake(repo *repository.Repository) (*agentwake.Runtime, error) {
	if repo == nil {
		return nil, agentwake.ErrUnavailable
	}
	mode := os.Getenv("CANVAS_AGENT_WAKE_MODE")
	return agentwake.New(&step17AgentWakeStore{repo: repo}, repo.Dialect() == "postgres" && (mode == "" || mode == "notify")), nil
}
func (s *step17AgentWakeStore) OpenAgentWakeListener(ctx context.Context) (agentwake.Listener, error) {
	conn, err := s.repo.OpenAgentWakeListener(ctx)
	if err != nil {
		return nil, err
	}
	return &step17AgentWakeListener{conn: conn}, nil
}
func (s *step17AgentWakeStore) AgentWakeHighWater(ctx context.Context) (int64, error) {
	return s.repo.AgentWakeHighWater(ctx)
}
func (s *step17AgentWakeStore) AgentWakeDeliveries(ctx context.Context, after int64) ([]agentwake.Delivery, error) {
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
func (l *step17AgentWakeListener) Wait(ctx context.Context) error {
	_, err := l.conn.WaitForNotification(ctx)
	return err
}
func (l *step17AgentWakeListener) Ping(ctx context.Context) error  { return l.conn.Ping(ctx) }
func (l *step17AgentWakeListener) Close(ctx context.Context) error { return l.conn.Close(ctx) }
