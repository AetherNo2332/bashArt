package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

func (h *legacyFixtureStep17CanvasHost) SaveDocument(ctx context.Context, input canvasapp.AgentDocumentWrite) (canvasapp.AgentDocumentSnapshot, error) {
	var out canvasapp.AgentDocumentSnapshot
	err := h.withDocumentTx(ctx, input.OwnerID, input.CanvasID, func(tx *repository.Repository) error {
		principal, err := legacyFixtureStep17CanvasPrincipal(ctx, tx, input.OwnerID, input.CanvasID, identity.CapabilityWrite)
		if err != nil {
			return err
		}
		cmds, err := h.strictCommands(tx)
		if err != nil {
			return err
		}
		res, err := cmds.CommitDocument(ctx, commands.DocumentCommitRequest{
			Principal: principal, CanvasID: input.CanvasID, ClientID: "program:bridge",
			Surface: repository.CanvasChangeSurfaceAgent, Actor: repository.CanvasChangeActorAgent,
			ActorKind: commands.ActorKindAgent, LeaseHolder: repository.LeaseHolder{Kind: repository.LeaseHolderAgent},
			ExpectedRevision: &input.ExpectedRevision, PreserveHistory: true, HistoryReason: "automatic",
			QuotaCheck: func(tx *repository.Repository, creating bool, delta int64) error {
				return h.commandQuota(tx, input.OwnerID, creating, delta)
			},
			Mutate: func(tx *repository.Repository, existing *model.CanvasProject, before commands.Document, now time.Time) (commands.DocumentCommitMutation, error) {
				return legacyFixtureStep17CanvasMutation(tx, input, existing, before, now)
			},
		})
		if errors.Is(err, repository.ErrCanvasRevisionConflict) || errors.Is(err, canvasapp.ErrDocumentConflict) {
			return repository.ErrCreationConflict
		}
		if err != nil {
			return err
		}
		if res.Row == nil {
			return canvasapp.ErrUnavailable
		}
		raw, err := json.Marshal(res.Document)
		if err != nil {
			return err
		}
		out = legacyFixtureStep17CanvasSnapshot(res.Row, raw)
		return nil
	})
	return out, err
}

func legacyFixtureStep17CanvasMutation(tx *repository.Repository, input canvasapp.AgentDocumentWrite, existing *model.CanvasProject, before commands.Document, now time.Time) (commands.DocumentCommitMutation, error) {
	current, err := json.Marshal(before)
	if err != nil {
		return commands.DocumentCommitMutation{}, err
	}
	desired := input.Desired
	if input.ReconcileReferences {
		desired, err = canvasruntime.PrepareAgentDocumentRaw(current, desired, now)
		if err != nil {
			return commands.DocumentCommitMutation{}, err
		}
		if err := canvasruntime.ValidateOwnedReferences(tx, existing.UserID, desired); err != nil {
			return commands.DocumentCommitMutation{}, err
		}
		// Legacy Agent saves validate quota even when bookkeeping is the only change.
		policy, err := legacyFixtureStep17CanvasPolicy(tx)
		if err != nil {
			return commands.DocumentCommitMutation{}, err
		}
		usage, err := tx.UserStorageUsage(existing.UserID)
		if err != nil {
			return commands.DocumentCommitMutation{}, err
		}
		if err := taskmod.ValidateStructuredQuota(usage, "canvas", false, int64(len(desired)-len(current)), policy.Resource); err != nil {
			return commands.DocumentCommitMutation{}, err
		}
	}
	mutation, err := canvasapp.PrepareDocumentHistory(canvasapp.DocumentHistoryInput{
		CanvasID: existing.ID, Current: current, Before: input.Before, Desired: desired, Now: now,
	})
	if err != nil {
		return commands.DocumentCommitMutation{}, err
	}
	if mutation.NoOp {
		return commands.DocumentCommitMutation{NoOp: true}, nil
	}
	var doc commands.Document
	if err := json.Unmarshal(mutation.Document, &doc); err != nil {
		return commands.DocumentCommitMutation{}, err
	}
	return commands.DocumentCommitMutation{
		Document: doc, Title: mutation.Title, ProjectID: mutation.ProjectID, PreserveTitle: mutation.Title == nil,
	}, nil
}
