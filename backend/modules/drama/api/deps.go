package api

import (
	"context"
	"time"
)

// Authorizer actions. Access is implemented in assembly by the identity
// capability; the domain passes the trusted caller and the resolved target,
// never a body-supplied owner.
const (
	ActionRead    = "drama.read"
	ActionWrite   = "drama.write"
	ActionProduce = "drama.produce"
	ActionConfirm = "drama.confirm"
	ActionExport  = "drama.export"
	ActionAnalyze = "drama.analyze"
)

// AuthTarget is the resolved object reference handed to the access port.
type AuthTarget struct {
	WorkID      string
	OwnerUserID string
	ProjectID   string
	EpisodeID   string
}

// Access is the single permission axis for Drama. Assembly adapts the identity
// capability (ownership, tenant and feature); the domain only forwards trusted
// values. It returns ErrDenied/ErrNotFound classified errors.
type Access interface {
	Authorize(ctx context.Context, caller Caller, action string, target AuthTarget) error
}

// FeatureGate is the policy settings switch seam. Missing or unreadable
// settings must return an error, never a default-true.
type FeatureGate interface {
	Enabled(ctx context.Context, key string) (bool, error)
}

// ProjectWriteLease is the narrow admission lease returned by the Project
// write gate (modules/project/api.WriteGate.BeginWrite). The assembly adapter
// obtains it; Drama writes its own content between Begin and Commit and
// aborts on any error, so a project archive cannot race an admitted write.
type ProjectWriteLease struct {
	ID        string
	ProjectID string
	Kind      string
	TargetID  string
	Revision  int64
	ExpiresAt time.Time
}

// ProjectWriteGate is the narrow lease-based port to the Project owner's write
// gate. It is consulted only when a work has an explicit ProjectID; independent
// works never call it. The assembly adapter talks to modules/project/api and
// supplies the trusted project principal; Drama never guesses a relation from
// ID equality and never imports the project implementation.
type ProjectWriteGate interface {
	BeginWrite(ctx context.Context, caller Caller, projectID, workID, action string) (ProjectWriteLease, error)
	CommitWrite(ctx context.Context, caller Caller, leaseID string) error
	AbortWrite(ctx context.Context, caller Caller, leaseID string) error
}

// TaskReference is one frozen input reference of a generation task.
type TaskReference struct {
	ResourceID string
	Kind       string
	Role       string
}

// TaskSubmission is the narrow intent Drama hands to capability/task through
// the assembly adapter. Drama supplies intent and a stable idempotency key;
// Task owns leases, retries and submission snapshots.
type TaskSubmission struct {
	JobID                 string
	WorkID                string
	EpisodeID             string
	ShotID                string
	Kind                  string
	IdempotencyKey        string
	Capability            string
	Operation             string
	Model                 string
	Prompt                string
	Resolution            string
	Width                 int
	Height                int
	References            []TaskReference
	Options               map[string]any
	MaxChargeMicrocredits int64
}

// TaskHandle is the durable identity returned by a submission.
type TaskHandle struct {
	TaskID  string
	OrderID string
	Status  string
}

// TaskResource is one produced resource reported by a task snapshot. ID, Kind,
// Role and Name are the raw task-snapshot projection. For a media output that
// should become a Drama cut the Task adapter also resolves the produced
// resource through capability/assets and fills ResourceID (defaults to ID when
// empty), AssetID, AssetVersion and DurationMillis; Text carries a text output.
type TaskResource struct {
	ID             string
	Kind           string
	Role           string
	Name           string
	ResourceID     string
	AssetID        string
	AssetVersion   int
	DurationMillis int64
	Text           string
}

// TaskView is the subset of a task snapshot Drama needs for reconciliation.
type TaskView struct {
	TaskID           string
	OrderID          string
	Status           string
	BillingStatus    string
	ResultJSON       string
	TailFramePending bool
	Resources        []TaskResource
}

// Tasks is the assembly adapter to capability/task. Drama never opens task
// tables, claims worker leases or computes a quote.
type Tasks interface {
	Submit(ctx context.Context, caller Caller, submission TaskSubmission) (TaskHandle, error)
	Quote(ctx context.Context, caller Caller, submission TaskSubmission) (int64, error)
	Snapshot(ctx context.Context, caller Caller, taskID string) (TaskView, error)
}

