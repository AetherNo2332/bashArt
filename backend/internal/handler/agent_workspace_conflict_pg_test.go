package handler

import (
	"fmt"
	"os"
	"sync"
	"testing"

	"yingce/backend/internal/database"
	"yingce/backend/internal/repository"
)

// AgentWorkspaceSnapshot must tolerate two first-time runs for the same canvas
// racing to insert the workspace row. The loser used to re-query with its own
// generated ID and fail with "record not found"; PostgreSQL is where the
// ON CONFLICT path actually triggers.
func TestAgentWorkspaceSnapshotConcurrentInsertPostgres(t *testing.T) {
	if os.Getenv("TEST_AGENT_POSTGRES_DSN") == "" {
		t.Skip("TEST_AGENT_POSTGRES_DSN is not set")
	}
	db := agentSDKOpenDatabase(t)
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	repo := repository.New(db)
	for round := 0; round < 10; round++ {
		userID := fmt.Sprintf("ws-race-user-%d", round)
		canvasID := fmt.Sprintf("ws-race-canvas-%d", round)
		const workers = 8
		start := make(chan struct{})
		ids := make([]string, workers)
		errs := make([]error, workers)
		var wg sync.WaitGroup
		wg.Add(workers)
		for i := 0; i < workers; i++ {
			go func(index int) {
				defer wg.Done()
				<-start
				snapshot, err := repo.AgentWorkspaceSnapshot(userID, canvasID)
				if err != nil {
					errs[index] = err
					return
				}
				ids[index] = snapshot.ID
			}(i)
		}
		close(start)
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("round %d worker %d: %v", round, i, err)
			}
		}
		for i, id := range ids {
			if id == "" {
				t.Fatalf("round %d worker %d returned empty workspace id", round, i)
			}
			if id != ids[0] {
				t.Fatalf("round %d workers disagree on workspace id: %s != %s", round, id, ids[0])
			}
		}
	}
}
