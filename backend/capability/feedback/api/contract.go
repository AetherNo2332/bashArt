// axis: feedback.api.contract | root: Feedback

// Package api is the only public surface of capability/feedback: the user
// submission axis (submit one item, page the caller's own items), the
// administrator triage axis (page every item, handle one item) and the
// delete-arbitration read projection over attachment resource ids. It exports
// no entities, no store types and no functions.
package api

import (
	"context"
	"time"
)

// Feedback kind vocabulary. A kind is a triage category, never an
// authorization decision.
const (
	KindBug         = "bug"
	KindFeature     = "feature"
	KindImprovement = "improvement"
	KindOther       = "other"
)

// Feedback lifecycle vocabulary. pending is the row's initial state, resolved
// is the terminal "acted on" state and closed is the terminal "won't act"
// state; processing is the intermediate "under review" state.
const (
	StatusPending    = "pending"
	StatusProcessing = "processing"
	StatusResolved   = "resolved"
	StatusClosed     = "closed"
)

// Pagination bounds shared by both listings.
const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

// Feedback attachment kinds admitted by the submission gate. A feedback
// attachment is a screenshot or a short clip: arbitrary file / model / entity
// resources are refused at submit time even when they exist in assets.
const (
	AttachmentKindImage = "image"
	AttachmentKindVideo = "video"
)

// Feedback is one user feedback row. AttachmentResourceIDs holds stored asset
// resource ids only: the capability never stores a payload, a URL or a file
// name, so an attachment whose resource is gone is detectable by the owner.
//
// UserName and UserEmail are the submitter's identity facts frozen at submit
// time: a point-in-time snapshot redundancy. The read path serves them from
// this row only and never joins the identity table; the facts are minted
// server-side from the resolved session, never accepted from the submission
// payload. Contact is the submitter's own reachability note; a blank contact
// fell back to the snapshot email, then the snapshot username, at submission.
//
// AdminNote is internal: it never reaches the submitter's projection. Reply is
// the administrator answer the submitter may read, and RepliedAt is the instant
// that answer was written (nil while Reply is empty).
type Feedback struct {
	ID                    string     `json:"id"`
	UserID                string     `json:"user_id"`
	UserName              string     `json:"user_name"`
	UserEmail             string     `json:"user_email"`
	Title                 string     `json:"title"`
	Content               string     `json:"content"`
	Contact               string     `json:"contact"`
	Kind                  string     `json:"kind"`
	Status                string     `json:"status"`
	AdminNote             string     `json:"admin_note,omitempty"`
	Reply                 string     `json:"reply,omitempty"`
	RepliedAt             *time.Time `json:"replied_at,omitempty"`
	HandledBy             string     `json:"handled_by,omitempty"`
	HandledAt             *time.Time `json:"handled_at,omitempty"`
	AttachmentResourceIDs []string   `json:"attachment_resource_ids"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
}

// FeedbackPage is one page of feedback rows plus the total matching count.
type FeedbackPage struct {
	Items    []Feedback `json:"items"`
	Total    int64      `json:"total"`
	Page     int        `json:"page"`
	PageSize int        `json:"page_size"`
}

// MyFeedbackQuery pages the authenticated caller's own listing. Page is
// 1-based.
type MyFeedbackQuery struct {
	Page     int `json:"page,omitempty"`
	PageSize int `json:"page_size,omitempty"`
}

// AdminFeedbackQuery pages the administrator listing. Page is 1-based; an
// empty Status, Kind or Keyword matches every row. Keyword is a free-text
// substring matched against title, content and contact with an escaped LIKE
// pattern. Its wire query key is `q` (the handler reads params.Get("q")), not
// `keyword`.
type AdminFeedbackQuery struct {
	Page     int    `json:"page,omitempty"`
	PageSize int    `json:"page_size,omitempty"`
	Status   string `json:"status,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Keyword  string `json:"q,omitempty"`
}

