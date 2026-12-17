// Package store is the SQL persistence adapter of modules/critique. It owns
// critique_rubrics, critique_reports, critique_review_jobs and
// critique_review_steps: immutable report/rubric rows, revisioned job and step
// rows and owner/scope isolation. No other domain table is read or written.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
	"bashart/backend/modules/critique/api"
)

// Dialect is the shared pure foundation/sqltext vocabulary.
type Dialect = sqltext.Dialect

const (
	Postgres = sqltext.Postgres
	SQLite   = sqltext.SQLite
)

// Deps is the critique store's complete dependency statement.
type Deps struct {
	DB      tx.DB
	Dialect Dialect
	Now     func() time.Time
}

// S is the critique SQL store.
type S struct {
	db      tx.DB
	dialect Dialect
	now     func() time.Time
}

// New validates the store dependencies.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, errors.New("critique/store: DB is required")
	}
	if deps.Now == nil {
		return nil, errors.New("critique/store: Now is required")
	}
	dialect := deps.Dialect
	if dialect == "" {
		dialect = Postgres
	}
	if dialect != Postgres && dialect != SQLite {
		return nil, errors.New("critique/store: dialect must be postgres or sqlite")
	}
	return &S{db: deps.DB, dialect: dialect, now: deps.Now}, nil
}

func (s *S) sql(statement string) string {
	return sqltext.Rebind(statement, string(s.dialect))
}

func (s *S) one(ctx context.Context, statement string, scan func(tx.Rows) error, args ...any) error {
	rows, err := s.db.Query(ctx, s.sql(statement), args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return sql.ErrNoRows
	}
	return scan(rows)
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseStamp(raw string) (time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, raw)
}

// ---- rubrics ----

// PutRubric inserts an immutable rubric version. Replaying the identical
// version and payload is a no-op; a different payload for the same version is
// refused and never overwrites the stored row.
func (s *S) PutRubric(ctx context.Context, rubric api.RubricVersion) error {
	if strings.TrimSpace(rubric.Version) == "" || len(rubric.Payload) == 0 || !json.Valid(rubric.Payload) {
		return fmt.Errorf("%w: rubric version and valid payload are required", api.ErrInvalid)
	}
	if rubric.CreatedAt.IsZero() {
		rubric.CreatedAt = s.now().UTC()
	}
	affected, err := s.db.Exec(ctx, s.sql(`INSERT INTO critique_rubrics (version, payload_json, created_at)
VALUES (?, ?, ?) ON CONFLICT (version) DO NOTHING`), rubric.Version, string(rubric.Payload), stamp(rubric.CreatedAt))
	if err != nil {
		return fmt.Errorf("critique/store: put rubric: %w", err)
	}
	if affected > 0 {
		return nil
	}
	existing, err := s.GetRubric(ctx, rubric.Version)
	if err != nil {
		return err
	}
	if string(existing.Payload) != string(rubric.Payload) {
		return fmt.Errorf("%w: rubric version %q already exists with a different payload", api.ErrConflict, rubric.Version)
	}
	return nil
}

// GetRubric reads one immutable rubric version.
func (s *S) GetRubric(ctx context.Context, version string) (api.RubricVersion, error) {
	var (
		out        api.RubricVersion
		payload    string
		createdRaw string
	)
	err := s.one(ctx, `SELECT version, payload_json, created_at FROM critique_rubrics WHERE version = ?`,
		func(rows tx.Rows) error { return rows.Scan(&out.Version, &payload, &createdRaw) }, version)
	if errors.Is(err, sql.ErrNoRows) {
		return api.RubricVersion{}, fmt.Errorf("%w: rubric %q", api.ErrRubricMissing, version)
	}
	if err != nil {
		return api.RubricVersion{}, fmt.Errorf("critique/store: get rubric: %w", err)
	}
	out.Payload = json.RawMessage(payload)
	created, err := parseStamp(createdRaw)
	if err != nil {
		return api.RubricVersion{}, fmt.Errorf("critique/store: rubric created_at: %w", err)
	}
	out.CreatedAt = created
	return out, nil
}

