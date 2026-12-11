package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"yingce/backend/internal/agent/runlife"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestReplayRetiredSubagentSweepAndCleanupAreIdempotent(t *testing.T) {
	for _, source := range []string{"wait", "request", "family"} {
		t.Run(source, func(t *testing.T) {
			s, db := agentRunFixture(t)
			run, err := s.CreateCloudAgentRun(context.Background(), "user", agentTestRequest(), "")
			if err != nil {
				t.Fatal(err)
			}
			row, err := s.repo.CloudAgent("user", run.ID)
			if err != nil {
				t.Fatal(err)
			}
			switch source {
			case "wait":
				if err := db.Model(row).Update("wait_kind", "subagents").Error; err != nil {
					t.Fatal(err)
				}
			case "request":
				var state map[string]any
				if err := json.Unmarshal([]byte(row.StateJSON), &state); err != nil {
					t.Fatal(err)
				}
				state["request"].(map[string]any)["subagentEnabled"] = true
				raw, _ := json.Marshal(state)
				if err := db.Model(row).Update("state_json", string(raw)).Error; err != nil {
					t.Fatal(err)
				}
			case "family":
				link := model.AgentSubagentLink{ID: "historical-link", UserID: "user", CanvasID: "agent-canvas", ParentRunID: run.ID, ChildRunID: "historical-child", IdempotencyKey: "historical-link", Status: "running"}
				if err := db.Create(&link).Error; err != nil {
					t.Fatal(err)
				}
			}
			count, err := runlife.SweepRetiredRuns(context.Background(), s.retiredSubagentStore())
			if err != nil || count != 1 {
				t.Fatalf("sweep=%d: %v", count, err)
			}
			stopped, err := s.repo.CloudAgent("user", run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if stopped.Status != "failed" || !stopped.CleanupPending || stopped.NextRecoveryAt != nil {
				t.Fatalf("retired run is still eligible or lacks durable cleanup: %+v", stopped)
			}
			count, err = runlife.SweepRetiredRuns(context.Background(), s.retiredSubagentStore())
			if err != nil || count != 0 {
				t.Fatalf("duplicate sweep=%d: %v", count, err)
			}
			if _, err := s.DrainPendingPiAgentCleanups(); err != nil {
				t.Fatal(err)
			}
			cleaned, err := s.repo.CloudAgent("user", run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if cleaned.CleanupPending {
				t.Fatal("retirement stranded cleanup")
			}
			if _, err := s.DrainPendingPiAgentCleanups(); err != nil {
				t.Fatal(err)
			}
			again, err := s.repo.CloudAgent("user", run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if again.Revision != cleaned.Revision {
				t.Fatal("cleanup was reopened")
			}
			assertReservationInvariant(t, db, "user")
			if source == "family" {
				var links int64
				if err := db.Model(&model.AgentSubagentLink{}).Where("id = ?", "historical-link").Count(&links).Error; err != nil || links != 1 {
					t.Fatalf("historical link was lost: %d %v", links, err)
				}
			}
		})
	}
}

func TestReplayRetiredSubagentStopRejectsStaleRevision(t *testing.T) {
	s, db := agentRunFixture(t)
	run, err := s.CreateCloudAgentRun(context.Background(), "user", agentTestRequest(), "")
	if err != nil {
		t.Fatal(err)
	}
	stale, err := s.repo.CloudAgent("user", run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.CloudAgentExecution{}).Where("id = ?", run.ID).Update("revision", stale.Revision+1).Error; err != nil {
		t.Fatal(err)
	}
	err = runlife.StopRetiredRun(s.retiredSubagentStore(), stale)
	if !errors.Is(err, repository.ErrCreationConflict) {
		t.Fatalf("stale sweep overwrote peer: %v", err)
	}
	current, err := s.repo.CloudAgent("user", run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != stale.Status || current.CleanupPending {
		t.Fatal("stale retirement changed current run")
	}
}