// BillingOrder is the read-only billing projection used for reconciliation.
type BillingOrder struct {
	OrderID              string
	Status               string
	AmountMicrocredits   int64
	ActualMicrocredits   int64
	RefundedMicrocredits int64
}

// BillingReader reads the single billing ledger. Drama never writes money.
type BillingReader interface {
	Order(ctx context.Context, orderID string) (BillingOrder, error)
}

// WalletReader exposes the available balance so Drama can pause before
// dispatch when a quote exceeds it.
type WalletReader interface {
	Available(ctx context.Context, userID string) (int64, error)
}

// AssetVersion is one pinned asset version resolved by capability/assets.
type AssetVersion struct {
	AssetID        string
	Version        int
	AssetVersionID string
	ResourceID     string
}

// AssetCatalog is the narrow asset seam: pin validates owner and version before
// the reference is persisted. Drama never writes asset tables.
type AssetCatalog interface {
	Pin(ctx context.Context, ownerUserID, assetID string, version int) (AssetVersion, error)
}

// MediaProbe is the readability verdict for a stored resource.
type MediaProbe struct {
	Readable       bool
	Bytes          int64
	DurationMillis int64
	Reason         string
}

// MediaReader checks that a real stored resource is readable before a cut can
// complete. Missing readable media must never be reported as a finished cut.
type MediaReader interface {
	Readable(ctx context.Context, ownerUserID, resourceID string) (MediaProbe, error)
}

// RenderClip is one current shot clip in episode order.
type RenderClip struct {
	ShotID         string
	Index          int
	AssetID        string
	AssetVersion   int
	ResourceID     string
	DurationMillis int64
}

// RenderRequest asks the injected render executor to compose the current shot
// clips of one episode into its final cut.
type RenderRequest struct {
	Caller               Caller
	OwnerUserID          string
	WorkID               string
	EpisodeID            string
	AspectRatio          string
	OutputName           string
	Clips                []RenderClip
	TargetDurationMillis int64
}

// RenderResult is the final media produced by the render executor. The domain
// checks MediaReader.Readable before the final cut is recorded.
type RenderResult struct {
	AssetID        string
	AssetVersion   int
	ResourceID     string
	DurationMillis int64
	Bytes          int64
}

// Renderer is the real final-cut composition seam. A missing or failed real
// executor is reported as ErrUnavailable; Drama never fabricates a final cut.
type Renderer interface {
	Render(ctx context.Context, req RenderRequest) (RenderResult, error)
}

// ExportAssetRef is one authorized asset reference in an export manifest.
type ExportAssetRef struct {
	AssetID      string
	AssetVersion int
	ResourceID   string
	Kind         string
	Role         string
}

type ExportRequest struct {
	Caller   Caller
	Work     Work
	Manifest PackageManifest
	Assets   []ExportAssetRef
}

type ExportResult struct {
	ZipResourceID   string
	ZipBytes        int64
	CoverResourceID string
	CoverBytes      int64
	ManifestJSON    string
}

type ImportRequest struct {
	Caller      Caller
	Manifest    PackageManifest
	ZipResource string
}

type ImportExecution struct {
	ManifestJSON string
}

// Packager is the real export/import executor seam. It is only satisfied by an
// implementation that actually produces or reads the archive; Drama returns
// ErrUnavailable when the injected implementation is missing at the entry.
type Packager interface {
	Export(ctx context.Context, req ExportRequest) (ExportResult, error)
	Import(ctx context.Context, req ImportRequest) (ImportExecution, error)
}