// ---- reports ----

const reportColumns = `id, owner_user_id, scope_type, scope_id, source_object_id, source_version,
source_kind, version, input_fingerprint, rubric_version, status, payload_json, created_at`

func scanReport(scanner interface{ Scan(...any) error }) (api.CritiqueReport, error) {
	var (
		report     api.CritiqueReport
		payload    string
		createdRaw string
	)
	if err := scanner.Scan(&report.ID, &report.OwnerUserID, &report.Source.Scope.Type, &report.Source.Scope.ID,
		&report.Source.ObjectID, &report.Source.Version, &report.Source.Kind, &report.Version,
		&report.InputFingerprint, &report.RubricVersion, &report.Status, &payload, &createdRaw); err != nil {
		return api.CritiqueReport{}, err
	}
	report.Payload = json.RawMessage(payload)
	created, err := parseStamp(createdRaw)
	if err != nil {
		return api.CritiqueReport{}, err
	}
	report.CreatedAt = created
	return report, nil
}

// sameReportContent compares the immutable content of a report. The stored
// status (current/superseded) and the store-assigned version are derived state
// and do not take part in the identity of an idempotent replay.
func sameReportContent(existing, incoming api.CritiqueReport) bool {
	if existing.ID != incoming.ID || existing.OwnerUserID != incoming.OwnerUserID ||
		existing.Source != incoming.Source || existing.InputFingerprint != incoming.InputFingerprint ||
		existing.RubricVersion != incoming.RubricVersion || string(existing.Payload) != string(incoming.Payload) {
		return false
	}
	if incoming.Version != 0 && incoming.Version != existing.Version {
		return false
	}
	// CreatedAt is the append timestamp of the first writer; a replay of the
	// same job may carry a later clock reading and still names the same report.
	return true
}

