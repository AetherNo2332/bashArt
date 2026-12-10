package drama

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
)

// Narrow ports. They exist so the domain rules can be consumed without the
// repository, and so a later migration has one declared boundary instead of
// reaching into app. app currently calls *repository.Repository directly;
// DRAMA-STORE-01 tracks moving those call sites behind these interfaces.

// ProjectStore reads the production control row.
type ProjectStore interface {
	DramaProduction(projectID string) (*model.DramaProduction, error)
}

// EpisodeStore reads the episode tree. Every read is scoped by project or
// episode id resolved by the caller from an already-authorized production.
type EpisodeStore interface {
	DramaEpisode(projectID string, id string) (*model.DramaEpisode, error)
	DramaEpisodes(projectID string) ([]model.DramaEpisode, error)
	DramaShots(episodeID string) ([]model.DramaShot, error)
	DramaSegments(episodeID string) ([]model.DramaSegment, error)
	DramaCasts(projectID string) ([]model.DramaCast, error)
}

// Store is the read surface the domain rules need.
type Store interface {
	ProjectStore
	EpisodeStore
}

// Tx is the write surface. Every update is revision-guarded so a stale
// scheduler round cannot overwrite a user edit made in between.
type Tx interface {
	Store
	UpdateDramaEpisodeIfRevision(id string, revision int64, fields json.RawMessage) (bool, error)
	UpdateDramaSegmentRevision(id string, revision int64, fields json.RawMessage) (bool, error)
	SaveDramaSegmentOverride(segment model.DramaSegment) error
	SaveDramaSegmentReferenceFields(episodeID string, index int, fields json.RawMessage) error
	AppendDramaEpisodes(production *model.DramaProduction, episodes []model.DramaEpisode, expectedCursor int) error
}

// TaskTrigger submits one drama job to the global task control plane. The
// caller must write the task, the drama job row and the control binding in the
// same transaction; this port deliberately has no binding-free overload.
// *task.ControlService satisfies it.
type TaskTrigger interface {
	Submit(ctx context.Context, principal identity.Principal, submission task.Submission) (task.Handle, error)
}

// Grantor mints the bounded grant a drama submission binds to. Authority comes
// only from the server-side principal; *task.ControlService satisfies it.
type Grantor interface {
	GrantForTarget(ctx context.Context, principal identity.Principal, target task.TargetRef) (identity.Grant, error)
}