// Store is the persistence contract of Drama. All writes stay inside the
// drama_* tables; cross-domain ids are stored as plain indexed values.
type Store interface {
	CreateWork(ctx context.Context, w Work) error
	Work(ctx context.Context, workID string) (Work, error)
	ListWorks(ctx context.Context, ownerUserID string) ([]Work, error)
	SaveWork(ctx context.Context, w Work, expectedRevision int) error

	ReplaceChapters(ctx context.Context, workID string, chapters []Chapter) error
	Chapters(ctx context.Context, workID string) ([]Chapter, error)

	CreateEpisodes(ctx context.Context, workID string, episodes []Episode) error
	Episodes(ctx context.Context, workID string) ([]Episode, error)
	Episode(ctx context.Context, episodeID string) (Episode, error)
	SaveEpisode(ctx context.Context, e Episode, expectedRevision int) error

	InsertCharacter(ctx context.Context, c Character) error
	CharacterByName(ctx context.Context, workID, name string) (Character, bool, error)
	Characters(ctx context.Context, workID string) ([]Character, error)

	AppendVersion(ctx context.Context, v Version) (Version, error)
	LatestVersion(ctx context.Context, kind, subjectID string) (Version, error)
	Versions(ctx context.Context, kind, subjectID string) ([]Version, error)

	ReplaceParagraphs(ctx context.Context, workID, episodeID string, paragraphs []Paragraph) error
	Paragraphs(ctx context.Context, episodeID string) ([]Paragraph, error)

	SaveStoryboard(ctx context.Context, version Version, shots []Shot) (Version, error)
	Shots(ctx context.Context, episodeID string) ([]Shot, error)
	Shot(ctx context.Context, shotID string) (Shot, error)

	ReplaceReferenceBindings(ctx context.Context, workID, episodeID, shotID string, bindings []ReferenceBinding) error
	ReferenceBindings(ctx context.Context, shotID string) ([]ReferenceBinding, error)

	UpsertCut(ctx context.Context, cut Cut) error
	Cuts(ctx context.Context, episodeID string) ([]Cut, error)
	MarkCutsStale(ctx context.Context, episodeID, shotID string, now time.Time) error

	AddConfirmation(ctx context.Context, c Confirmation) error
	Confirmations(ctx context.Context, episodeID string) ([]Confirmation, error)

	InsertJob(ctx context.Context, j Job) error
	Job(ctx context.Context, jobID string) (Job, error)
	JobsByWork(ctx context.Context, workID string) ([]Job, error)
	JobsByEpisode(ctx context.Context, episodeID string) ([]Job, error)
	JobsByShot(ctx context.Context, shotID string) ([]Job, error)
	JobByIdempotencyKey(ctx context.Context, key string) (Job, error)
	ClaimJob(ctx context.Context, jobID string, now time.Time) (bool, error)
	SaveJob(ctx context.Context, j Job) error

	InsertBillingItem(ctx context.Context, item BillingItem) error
	BillingItemByJob(ctx context.Context, jobID string) (BillingItem, error)
	SaveBillingItem(ctx context.Context, item BillingItem) error

	InsertReceipt(ctx context.Context, r Receipt) (bool, error)
	Receipts(ctx context.Context, jobID string) ([]Receipt, error)

	InsertPackage(ctx context.Context, p Package) error
	Package(ctx context.Context, packageID string) (Package, error)
	SavePackage(ctx context.Context, p Package) error
	Packages(ctx context.Context, workID string) ([]Package, error)
	InsertExportArtifact(ctx context.Context, a ExportArtifact) error
	ExportArtifacts(ctx context.Context, packageID string) ([]ExportArtifact, error)

	// ResourceReferenced reports whether any durable Drama row still names the
	// stored resource: reference bindings, cuts, job pinned refs, export
	// artifacts or package manifests (source/zip resource id). It is the
	// persistence answer behind ResourceReferenceCheck for delete arbitration:
	// a system-level existence read, not a caller-authorized one. Read/decode
	// failures return an error so the caller fails closed.
	ResourceReferenced(ctx context.Context, resourceID string) (bool, error)
}

// Deps is the complete dependency statement of modules/drama.
type Deps struct {
	Store    Store
	Access   Access
	Features FeatureGate
	Projects ProjectWriteGate
	Tasks    Tasks
	Billing  BillingReader
	Wallet   WalletReader
	Assets   AssetCatalog
	Media    MediaReader
	Renderer Renderer
	Packager Packager
	Now      func() time.Time
	NewID    func() (string, error)
}