// AppendReportVersion appends one immutable report version to the lineage
// (owner + scope + source object). The store assigns the next version when
// report.Version is zero, supersedes the previous current row in the same
// transaction and never updates an existing row's payload. A replay of the same
// report id with identical content returns the stored row; a different body
// under the same id or a version that is not the next one is a conflict.
func (s *S) AppendReportVersion(ctx context.Context, report api.CritiqueReport) (api.CritiqueReport, error) {
	if strings.TrimSpace(report.ID) == "" || strings.TrimSpace(report.OwnerUserID) == "" ||
		strings.TrimSpace(report.Source.Scope.Type) == "" || strings.TrimSpace(report.Source.Scope.ID) == "" ||
		strings.TrimSpace(report.Source.ObjectID) == "" || strings.TrimSpace(report.Source.Version) == "" ||
		strings.TrimSpace(report.Source.Kind) == "" || strings.TrimSpace(report.InputFingerprint) == "" ||
		strings.TrimSpace(report.RubricVersion) == "" || len(report.Payload) == 0 || !json.Valid(report.Payload) {
		return api.CritiqueReport{}, fmt.Errorf("%w: report identity, fingerprint, rubric, payload and source are required", api.ErrInvalid)
	}
	if report.Version < 0 {
		return api.CritiqueReport{}, fmt.Errorf("%w: report version must not be negative", api.ErrInvalid)
	}
	if report.CreatedAt.IsZero() {
		report.CreatedAt = s.now().UTC()
	}
	var out api.CritiqueReport
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		existing, found, err := getReportByID(ctx, s, txn, report.ID)
		if err != nil {
			return err
		}
		if found {
			if existing.OwnerUserID != report.OwnerUserID {
				return fmt.Errorf("%w: report id %q is not available", api.ErrConflict, report.ID)
			}
			if sameReportContent(existing, report) {
				out = existing
				return nil
			}
			return fmt.Errorf("%w: report %q already exists with different content", api.ErrConflict, report.ID)
		}
		var maxVersion int
		rows, err := txn.Query(ctx, s.sql(`SELECT COALESCE(MAX(version), 0) FROM critique_reports
WHERE owner_user_id = ? AND scope_type = ? AND scope_id = ? AND source_object_id = ?`),
			report.OwnerUserID, report.Source.Scope.Type, report.Source.Scope.ID, report.Source.ObjectID)
		if err != nil {
			return fmt.Errorf("critique/store: next report version: %w", err)
		}
		if rows.Next() {
			if err := rows.Scan(&maxVersion); err != nil {
				rows.Close()
				return err
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		next := maxVersion + 1
		if report.Version != 0 && report.Version != next {
			return fmt.Errorf("%w: report version %d is not the next version %d", api.ErrConflict, report.Version, next)
		}
		report.Version = next
		report.Status = api.ReportCurrent
		if _, err := txn.Exec(ctx, s.sql(`UPDATE critique_reports SET status = ?
WHERE owner_user_id = ? AND scope_type = ? AND scope_id = ? AND source_object_id = ? AND status = ?`),
			api.ReportSuperseded, report.OwnerUserID, report.Source.Scope.Type, report.Source.Scope.ID,
			report.Source.ObjectID, api.ReportCurrent); err != nil {
			return fmt.Errorf("critique/store: supersede report: %w", err)
		}
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO critique_reports (`+reportColumns+`)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), report.ID, report.OwnerUserID, report.Source.Scope.Type,
			report.Source.Scope.ID, report.Source.ObjectID, report.Source.Version, report.Source.Kind,
			report.Version, report.InputFingerprint, report.RubricVersion, report.Status, string(report.Payload),
			stamp(report.CreatedAt)); err != nil {
			return fmt.Errorf("%w: append report version: %v", api.ErrConflict, err)
		}
		out = report
		return nil
	})
	if err != nil {
		if errors.Is(err, api.ErrConflict) || errors.Is(err, api.ErrInvalid) ||
			errors.Is(err, api.ErrNotFound) {
			return api.CritiqueReport{}, err
		}
		return api.CritiqueReport{}, fmt.Errorf("%w: append report version: %v", api.ErrConflict, err)
	}
	return out, nil
}

func getReportByID(ctx context.Context, s *S, q interface {
	Query(context.Context, string, ...any) (tx.Rows, error)
}, reportID string) (api.CritiqueReport, bool, error) {
	rows, err := q.Query(ctx, s.sql(`SELECT `+reportColumns+` FROM critique_reports WHERE id = ?`), reportID)
	if err != nil {
		return api.CritiqueReport{}, false, fmt.Errorf("critique/store: get report: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.CritiqueReport{}, false, err
		}
		return api.CritiqueReport{}, false, nil
	}
	report, err := scanReport(rows)
	if err != nil {
		return api.CritiqueReport{}, false, err
	}
	return report, true, rows.Err()
}

// GetReport reads one report owned by the caller. A foreign report is reported
// exactly like a missing one.
func (s *S) GetReport(ctx context.Context, caller api.Caller, reportID string) (api.CritiqueReport, error) {
	if strings.TrimSpace(caller.UserID) == "" {
		return api.CritiqueReport{}, api.ErrNotFound
	}
	var out api.CritiqueReport
	err := s.one(ctx, `SELECT `+reportColumns+` FROM critique_reports WHERE id = ? AND owner_user_id = ?`,
		func(rows tx.Rows) error {
			report, scanErr := scanReport(rows)
			out = report
			return scanErr
		}, reportID, caller.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return api.CritiqueReport{}, api.ErrNotFound
	}
	if err != nil {
		return api.CritiqueReport{}, fmt.Errorf("critique/store: get report: %w", err)
	}
	return out, nil
}

