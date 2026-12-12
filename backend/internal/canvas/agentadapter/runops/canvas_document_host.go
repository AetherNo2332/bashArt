package runops

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/authz"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

// ReadAgentDocument preserves the caller's read transaction and the exact
// transaction-bound principal used for target authorization.
func ReadAgentDocument(repo *repository.Repository, ctx context.Context, ownerID, canvasID string) (canvasapp.AgentDocumentSnapshot, error) {
	if repo == nil || ctx == nil {
		return canvasapp.AgentDocumentSnapshot{}, canvasapp.ErrUnavailable
	}
	var out canvasapp.AgentDocumentSnapshot
	read := func(tx *repository.Repository) error {
		if _, err := CanvasPrincipal(ctx, tx, ownerID, canvasID, identity.CapabilityRead); err != nil {
			return err
		}
		row, _, doc, err := tx.CanvasDocumentMap(ownerID, canvasID)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		out = CanvasSnapshot(row, raw)
		return nil
	}
	var err error
	if repo.InTransaction() {
		err = read(repo.WithContext(ctx))
	} else {
		err = repo.CanvasReadTransaction(ctx, read)
	}
	return out, err
}

// SaveAgentDocument keeps authorization, quota and history inside one canvas
// transaction and reports revision conflicts as creation conflicts.
func SaveAgentDocument(repo *repository.Repository, ctx context.Context, input canvasapp.AgentDocumentWrite, models func(*repository.Repository) (*logicalmodel.Runtime, error)) (canvasapp.AgentDocumentSnapshot, error) {
	if repo == nil || models == nil || ctx == nil {
		return canvasapp.AgentDocumentSnapshot{}, canvasapp.ErrUnavailable
	}
	var out canvasapp.AgentDocumentSnapshot
	err := repo.CanvasAtomicWrite(ctx, input.OwnerID, input.CanvasID, func(tx *repository.Repository) error {
		principal, err := CanvasPrincipal(ctx, tx, input.OwnerID, input.CanvasID, identity.CapabilityWrite)
		if err != nil {
			return err
		}
		cmds, err := StrictCanvasCommands(tx, models)
		if err != nil {
			return err
		}
		res, err := cmds.CommitDocument(ctx, commands.DocumentCommitRequest{
			Principal: principal, CanvasID: input.CanvasID, ClientID: "program:bridge",
			Surface: repository.CanvasChangeSurfaceAgent, Actor: repository.CanvasChangeActorAgent,
			ActorKind: commands.ActorKindAgent, LeaseHolder: repository.LeaseHolder{Kind: repository.LeaseHolderAgent},
			ExpectedRevision: &input.ExpectedRevision, PreserveHistory: true, HistoryReason: "automatic",
			QuotaCheck: func(tx *repository.Repository, creating bool, delta int64) error {
				return commandQuota(tx, input.OwnerID, creating, delta)
			},
			Mutate: func(tx *repository.Repository, existing *model.CanvasProject, before commands.Document, now time.Time) (commands.DocumentCommitMutation, error) {
				return canvasDocumentMutation(tx, input, existing, before, now)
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
		out = CanvasSnapshot(res.Row, raw)
		return nil
	})
	return out, err
}

func canvasDocumentMutation(tx *repository.Repository, input canvasapp.AgentDocumentWrite, existing *model.CanvasProject, before commands.Document, now time.Time) (commands.DocumentCommitMutation, error) {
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
		policy, err := runtimePolicy(tx)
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

// CanvasPrincipal mints account facts from the exact transaction store and
// authorizes the requested canvas capability there.
func CanvasPrincipal(ctx context.Context, tx *repository.Repository, ownerID, canvasID string, requested identity.Capability) (identity.Principal, error) {
	if tx == nil || ctx == nil {
		return identity.Principal{}, canvasapp.ErrUnavailable
	}
	user, err := tx.User(ownerID)
	if err != nil {
		return identity.Principal{}, err
	}
	facts, err := modelaccess.AccountFacts(user, modelaccess.DefaultCapabilities())
	if err != nil {
		return identity.Principal{}, CanvasPrincipalError(err)
	}
	principal, err := authz.NewFactory().User(facts)
	if err != nil {
		return identity.Principal{}, CanvasPrincipalError(err)
	}
	authorizer, err := canvasadapter.NewAuthorizer(canvasadapter.AuthorizerOptions{Repository: tx})
	if err != nil {
		return identity.Principal{}, err
	}
	_, err = authorizer.Authorize(ctx, principal, requested, identity.ResourceRef{Kind: canvasadapter.KindCanvas, ID: canvasID})
	return principal, err
}

func CanvasPrincipalError(err error) error {
	if errors.Is(err, modelaccess.ErrAccountRequired) || errors.Is(err, modelaccess.ErrUnsupportedRole) || errors.Is(err, authz.ErrInvalidUserFacts) || errors.Is(err, authz.ErrAccountNotActive) {
		return kernel.WrapAppError(403, "当前账号无法访问画布", err)
	}
	return err
}

func CanvasSnapshot(row *model.CanvasProject, raw json.RawMessage) canvasapp.AgentDocumentSnapshot {
	return canvasapp.AgentDocumentSnapshot{
		OwnerID: row.UserID, CanvasID: row.ID, Title: row.Title, ProjectID: row.ProjectID,
		Revision: row.Revision, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, Document: raw,
	}
}