// SubmitFeedbackInput is the caller's submission payload. The owner is always
// the resolved session, never a field of this payload: the payload carries no
// user id, no user name and no user email — those facts are snapshotted
// server-side from the authenticated session. Contact is the optional
// reachability note; a blank contact falls back to the snapshot facts.
type SubmitFeedbackInput struct {
	Title                 string   `json:"title"`
	Content               string   `json:"content"`
	Kind                  string   `json:"kind"`
	Contact               string   `json:"contact"`
	AttachmentResourceIDs []string `json:"attachment_resource_ids"`
}

// HandleFeedbackInput is the administrator's triage payload: the new status
// plus optional note and reply. A nil AdminNote leaves the stored internal note
// unchanged; a nil Reply leaves the stored answer unchanged, while a non-nil
// empty Reply clears both the answer and its stamp.
type HandleFeedbackInput struct {
	Status    string  `json:"status"`
	AdminNote *string `json:"admin_note"`
	Reply     *string `json:"reply"`
}

// HandlingUpdate is the triage write: the administrator's decision plus the
// handling stamp. Only the mutable triage columns are carried; the submitted
// title, content, kind and attachment ids are never rewritten here. RepliedAt is
// nil exactly when Reply is empty.
// seam: feedback/triage / 落库 triage 写投影（store 端口形状），不出 wire
type HandlingUpdate struct {
	ID        string
	Status    string
	AdminNote string
	Reply     string
	RepliedAt *time.Time
	HandledBy string
	HandledAt time.Time
	UpdatedAt time.Time
}

// SubjectSnapshot is the resolved authenticated caller's identity facts as
// minted by the identity capability. Feedback freezes a copy onto the row at
// submit time; it never re-reads the identity directory on a later read.
// seam: feedback/intake / identity 身份事实快照冻结投影，不出 wire
type SubjectSnapshot struct {
	UserID    string
	UserName  string
	UserEmail string
}

// AttachmentMeta is the read projection of one stored attachment resource
// owned by capability/assets. This capability stores only the opaque resource
// id and never copies name / kind / size / URL onto its row; the metadata is
// read at submit time only to prove existence, ownership and an admitted kind.
// seam: feedback/intake / assets 附件元数据窄读投影，不出 wire
type AttachmentMeta struct {
	ResourceID string
	Name       string
	Kind       string
	SizeBytes  int64
}

// FeedbackSubmitter is the authenticated caller's write axis.
type FeedbackSubmitter interface {
	SubmitFeedback(ctx context.Context, userID string, in SubmitFeedbackInput) (Feedback, error)
}

// FeedbackReader is the authenticated caller's own read axis.
type FeedbackReader interface {
	MyFeedbacks(ctx context.Context, userID string, query MyFeedbackQuery) (FeedbackPage, error)
}

// FeedbackAdmin is the administrator's triage axis.
type FeedbackAdmin interface {
	PageFeedbacks(ctx context.Context, query AdminFeedbackQuery) (FeedbackPage, error)
	HandleFeedback(ctx context.Context, actor, id string, in HandleFeedbackInput) (Feedback, error)
	// DeleteFeedback hard-deletes one row. Nothing is archived: closed is the
	// terminal lifecycle state and an explicit delete is final. The row's
	// attachment ids stop being referenced, so capability/assets delete
	// arbitration no longer sees them.
	DeleteFeedback(ctx context.Context, actor, id string) error
}

// ResourceReferenceCheck is the delete-arbitration read projection: whether any
// feedback row still names one stored resource as an attachment. It is a
// system-level existence check, not a caller-facing read: it takes no caller,
// returns no content and grants nothing. capability/assets has already verified
// ownership and only uses the answer to decide whether physical deletion is
// safe, so any read error fails closed.
type ResourceReferenceCheck interface {
	ResourceReferenced(ctx context.Context, resourceID string) (bool, error)
}