// ListReports returns the caller's report versions for one source lineage
// (scope + object, all source versions), newest first. source.Kind and
// source.Version only narrow the result when supplied; history across input
// versions is the default.
func (s *S) ListReports(ctx context.Context, caller api.Caller, source api.SourceRef) ([]api.CritiqueReport, error) {
	if strings.TrimSpace(caller.UserID) == "" || strings.TrimSpace(source.Scope.Type) == "" ||
		strings.TrimSpace(source.Scope.ID) == "" || strings.TrimSpace(source.ObjectID) == "" {
		return nil, fmt.Errorf("%w: caller and source scope/object are required", api.ErrInvalid)
	}
	query := `SELECT ` + reportColumns + ` FROM critique_reports
WHERE owner_user_id = ? AND scope_type = ? AND scope_id = ? AND source_object_id = ?`
	args := []any{caller.UserID, source.Scope.Type, source.Scope.ID, source.ObjectID}
	if strings.TrimSpace(source.Kind) != "" {
		query += ` AND source_kind = ?`
		args = append(args, source.Kind)
	}
	if strings.TrimSpace(source.Version) != "" {
		query += ` AND source_version = ?`
		args = append(args, source.Version)
	}
	query += ` ORDER BY version DESC`
	rows, err := s.db.Query(ctx, s.sql(query), args...)
	if err != nil {
		return nil, fmt.Errorf("critique/store: list reports: %w", err)
	}
	defer rows.Close()
	out := []api.CritiqueReport{}
	for rows.Next() {
		report, err := scanReport(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, report)
	}
	return out, rows.Err()
}

// ---- jobs ----

const jobColumns = `id, owner_user_id, scope_type, scope_id, source_object_id, source_version, source_kind,
input_fingerprint, rubric_version, intent_json, max_charge_microcredits, request_key, request_hash,
status, revision, report_id, error_code, created_at, updated_at, finished_at`

func scanJob(scanner interface{ Scan(...any) error }) (api.ReviewJob, error) {
	var (
		job                         api.ReviewJob
		intentJSON                  string
		createdRaw, updatedRaw, fin string
	)
	if err := scanner.Scan(&job.ID, &job.OwnerUserID, &job.Source.Scope.Type, &job.Source.Scope.ID,
		&job.Source.ObjectID, &job.Source.Version, &job.Source.Kind, &job.InputFingerprint,
		&job.RubricVersion, &intentJSON, &job.MaxChargeMicrocredits, &job.IdempotencyKey, &job.RequestHash,
		&job.Status, &job.Revision, &job.ReportID, &job.ErrorCode, &createdRaw, &updatedRaw, &fin); err != nil {
		return api.ReviewJob{}, err
	}
	if err := json.Unmarshal([]byte(intentJSON), &job.Intent); err != nil {
		return api.ReviewJob{}, err
	}
	var err error
	if job.CreatedAt, err = parseStamp(createdRaw); err != nil {
		return api.ReviewJob{}, err
	}
	if job.UpdatedAt, err = parseStamp(updatedRaw); err != nil {
		return api.ReviewJob{}, err
	}
	if job.FinishedAt, err = parseStamp(fin); err != nil {
		return api.ReviewJob{}, err
	}
	return job, nil
}

// CreateJob inserts one review job. If the optional (owner, request_key) unique
// slot is already taken, the existing winner is returned with created=false.
func (s *S) CreateJob(ctx context.Context, job api.ReviewJob) (api.ReviewJob, bool, error) {
	if strings.TrimSpace(job.ID) == "" || strings.TrimSpace(job.OwnerUserID) == "" ||
		strings.TrimSpace(job.Source.Scope.Type) == "" || strings.TrimSpace(job.Source.Scope.ID) == "" ||
		strings.TrimSpace(job.Source.ObjectID) == "" || strings.TrimSpace(job.Source.Version) == "" ||
		strings.TrimSpace(job.Source.Kind) == "" || strings.TrimSpace(job.InputFingerprint) == "" ||
		strings.TrimSpace(job.RubricVersion) == "" || strings.TrimSpace(job.Status) == "" {
		return api.ReviewJob{}, false, fmt.Errorf("%w: review job identity, source, fingerprint, rubric and status are required", api.ErrInvalid)
	}
	if job.Revision == 0 {
		job.Revision = 1
	}
	if job.CreatedAt.IsZero() {
		job.CreatedAt = s.now().UTC()
	}
	if job.UpdatedAt.IsZero() {
		job.UpdatedAt = job.CreatedAt
	}
	intentJSON, err := json.Marshal(job.Intent)
	if err != nil {
		return api.ReviewJob{}, false, fmt.Errorf("%w: intent cannot be encoded", api.ErrInvalid)
	}
	affected, err := s.db.Exec(ctx, s.sql(`INSERT INTO critique_review_jobs (`+jobColumns+`)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`),
		job.ID, job.OwnerUserID, job.Source.Scope.Type, job.Source.Scope.ID, job.Source.ObjectID,
		job.Source.Version, job.Source.Kind, job.InputFingerprint, job.RubricVersion, string(intentJSON),
		job.MaxChargeMicrocredits, job.IdempotencyKey, job.RequestHash, job.Status, job.Revision,
		job.ReportID, job.ErrorCode, stamp(job.CreatedAt), stamp(job.UpdatedAt), stamp(job.FinishedAt))
	if err != nil {
		return api.ReviewJob{}, false, fmt.Errorf("critique/store: create job: %w", err)
	}
	if affected > 0 {
		return job, true, nil
	}
	if job.IdempotencyKey != "" {
		existing, found, lookupErr := s.JobByRequestKey(ctx, job.OwnerUserID, job.IdempotencyKey)
		if lookupErr != nil {
			return api.ReviewJob{}, false, lookupErr
		}
		if found {
			return existing, false, nil
		}
	}
	return api.ReviewJob{}, false, fmt.Errorf("%w: review job %q already exists", api.ErrConflict, job.ID)
}

// GetJob reads one review job owned by the caller.
func (s *S) GetJob(ctx context.Context, caller api.Caller, jobID string) (api.ReviewJob, error) {
	if strings.TrimSpace(caller.UserID) == "" {
		return api.ReviewJob{}, api.ErrNotFound
	}
	var out api.ReviewJob
	err := s.one(ctx, `SELECT `+jobColumns+` FROM critique_review_jobs WHERE id = ? AND owner_user_id = ?`,
		func(rows tx.Rows) error {
			job, scanErr := scanJob(rows)
			out = job
			return scanErr
		}, jobID, caller.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return api.ReviewJob{}, api.ErrNotFound
	}
	if err != nil {
		return api.ReviewJob{}, fmt.Errorf("critique/store: get job: %w", err)
	}
	return out, nil
}

// JobByRequestKey loads the idempotent job slot of one owner.
func (s *S) JobByRequestKey(ctx context.Context, ownerUserID, requestKey string) (api.ReviewJob, bool, error) {
	if strings.TrimSpace(ownerUserID) == "" || strings.TrimSpace(requestKey) == "" {
		return api.ReviewJob{}, false, nil
	}
	var out api.ReviewJob
	err := s.one(ctx, `SELECT `+jobColumns+` FROM critique_review_jobs WHERE owner_user_id = ? AND request_key = ?`,
		func(rows tx.Rows) error {
			job, scanErr := scanJob(rows)
			out = job
			return scanErr
		}, ownerUserID, requestKey)
	if errors.Is(err, sql.ErrNoRows) {
		return api.ReviewJob{}, false, nil
	}
	if err != nil {
		return api.ReviewJob{}, false, fmt.Errorf("critique/store: job by request key: %w", err)
	}
	return out, true, nil
}

// JobByReportID loads the owner's job that produced a report, if any.
func (s *S) JobByReportID(ctx context.Context, caller api.Caller, reportID string) (api.ReviewJob, bool, error) {
	if strings.TrimSpace(caller.UserID) == "" || strings.TrimSpace(reportID) == "" {
		return api.ReviewJob{}, false, nil
	}
	var out api.ReviewJob
	err := s.one(ctx, `SELECT `+jobColumns+` FROM critique_review_jobs
WHERE report_id = ? AND owner_user_id = ? ORDER BY created_at DESC, id DESC LIMIT 1`,
		func(rows tx.Rows) error {
			job, scanErr := scanJob(rows)
			out = job
			return scanErr
		}, reportID, caller.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return api.ReviewJob{}, false, nil
	}
	if err != nil {
		return api.ReviewJob{}, false, fmt.Errorf("critique/store: job by report id: %w", err)
	}
	return out, true, nil
}

// ListJobs returns the caller's review jobs for one source lineage, newest
// first. source.Version narrows to one pinned version when supplied.
func (s *S) ListJobs(ctx context.Context, caller api.Caller, source api.SourceRef) ([]api.ReviewJob, error) {
	if strings.TrimSpace(caller.UserID) == "" || strings.TrimSpace(source.Scope.Type) == "" ||
		strings.TrimSpace(source.Scope.ID) == "" || strings.TrimSpace(source.ObjectID) == "" {
		return nil, fmt.Errorf("%w: caller and source scope/object are required", api.ErrInvalid)
	}
	query := `SELECT ` + jobColumns + ` FROM critique_review_jobs
WHERE owner_user_id = ? AND scope_type = ? AND scope_id = ? AND source_object_id = ?`
	args := []any{caller.UserID, source.Scope.Type, source.Scope.ID, source.ObjectID}
	if strings.TrimSpace(source.Kind) != "" {
		query += ` AND source_kind = ?`
		args = append(args, source.Kind)
	}
	if strings.TrimSpace(source.Version) != "" {
		query += ` AND source_version = ?`
		args = append(args, source.Version)
	}
	query += ` ORDER BY created_at DESC, id DESC`
	rows, err := s.db.Query(ctx, s.sql(query), args...)
	if err != nil {
		return nil, fmt.Errorf("critique/store: list jobs: %w", err)
	}
	defer rows.Close()
	out := []api.ReviewJob{}
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, job)
	}
	return out, rows.Err()
}

// UpdateJob writes the mutable lifecycle fields of a job only when its
// revision still equals expectedRevision. The stored revision increments by one.
func (s *S) UpdateJob(ctx context.Context, job api.ReviewJob, expectedRevision int64) (api.ReviewJob, error) {
	if strings.TrimSpace(job.ID) == "" || strings.TrimSpace(job.OwnerUserID) == "" {
		return api.ReviewJob{}, fmt.Errorf("%w: job id and owner are required", api.ErrInvalid)
	}
	if job.UpdatedAt.IsZero() {
		job.UpdatedAt = s.now().UTC()
	}
	intentJSON, err := json.Marshal(job.Intent)
	if err != nil {
		return api.ReviewJob{}, fmt.Errorf("%w: intent cannot be encoded", api.ErrInvalid)
	}
	affected, err := s.db.Exec(ctx, s.sql(`UPDATE critique_review_jobs
SET input_fingerprint = ?, rubric_version = ?, intent_json = ?, max_charge_microcredits = ?,
    status = ?, report_id = ?, error_code = ?, updated_at = ?, finished_at = ?, revision = revision + 1
WHERE id = ? AND owner_user_id = ? AND revision = ?`),
		job.InputFingerprint, job.RubricVersion, string(intentJSON), job.MaxChargeMicrocredits,
		job.Status, job.ReportID, job.ErrorCode, stamp(job.UpdatedAt), stamp(job.FinishedAt),
		job.ID, job.OwnerUserID, expectedRevision)
	if err != nil {
		return api.ReviewJob{}, fmt.Errorf("critique/store: update job: %w", err)
	}
	if affected == 0 {
		var exists int
		lookup := s.one(ctx, `SELECT 1 FROM critique_review_jobs WHERE id = ? AND owner_user_id = ?`,
			func(rows tx.Rows) error { return rows.Scan(&exists) }, job.ID, job.OwnerUserID)
		if errors.Is(lookup, sql.ErrNoRows) {
			return api.ReviewJob{}, api.ErrNotFound
		}
		if lookup != nil {
			return api.ReviewJob{}, lookup
		}
		return api.ReviewJob{}, fmt.Errorf("%w: review job was modified by another request", api.ErrConflict)
	}
	job.Revision = expectedRevision + 1
	return job, nil
}

// ---- review steps ----

const stepColumns = `id, job_id, owner_user_id, seq, kind, dimension, status, task_id, idempotency_key,
input_fingerprint, input_json, result_json, budget_microcredits, attempt, revision, error_code,
created_at, updated_at, finished_at`

func scanStep(scanner interface{ Scan(...any) error }) (api.ReviewStep, error) {
	var (
		step                                api.ReviewStep
		createdRaw, updatedRaw, finishedRaw string
	)
	if err := scanner.Scan(&step.ID, &step.JobID, &step.OwnerUserID, &step.Seq, &step.Kind, &step.Dimension,
		&step.Status, &step.TaskID, &step.IdempotencyKey, &step.InputFingerprint, &step.InputJSON,
		&step.ResultJSON, &step.BudgetMicrocredits, &step.Attempt, &step.Revision, &step.ErrorCode,
		&createdRaw, &updatedRaw, &finishedRaw); err != nil {
		return api.ReviewStep{}, err
	}
	var err error
	if step.CreatedAt, err = parseStamp(createdRaw); err != nil {
		return api.ReviewStep{}, err
	}
	if step.UpdatedAt, err = parseStamp(updatedRaw); err != nil {
		return api.ReviewStep{}, err
	}
	if step.FinishedAt, err = parseStamp(finishedRaw); err != nil {
		return api.ReviewStep{}, err
	}
	return step, nil
}

// InsertSteps inserts the initial plan of a review atomically. Unique
// (job_id, kind, dimension) and (owner_user_id, idempotency_key) slots are
// enforced by the database.
func (s *S) InsertSteps(ctx context.Context, steps []api.ReviewStep) error {
	if len(steps) == 0 {
		return nil
	}
	for _, step := range steps {
		if strings.TrimSpace(step.ID) == "" || strings.TrimSpace(step.JobID) == "" ||
			strings.TrimSpace(step.OwnerUserID) == "" || strings.TrimSpace(step.Kind) == "" ||
			strings.TrimSpace(step.Status) == "" || strings.TrimSpace(step.IdempotencyKey) == "" {
			return fmt.Errorf("%w: step identity, owner, kind, status and idempotency key are required", api.ErrInvalid)
		}
	}
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		for _, step := range steps {
			if step.Revision == 0 {
				step.Revision = 1
			}
			if step.CreatedAt.IsZero() {
				step.CreatedAt = s.now().UTC()
			}
			if step.UpdatedAt.IsZero() {
				step.UpdatedAt = step.CreatedAt
			}
			if _, err := txn.Exec(ctx, s.sql(`INSERT INTO critique_review_steps (`+stepColumns+`)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), step.ID, step.JobID,
				step.OwnerUserID, step.Seq, step.Kind, step.Dimension, step.Status, step.TaskID,
				step.IdempotencyKey, step.InputFingerprint, step.InputJSON, step.ResultJSON,
				step.BudgetMicrocredits, step.Attempt, step.Revision, step.ErrorCode, stamp(step.CreatedAt),
				stamp(step.UpdatedAt), stamp(step.FinishedAt)); err != nil {
				return fmt.Errorf("%w: insert review step: %v", api.ErrConflict, err)
			}
		}
		return nil
	})
}

// ListSteps returns the caller's steps of one job in plan order. A foreign job
// yields no rows; callers resolve the job first and get ErrNotFound there.
func (s *S) ListSteps(ctx context.Context, caller api.Caller, jobID string) ([]api.ReviewStep, error) {
	if strings.TrimSpace(caller.UserID) == "" || strings.TrimSpace(jobID) == "" {
		return nil, fmt.Errorf("%w: caller and job id are required", api.ErrInvalid)
	}
	rows, err := s.db.Query(ctx, s.sql(`SELECT `+stepColumns+` FROM critique_review_steps
WHERE job_id = ? AND owner_user_id = ? ORDER BY seq ASC, id ASC`), jobID, caller.UserID)
	if err != nil {
		return nil, fmt.Errorf("critique/store: list steps: %w", err)
	}
	defer rows.Close()
	out := []api.ReviewStep{}
	for rows.Next() {
		step, err := scanStep(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, step)
	}
	return out, rows.Err()
}

// UpdateStep writes the mutable lifecycle fields of a step only when its
// revision still equals expectedRevision. The stored revision increments by one.
func (s *S) UpdateStep(ctx context.Context, step api.ReviewStep, expectedRevision int64) (api.ReviewStep, error) {
	if strings.TrimSpace(step.ID) == "" || strings.TrimSpace(step.OwnerUserID) == "" {
		return api.ReviewStep{}, fmt.Errorf("%w: step id and owner are required", api.ErrInvalid)
	}
	if step.UpdatedAt.IsZero() {
		step.UpdatedAt = s.now().UTC()
	}
	affected, err := s.db.Exec(ctx, s.sql(`UPDATE critique_review_steps
SET status = ?, task_id = ?, idempotency_key = ?, input_fingerprint = ?, input_json = ?, result_json = ?,
    budget_microcredits = ?, attempt = ?, error_code = ?, updated_at = ?, finished_at = ?, revision = revision + 1
WHERE id = ? AND owner_user_id = ? AND revision = ?`),
		step.Status, step.TaskID, step.IdempotencyKey, step.InputFingerprint, step.InputJSON, step.ResultJSON,
		step.BudgetMicrocredits, step.Attempt, step.ErrorCode, stamp(step.UpdatedAt), stamp(step.FinishedAt),
		step.ID, step.OwnerUserID, expectedRevision)
	if err != nil {
		return api.ReviewStep{}, fmt.Errorf("critique/store: update step: %w", err)
	}
	if affected == 0 {
		var exists int
		lookup := s.one(ctx, `SELECT 1 FROM critique_review_steps WHERE id = ? AND owner_user_id = ?`,
			func(rows tx.Rows) error { return rows.Scan(&exists) }, step.ID, step.OwnerUserID)
		if errors.Is(lookup, sql.ErrNoRows) {
			return api.ReviewStep{}, api.ErrNotFound
		}
		if lookup != nil {
			return api.ReviewStep{}, lookup
		}
		return api.ReviewStep{}, fmt.Errorf("%w: review step was modified by another request", api.ErrConflict)
	}
	step.Revision = expectedRevision + 1
	return step, nil
}

// ---- neutral tx adapters (local to this store) ----

type sqlDB struct{ conn *sql.DB }

// WrapSQL adapts a standard library connection pool to the store port.
func WrapSQL(conn *sql.DB) tx.DB { return &sqlDB{conn: conn} }

func (s *sqlDB) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	result, err := s.conn.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *sqlDB) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.conn.QueryContext(ctx, statement, args...)
}

func (s *sqlDB) Atomic(ctx context.Context, fn func(tx.Tx) error) error {
	txn, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(&sqlTx{tx: txn}); err != nil {
		_ = txn.Rollback()
		return err
	}
	return txn.Commit()
}

type sqlTx struct{ tx *sql.Tx }

func (s *sqlTx) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	result, err := s.tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *sqlTx) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.tx.QueryContext(ctx, statement, args...)
}

var (
	_ tx.Tx             = (*sqlTx)(nil)
	_ tx.DB             = (*sqlDB)(nil)
	_ api.Store         = (*S)(nil)
	_ api.CritiqueStore = (*S)(nil)
)
