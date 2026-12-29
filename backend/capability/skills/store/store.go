// Package store is the SQL persistence adapter for capability/skills. It owns
// the ten skills tables and uses only foundation/tx and foundation/sqldb with
// portable `?` placeholders (no database/sql import, no dialect branches).
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/skills/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
)

// ErrMissingDB is returned when New is called without a database port.
var ErrMissingDB = errors.New("skills/store: Deps.DB is required")

// Deps is the store's dependency statement.
type Deps struct {
	DB tx.DB
}

// S is the skills SQL store implementing api.Store.
type S struct {
	db tx.DB
}

// New validates Deps.DB and freezes it.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	return &S{db: deps.DB}, nil
}

// ---------------------------------------------------------------------------
// Skill writes
// ---------------------------------------------------------------------------

// CreateSkill inserts a skill, its initial version and its package files in
// one transaction and invokes the optional audit callback.
func (s *S) CreateSkill(ctx context.Context, skill api.SkillSummary, version api.SkillVersion, files []api.SkillPackageFile, then func(tx.Tx) error) (api.SkillDetail, error) {
	tagsJSON, err := marshalTags(skill.Tags)
	if err != nil {
		return api.SkillDetail{}, err
	}
	err = s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := txn.Exec(ctx, insertSkillSQL,
			skill.ID, skill.Slug, skill.OwnerUserID, skill.Scope, skill.Name,
			skill.Summary, skill.Status, tagsJSON, skill.IconResourceID, skill.CategoryID,
			skill.CurrentVersionID, skill.VersionLabel, skill.FileCount, skill.TotalBytes,
			skill.Revision, sqldb.TimeText(skill.CreatedAt), sqldb.TimeText(skill.UpdatedAt),
		); err != nil {
			if sqldb.IsUniqueViolation(err) {
				return fmt.Errorf("%w: skill slug already exists", api.ErrConflict)
			}
			return err
		}
		if _, err := txn.Exec(ctx, insertVersionSQL,
			version.ID, version.SkillID, version.VersionLabel, version.Summary,
			version.CreatedBy, sqldb.TimeText(version.CreatedAt),
		); err != nil {
			return err
		}
		for _, f := range files {
			if _, err := txn.Exec(ctx, insertFileSQL,
				f.ID, f.SkillID, f.VersionID, f.Path, f.Content, f.MimeType,
				f.SizeBytes, sqldb.TimeText(f.CreatedAt), sqldb.TimeText(f.UpdatedAt),
			); err != nil {
				if sqldb.IsUniqueViolation(err) {
					return fmt.Errorf("%w: duplicate file path %q", api.ErrConflict, f.Path)
				}
				return err
			}
		}
		if then != nil {
			return then(txn)
		}
		return nil
	})
	if err != nil {
		return api.SkillDetail{}, err
	}
	return api.SkillDetail{
		SkillSummary: skill,
		Versions:     []api.SkillVersion{version},
		Files:        files,
	}, nil
}

// UpdateSkill overwrites mutable metadata guarded by expectedRevision CAS.
func (s *S) UpdateSkill(ctx context.Context, skill api.SkillSummary, expectedRevision int64, then func(tx.Tx) error) (api.SkillSummary, error) {
	tagsJSON, err := marshalTags(skill.Tags)
	if err != nil {
		return api.SkillSummary{}, err
	}
	err = s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, updateSkillMetaSQL,
			skill.Name, skill.Summary, tagsJSON, skill.IconResourceID, skill.CategoryID,
			skill.Revision, sqldb.TimeText(skill.UpdatedAt), skill.ID, expectedRevision,
		)
		if err != nil {
			return err
		}
		if affected == 0 {
			return classifyZeroRowWrite(ctx, txn, `SELECT revision FROM skills WHERE id = ?`, skill.ID, expectedRevision)
		}
		if then != nil {
			return then(txn)
		}
		return nil
	})
	if err != nil {
		return api.SkillSummary{}, err
	}
	return skill, nil
}

// UpdateSkillStatus transitions status guarded by expectedRevision CAS.
func (s *S) UpdateSkillStatus(ctx context.Context, id, status string, expectedRevision int64, updatedAt time.Time, then func(tx.Tx) error) (api.SkillSummary, error) {
	var updated api.SkillSummary
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, updateSkillStatusSQL,
			status, expectedRevision+1, sqldb.TimeText(updatedAt), id, expectedRevision,
		)
		if err != nil {
			return err
		}
		if affected == 0 {
			return classifyZeroRowWrite(ctx, txn, `SELECT revision FROM skills WHERE id = ?`, id, expectedRevision)
		}
		rows, err := txn.Query(ctx, selectSkillSummaryByIDSQL, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		if !rows.Next() {
			if err := rows.Err(); err != nil {
				return err
			}
			return api.ErrNotFound
		}
		updated, err = scanSkillSummary(rows)
		if err != nil {
			return err
		}
		if then != nil {
			return then(txn)
		}
		return nil
	})
	if err != nil {
		return api.SkillSummary{}, err
	}
	return updated, nil
}

// DeleteSkill removes a skill together with its versions, files, user states
// and curation assignments in one transaction. Agent defaults rows referencing
// the skill are intentionally preserved so dangling references surface to admins.
func (s *S) DeleteSkill(ctx context.Context, id string, then func(tx.Tx) error) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, `DELETE FROM skills WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrNotFound
		}
		if _, err := txn.Exec(ctx, `DELETE FROM skill_files WHERE skill_id = ?`, id); err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, `DELETE FROM skill_versions WHERE skill_id = ?`, id); err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, `DELETE FROM user_skill_states WHERE skill_id = ?`, id); err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, `DELETE FROM skill_curation_assignments WHERE skill_id = ?`, id); err != nil {
			return err
		}
		if then != nil {
			return then(txn)
		}
		return nil
	})
}

// SaveSkillFiles appends a new version and file set while enforcing
// current_version_id == baseVersionID compare-and-swap.
func (s *S) SaveSkillFiles(ctx context.Context, skillID, baseVersionID string, version api.SkillVersion, files []api.SkillPackageFile, updatedAt time.Time, then func(tx.Tx) error) (api.SaveSkillFilesResult, error) {
	var totalBytes int64
	for _, f := range files {
		totalBytes += f.SizeBytes
	}
	var out api.SaveSkillFilesResult
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		rows, err := txn.Query(ctx, `SELECT current_version_id, revision FROM skills WHERE id = ?`, skillID)
		if err != nil {
			return err
		}
		if !rows.Next() {
			err := rows.Err()
			_ = rows.Close()
			if err != nil {
				return err
			}
			return api.ErrNotFound
		}
		var currentVersionID string
		var currentRevision int64
		if err := rows.Scan(&currentVersionID, &currentRevision); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()
		if currentVersionID != baseVersionID {
			return api.ErrRevisionConflict
		}
		if _, err := txn.Exec(ctx, insertVersionSQL,
			version.ID, version.SkillID, version.VersionLabel, version.Summary,
			version.CreatedBy, sqldb.TimeText(version.CreatedAt),
		); err != nil {
			return err
		}
		for _, f := range files {
			if _, err := txn.Exec(ctx, insertFileSQL,
				f.ID, f.SkillID, f.VersionID, f.Path, f.Content, f.MimeType,
				f.SizeBytes, sqldb.TimeText(f.CreatedAt), sqldb.TimeText(f.UpdatedAt),
			); err != nil {
				if sqldb.IsUniqueViolation(err) {
					return fmt.Errorf("%w: duplicate file path %q", api.ErrConflict, f.Path)
				}
				return err
			}
		}
		nextRevision := currentRevision + 1
		affected, err := txn.Exec(ctx, updateSkillVersionCAS,
			version.ID, version.VersionLabel, len(files), totalBytes,
			nextRevision, sqldb.TimeText(updatedAt), skillID, baseVersionID,
		)
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrRevisionConflict
		}
		if then != nil {
			if err := then(txn); err != nil {
				return err
			}
		}
		out = api.SaveSkillFilesResult{
			SkillID:      skillID,
			VersionID:    version.ID,
			VersionLabel: version.VersionLabel,
			Revision:     nextRevision,
			FileCount:    len(files),
			TotalBytes:   totalBytes,
			Files:        files,
		}
		return nil
	})
	if err != nil {
		return api.SaveSkillFilesResult{}, err
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Skill reads
// ---------------------------------------------------------------------------

// GetSkill returns one skill with its version list, current files and caller state.
func (s *S) GetSkill(ctx context.Context, id, callerUserID string) (api.SkillDetail, bool, error) {
	rows, err := s.db.Query(ctx, selectSkillSummaryWithStateByIDSQL, callerUserID, id)
	if err != nil {
		return api.SkillDetail{}, false, err
	}
	if !rows.Next() {
		err := rows.Err()
		_ = rows.Close()
		return api.SkillDetail{}, false, err
	}
	summary, err := scanSkillSummaryWithState(rows)
	_ = rows.Close()
	if err != nil {
		return api.SkillDetail{}, false, err
	}
	versions, err := s.listVersions(ctx, summary.ID)
	if err != nil {
		return api.SkillDetail{}, false, err
	}
	files, err := s.ReadSkillFiles(ctx, summary.ID, summary.CurrentVersionID)
	if err != nil {
		return api.SkillDetail{}, false, err
	}
	return api.SkillDetail{
		SkillSummary: summary,
		Versions:     versions,
		Files:        files,
	}, true, nil
}

// GetSkillSummary reads a skill header without user state.
func (s *S) GetSkillSummary(ctx context.Context, id string) (api.SkillSummary, bool, error) {
	rows, err := s.db.Query(ctx, selectSkillSummaryByIDSQL, id)
	if err != nil {
		return api.SkillSummary{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return api.SkillSummary{}, false, rows.Err()
	}
	sk, err := scanSkillSummary(rows)
	return sk, err == nil, err
}

// ReadSkillFiles lists files for one skill version ordered by path.
func (s *S) ReadSkillFiles(ctx context.Context, skillID, versionID string) ([]api.SkillPackageFile, error) {
	rows, err := s.db.Query(ctx, selectFilesByVersionSQL, skillID, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := []api.SkillPackageFile{}
	for rows.Next() {
		f, err := scanSkillFile(rows)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, rows.Err()
}

// ListSkills returns one user catalog page plus scope counts independent of filters.
func (s *S) ListSkills(ctx context.Context, callerUserID string, query api.ListSkillsQuery) ([]api.SkillSummary, int64, api.SkillCounts, error) {
	counts, err := s.queryCounts(ctx, callerUserID)
	if err != nil {
		return nil, 0, api.SkillCounts{}, err
	}
	where, args := buildUserSkillsWhere(callerUserID, query)
	countSQL := `SELECT COUNT(*) FROM skills s LEFT JOIN user_skill_states u ON u.skill_id = s.id AND u.user_id = ?` + where
	countArgs := append([]any{callerUserID}, args...)
	countRows, err := s.db.Query(ctx, countSQL, countArgs...)
	if err != nil {
		return nil, 0, api.SkillCounts{}, err
	}
	var total int64
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			_ = countRows.Close()
			return nil, 0, api.SkillCounts{}, err
		}
	}
	if err := countRows.Err(); err != nil {
		_ = countRows.Close()
		return nil, 0, api.SkillCounts{}, err
	}
	_ = countRows.Close()

	offset := (query.Page - 1) * query.PageSize
	listSQL := selectSkillsWithStateBaseSQL + where + ` ORDER BY s.updated_at DESC, s.id DESC LIMIT ? OFFSET ?`
	listArgs := append(append([]any{callerUserID}, args...), query.PageSize, offset)
	rows, err := s.db.Query(ctx, listSQL, listArgs...)
	if err != nil {
		return nil, 0, api.SkillCounts{}, err
	}
	defer rows.Close()
	items := []api.SkillSummary{}
	for rows.Next() {
		sk, err := scanSkillSummaryWithState(rows)
		if err != nil {
			return nil, 0, api.SkillCounts{}, err
		}
		items = append(items, sk)
	}
	return items, total, counts, rows.Err()
}

// AdminListSkills returns one administrator page across all scopes and statuses.
func (s *S) AdminListSkills(ctx context.Context, query api.AdminSkillQuery) ([]api.SkillSummary, int64, error) {
	where, args := buildAdminSkillsWhere(query)
	countRows, err := s.db.Query(ctx, `SELECT COUNT(*) FROM skills s`+where, args...)
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			_ = countRows.Close()
			return nil, 0, err
		}
	}
	if err := countRows.Err(); err != nil {
		_ = countRows.Close()
		return nil, 0, err
	}
	_ = countRows.Close()

	offset := (query.Page - 1) * query.PageSize
	listSQL := selectSkillsBaseSQL + where + ` ORDER BY s.updated_at DESC, s.id DESC LIMIT ? OFFSET ?`
	listArgs := append(append([]any{}, args...), query.PageSize, offset)
	rows, err := s.db.Query(ctx, listSQL, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []api.SkillSummary{}
	for rows.Next() {
		sk, err := scanSkillSummary(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, sk)
	}
	return items, total, rows.Err()
}

// UpsertUserState updates favorite and/or added state for one (user, skill).
func (s *S) UpsertUserState(ctx context.Context, userID, skillID string, favorite, added *bool, updatedAt time.Time) (api.UserSkillState, error) {
	var state api.UserSkillState
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		rows, err := txn.Query(ctx, selectUserStateSQL, userID, skillID)
		if err != nil {
			return err
		}
		var (
			exists bool
			favInt int64
			addInt int64
			catID  string
			stamp  string
		)
		if rows.Next() {
			exists = true
			if err := rows.Scan(&favInt, &addInt, &catID, &stamp); err != nil {
				_ = rows.Close()
				return err
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()

		isFav := favInt != 0
		isAdd := addInt != 0
		if favorite != nil {
			isFav = *favorite
		}
		if added != nil {
			isAdd = *added
		}
		if exists {
			if _, err := txn.Exec(ctx, updateUserStateSQL,
				boolInt(isFav), boolInt(isAdd), sqldb.TimeText(updatedAt), userID, skillID,
			); err != nil {
				return err
			}
		} else {
			if _, err := txn.Exec(ctx, insertUserStateSQL,
				userID, skillID, boolInt(isFav), boolInt(isAdd), "", sqldb.TimeText(updatedAt),
			); err != nil {
				return err
			}
		}
		state = api.UserSkillState{
			UserID:            userID,
			SkillID:           skillID,
			IsFavorite:        isFav,
			IsAdded:           isAdd,
			LibraryCategoryID: catID,
			UpdatedAt:         updatedAt,
		}
		return nil
	})
	if err != nil {
		return api.UserSkillState{}, err
	}
	return state, nil
}

// AssignLibraryCategory assigns (or clears, when categoryID is empty) the personal
// library category of one skill in the user's state row, creating the row when
// it does not exist yet (favorite/added default to false). A non-empty category
// must exist and belong to userID. SQLite serialises writers; on PostgreSQL the
// ownership probe takes the category row lock (SELECT ... FOR UPDATE via
// LockRow), so a concurrent DeleteCategory either commits before the probe
// (rejected as not owned) or waits for this transaction and then clears the
// newly assigned state in its own UPDATE; no dangling id remains.
//
// Favorite/added flags are preserved when the row already exists.
func (s *S) AssignLibraryCategory(ctx context.Context, userID, skillID, categoryID string, updatedAt time.Time) (api.UserSkillState, error) {
	categoryID = strings.TrimSpace(categoryID)
	var state api.UserSkillState
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		if categoryID != "" {
			stmt := selectOwnedCategorySQL + sqldb.LockRow(selectOwnedCategorySQL, sqldb.DialectOf(txn))
			rows, err := txn.Query(ctx, stmt, categoryID, userID)
			if err != nil {
				return err
			}
			found := rows.Next()
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return err
			}
			_ = rows.Close()
			if !found {
				return fmt.Errorf("%w: library category %q does not exist or is not owned by the caller", api.ErrInvalidRequest, categoryID)
			}
		}

		rows, err := txn.Query(ctx, selectUserStateSQL, userID, skillID)
		if err != nil {
			return err
		}
		var (
			exists bool
			favInt int64
			addInt int64
			catID  string
			stamp  string
		)
		if rows.Next() {
			exists = true
			if err := rows.Scan(&favInt, &addInt, &catID, &stamp); err != nil {
				_ = rows.Close()
				return err
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()

		if exists {
			if _, err := txn.Exec(ctx, updateUserStateCategorySQL,
				categoryID, sqldb.TimeText(updatedAt), userID, skillID,
			); err != nil {
				return err
			}
		} else {
			favInt, addInt = 0, 0
			if _, err := txn.Exec(ctx, insertUserStateSQL,
				userID, skillID, 0, 0, categoryID, sqldb.TimeText(updatedAt),
			); err != nil {
				return err
			}
		}
		state = api.UserSkillState{
			UserID:            userID,
			SkillID:           skillID,
			IsFavorite:        favInt != 0,
			IsAdded:           addInt != 0,
			LibraryCategoryID: categoryID,
			UpdatedAt:         updatedAt,
		}
		return nil
	})
	if err != nil {
		return api.UserSkillState{}, err
	}
	return state, nil
}

// ListCategories returns all personal library categories owned by userID.
func (s *S) ListCategories(ctx context.Context, userID string) ([]api.SkillLibraryCategory, error) {
	rows, err := s.db.Query(ctx, selectCategoriesSQL, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.SkillLibraryCategory{}
	for rows.Next() {
		c, err := scanCategory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CreateCategory inserts one personal library category.
func (s *S) CreateCategory(ctx context.Context, cat api.SkillLibraryCategory) (api.SkillLibraryCategory, error) {
	_, err := s.db.Exec(ctx, insertCategorySQL,
		cat.ID, cat.UserID, cat.Name, cat.SortOrder,
		sqldb.TimeText(cat.CreatedAt), sqldb.TimeText(cat.UpdatedAt),
	)
	if err != nil {
		if sqldb.IsUniqueViolation(err) {
			return api.SkillLibraryCategory{}, fmt.Errorf("%w: category already exists", api.ErrConflict)
		}
		return api.SkillLibraryCategory{}, err
	}
	return cat, nil
}

// DeleteCategory removes one personal library category and clears references on
// the owner's user_skill_states rows.
func (s *S) DeleteCategory(ctx context.Context, userID, id string) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, `DELETE FROM skill_library_categories WHERE id = ? AND user_id = ?`, id, userID)
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrNotFound
		}
		if _, err := txn.Exec(ctx, `UPDATE user_skill_states SET library_category_id = '' WHERE user_id = ? AND library_category_id = ?`, userID, id); err != nil {
			return err
		}
		return nil
	})
}

// ListEnabledDefaults lists enabled agent skill defaults across the given scopes.
func (s *S) ListEnabledDefaults(ctx context.Context, scopes []string) ([]api.AgentSkillDefault, error) {
	if len(scopes) == 0 {
		return []api.AgentSkillDefault{}, nil
	}
	args := make([]any, 0, len(scopes))
	for _, sc := range scopes {
		args = append(args, sc)
	}
	stmt := `SELECT scope, skill_id, version_id, sort_order, enabled, revision, updated_by, updated_at
		FROM skill_agent_defaults
		WHERE enabled = 1 AND scope IN (` + sqltext.Placeholders(len(scopes)) + `)
		ORDER BY sort_order ASC, skill_id ASC`
	rows, err := s.db.Query(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.AgentSkillDefault{}
	for rows.Next() {
		var (
			item    api.AgentSkillDefault
			enabled int64
			stamp   string
		)
		if err := rows.Scan(&item.Scope, &item.SkillID, &item.VersionID, &item.SortOrder, &enabled, &item.Revision, &item.UpdatedBy, &stamp); err != nil {
			return nil, err
		}
		item.Enabled = enabled != 0
		if item.UpdatedAt, err = sqldb.ParseTimeText(stamp); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ListAddedSkillIDs returns skill IDs added by userID ordered by updated_at ascending.
func (s *S) ListAddedSkillIDs(ctx context.Context, userID string) ([]string, error) {
	rows, err := s.db.Query(ctx, `SELECT skill_id FROM user_skill_states WHERE user_id = ? AND is_added = 1 ORDER BY updated_at ASC, skill_id ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// Curation
// ---------------------------------------------------------------------------

// GetCuration reads the singleton curation settings, roots, categories and assignments.
func (s *S) GetCuration(ctx context.Context) (api.CurationSnapshot, error) {
	return s.readCuration(ctx, s.db)
}

func (s *S) readCuration(ctx context.Context, q interface {
	Query(ctx context.Context, stmt string, args ...any) (tx.Rows, error)
}) (api.CurationSnapshot, error) {
	snap := api.CurationSnapshot{
		Roots:       []api.CurationRoot{},
		Categories:  []api.CurationCategory{},
		Assignments: []api.CurationAssignment{},
	}
	setRows, err := q.Query(ctx, `SELECT revision, updated_by, updated_at FROM skill_curation_settings WHERE id = 1`)
	if err != nil {
		return api.CurationSnapshot{}, err
	}
	if setRows.Next() {
		var stamp string
		if err := setRows.Scan(&snap.Revision, &snap.UpdatedBy, &stamp); err != nil {
			_ = setRows.Close()
			return api.CurationSnapshot{}, err
		}
		if snap.UpdatedAt, err = sqldb.ParseTimeText(stamp); err != nil {
			_ = setRows.Close()
			return api.CurationSnapshot{}, err
		}
	}
	if err := setRows.Err(); err != nil {
		_ = setRows.Close()
		return api.CurationSnapshot{}, err
	}
	_ = setRows.Close()

	rootRows, err := q.Query(ctx, `SELECT id, root_tag, label, icon, sort_order, enabled FROM skill_curation_roots ORDER BY sort_order ASC, root_tag ASC`)
	if err != nil {
		return api.CurationSnapshot{}, err
	}
	for rootRows.Next() {
		var (
			r       api.CurationRoot
			enabled int64
		)
		if err := rootRows.Scan(&r.ID, &r.RootTag, &r.Label, &r.Icon, &r.SortOrder, &enabled); err != nil {
			_ = rootRows.Close()
			return api.CurationSnapshot{}, err
		}
		r.Enabled = enabled != 0
		snap.Roots = append(snap.Roots, r)
	}
	if err := rootRows.Err(); err != nil {
		_ = rootRows.Close()
		return api.CurationSnapshot{}, err
	}
	_ = rootRows.Close()

	catRows, err := q.Query(ctx, `SELECT id, root_tag, name, sort_order, enabled FROM skill_curation_categories ORDER BY sort_order ASC, name ASC`)
	if err != nil {
		return api.CurationSnapshot{}, err
	}
	for catRows.Next() {
		var (
			c       api.CurationCategory
			enabled int64
		)
		if err := catRows.Scan(&c.ID, &c.RootTag, &c.Name, &c.SortOrder, &enabled); err != nil {
			_ = catRows.Close()
			return api.CurationSnapshot{}, err
		}
		c.Enabled = enabled != 0
		snap.Categories = append(snap.Categories, c)
	}
	if err := catRows.Err(); err != nil {
		_ = catRows.Close()
		return api.CurationSnapshot{}, err
	}
	_ = catRows.Close()

	assignRows, err := q.Query(ctx, `SELECT skill_id, root_tag, category_id FROM skill_curation_assignments ORDER BY root_tag ASC, category_id ASC, skill_id ASC`)
	if err != nil {
		return api.CurationSnapshot{}, err
	}
	for assignRows.Next() {
		var a api.CurationAssignment
		if err := assignRows.Scan(&a.SkillID, &a.RootTag, &a.CategoryID); err != nil {
			_ = assignRows.Close()
			return api.CurationSnapshot{}, err
		}
		snap.Assignments = append(snap.Assignments, a)
	}
	if err := assignRows.Err(); err != nil {
		_ = assignRows.Close()
		return api.CurationSnapshot{}, err
	}
	_ = assignRows.Close()

	return snap, nil
}

// SaveCuration atomically replaces the curation tree guarded by expectedRevision CAS.
func (s *S) SaveCuration(ctx context.Context, actor string, in api.UpdateCurationInput, updatedAt time.Time, then func(tx.Tx) error) (api.CurationSnapshot, error) {
	var snap api.CurationSnapshot
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		rows, err := txn.Query(ctx, `SELECT revision FROM skill_curation_settings WHERE id = 1`)
		if err != nil {
			return err
		}
		var (
			exists  bool
			current int64
		)
		if rows.Next() {
			exists = true
			if err := rows.Scan(&current); err != nil {
				_ = rows.Close()
				return err
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()

		nextRevision := in.ExpectedRevision + 1
		stamp := sqldb.TimeText(updatedAt)
		if !exists {
			if in.ExpectedRevision != 0 {
				return api.ErrRevisionConflict
			}
			if _, err := txn.Exec(ctx, `INSERT INTO skill_curation_settings (id, revision, updated_by, updated_at) VALUES (1, ?, ?, ?)`, nextRevision, actor, stamp); err != nil {
				if sqldb.IsUniqueViolation(err) {
					return api.ErrRevisionConflict
				}
				return err
			}
		} else {
			if current != in.ExpectedRevision {
				return api.ErrRevisionConflict
			}
			affected, err := txn.Exec(ctx, `UPDATE skill_curation_settings SET revision = ?, updated_by = ?, updated_at = ? WHERE id = 1 AND revision = ?`, nextRevision, actor, stamp, in.ExpectedRevision)
			if err != nil {
				return err
			}
			if affected == 0 {
				return api.ErrRevisionConflict
			}
		}

		if _, err := txn.Exec(ctx, `DELETE FROM skill_curation_assignments`); err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, `DELETE FROM skill_curation_categories`); err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, `DELETE FROM skill_curation_roots`); err != nil {
			return err
		}
		for _, r := range in.Roots {
			if _, err := txn.Exec(ctx, `INSERT INTO skill_curation_roots (id, root_tag, label, icon, sort_order, enabled) VALUES (?, ?, ?, ?, ?, ?)`,
				r.ID, r.RootTag, r.Label, r.Icon, r.SortOrder, boolInt(r.Enabled)); err != nil {
				if sqldb.IsUniqueViolation(err) {
					return fmt.Errorf("%w: duplicate root_tag %q", api.ErrConflict, r.RootTag)
				}
				return err
			}
		}
		for _, c := range in.Categories {
			if _, err := txn.Exec(ctx, `INSERT INTO skill_curation_categories (id, root_tag, name, sort_order, enabled) VALUES (?, ?, ?, ?, ?)`,
				c.ID, c.RootTag, c.Name, c.SortOrder, boolInt(c.Enabled)); err != nil {
				return err
			}
		}
		for _, a := range in.Assignments {
			if _, err := txn.Exec(ctx, `INSERT INTO skill_curation_assignments (skill_id, root_tag, category_id) VALUES (?, ?, ?)`,
				a.SkillID, a.RootTag, a.CategoryID); err != nil {
				return err
			}
		}
		if then != nil {
			if err := then(txn); err != nil {
				return err
			}
		}
		snap, err = s.readCuration(ctx, txn)
		return err
	})
	if err != nil {
		return api.CurationSnapshot{}, err
	}
	return snap, nil
}

// ---------------------------------------------------------------------------
// Agent skill defaults
// ---------------------------------------------------------------------------

// GetAgentSkillDefaults loads configured defaults for one scope, preserving
// dangling references (missing skill or missing pinned version).
func (s *S) GetAgentSkillDefaults(ctx context.Context, scope string) (api.AgentSkillDefaultsSnapshot, error) {
	return s.readDefaults(ctx, s.db, scope)
}

func (s *S) readDefaults(ctx context.Context, q interface {
	Query(ctx context.Context, stmt string, args ...any) (tx.Rows, error)
}, scope string) (api.AgentSkillDefaultsSnapshot, error) {
	snap := api.AgentSkillDefaultsSnapshot{
		Scope: scope,
		Items: []api.AgentSkillDefault{},
	}
	rows, err := q.Query(ctx, selectDefaultsWithMetaSQL, scope)
	if err != nil {
		return api.AgentSkillDefaultsSnapshot{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			item         api.AgentSkillDefault
			enabled      int64
			stamp        string
			foundSkillID string
			foundVerID   string
			verFileCount int
			verBytes     int64
		)
		if err := rows.Scan(
			&item.Scope, &item.SkillID, &item.VersionID, &item.SortOrder, &enabled,
			&item.Revision, &item.UpdatedBy, &stamp,
			&foundSkillID, &item.SkillName, &item.SkillStatus,
			&item.FileCount, &item.TotalBytes,
			&foundVerID, &verFileCount, &verBytes,
		); err != nil {
			return api.AgentSkillDefaultsSnapshot{}, err
		}
		item.Enabled = enabled != 0
		if item.UpdatedAt, err = sqldb.ParseTimeText(stamp); err != nil {
			return api.AgentSkillDefaultsSnapshot{}, err
		}
		if foundSkillID == "" {
			item.Dangling = true
			item.FileCount = 0
			item.TotalBytes = 0
		} else if item.VersionID != "" {
			if foundVerID == "" {
				item.Dangling = true
			} else {
				item.FileCount = verFileCount
				item.TotalBytes = verBytes
			}
		}
		if item.Revision > snap.Revision {
			snap.Revision = item.Revision
			snap.UpdatedBy = item.UpdatedBy
			snap.UpdatedAt = item.UpdatedAt
		}
		snap.Items = append(snap.Items, item)
	}
	return snap, rows.Err()
}

// SaveAgentSkillDefaults replaces one scope's defaults guarded by expectedRevision CAS.
// Note: when all rows for a scope are replaced with an empty slice, no revision
// tombstone row is stored in skill_agent_defaults, so subsequent GET returns revision 0.
func (s *S) SaveAgentSkillDefaults(ctx context.Context, actor string, scope string, expectedRevision int64, items []api.AgentSkillDefaultInput, updatedAt time.Time, then func(tx.Tx) error) (api.AgentSkillDefaultsSnapshot, error) {
	var snap api.AgentSkillDefaultsSnapshot
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		rows, err := txn.Query(ctx, `SELECT COALESCE(MAX(revision), 0) FROM skill_agent_defaults WHERE scope = ?`, scope)
		if err != nil {
			return err
		}
		var current int64
		if rows.Next() {
			if err := rows.Scan(&current); err != nil {
				_ = rows.Close()
				return err
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()

		if current != expectedRevision {
			return api.ErrRevisionConflict
		}
		if _, err := txn.Exec(ctx, `DELETE FROM skill_agent_defaults WHERE scope = ?`, scope); err != nil {
			return err
		}
		nextRevision := expectedRevision + 1
		stamp := sqldb.TimeText(updatedAt)
		for _, it := range items {
			if _, err := txn.Exec(ctx, `INSERT INTO skill_agent_defaults (scope, skill_id, version_id, sort_order, enabled, revision, updated_by, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				scope, it.SkillID, it.VersionID, it.SortOrder, boolInt(it.Enabled), nextRevision, actor, stamp); err != nil {
				return err
			}
		}
		if then != nil {
			if err := then(txn); err != nil {
				return err
			}
		}
		snap, err = s.readDefaults(ctx, txn, scope)
		if err == nil && len(items) == 0 {
			snap.UpdatedBy = actor
			snap.UpdatedAt = updatedAt
		}
		return err
	})
	if err != nil {
		return api.AgentSkillDefaultsSnapshot{}, err
	}
	return snap, nil
}

// ---------------------------------------------------------------------------
// Internal helpers & SQL
// ---------------------------------------------------------------------------

func (s *S) listVersions(ctx context.Context, skillID string) ([]api.SkillVersion, error) {
	rows, err := s.db.Query(ctx, selectVersionsBySkillSQL, skillID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.SkillVersion{}
	for rows.Next() {
		var (
			v     api.SkillVersion
			stamp string
		)
		if err := rows.Scan(&v.ID, &v.SkillID, &v.VersionLabel, &v.Summary, &v.CreatedBy, &stamp); err != nil {
			return nil, err
		}
		if v.CreatedAt, err = sqldb.ParseTimeText(stamp); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *S) queryCounts(ctx context.Context, callerUserID string) (api.SkillCounts, error) {
	var c api.SkillCounts
	rows, err := s.db.Query(ctx, countUserScopesSQL, callerUserID, callerUserID, callerUserID, callerUserID, callerUserID)
	if err != nil {
		return api.SkillCounts{}, err
	}
	defer rows.Close()
	if rows.Next() {
		if err := rows.Scan(&c.Marketplace, &c.Mine, &c.Created, &c.Favorites, &c.Added); err != nil {
			return api.SkillCounts{}, err
		}
	}
	return c, rows.Err()
}

func buildUserSkillsWhere(callerUserID string, q api.ListSkillsQuery) (string, []any) {
	var clauses []string
	var args []any
	const visibleExpr = `(s.owner_user_id = ? OR (s.scope IN ('system', 'marketplace') AND s.status = 'published'))`
	switch q.Scope {
	case api.QueryScopeCreated:
		clauses = append(clauses, `s.owner_user_id = ?`)
		args = append(args, callerUserID)
	case api.QueryScopeFavorites:
		clauses = append(clauses, `COALESCE(u.is_favorite, 0) = 1 AND `+visibleExpr)
		args = append(args, callerUserID)
	case api.QueryScopeAdded:
		clauses = append(clauses, `COALESCE(u.is_added, 0) = 1 AND `+visibleExpr)
		args = append(args, callerUserID)
	case api.QueryScopeMine:
		clauses = append(clauses, `(s.owner_user_id = ? OR ((COALESCE(u.is_added, 0) = 1 OR COALESCE(u.is_favorite, 0) = 1) AND s.scope IN ('system', 'marketplace') AND s.status = 'published'))`)
		args = append(args, callerUserID)
	default: // marketplace
		clauses = append(clauses, `s.scope IN ('system', 'marketplace') AND s.status = 'published'`)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		pat := "%" + sqldb.EscapeLike(kw) + "%"
		clauses = append(clauses, `(s.name LIKE ? ESCAPE '\' OR s.summary LIKE ? ESCAPE '\' OR s.slug LIKE ? ESCAPE '\' OR s.tags_json LIKE ? ESCAPE '\')`)
		args = append(args, pat, pat, pat, pat)
	}
	if cat := strings.TrimSpace(q.CategoryID); cat != "" {
		clauses = append(clauses, `(s.category_id = ? OR COALESCE(u.library_category_id, '') = ? OR EXISTS (SELECT 1 FROM skill_curation_assignments ca WHERE ca.skill_id = s.id AND ca.category_id = ?))`)
		args = append(args, cat, cat, cat)
	}
	if len(clauses) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

func buildAdminSkillsWhere(q api.AdminSkillQuery) (string, []any) {
	var clauses []string
	var args []any
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		pat := "%" + sqldb.EscapeLike(kw) + "%"
		clauses = append(clauses, `(s.name LIKE ? ESCAPE '\' OR s.summary LIKE ? ESCAPE '\' OR s.slug LIKE ? ESCAPE '\')`)
		args = append(args, pat, pat, pat)
	}
	if st := strings.TrimSpace(q.Status); st != "" {
		clauses = append(clauses, `s.status = ?`)
		args = append(args, st)
	}
	if sc := strings.TrimSpace(q.Scope); sc != "" {
		clauses = append(clauses, `s.scope = ?`)
		args = append(args, sc)
	}
	if tag := strings.TrimSpace(q.Tag); tag != "" {
		pat := `%"` + sqldb.EscapeLike(tag) + `"%`
		clauses = append(clauses, `s.tags_json LIKE ? ESCAPE '\'`)
		args = append(args, pat)
	}
	if len(clauses) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

func classifyZeroRowWrite(ctx context.Context, txn tx.Tx, query, id string, expectedRevision int64) error {
	rows, err := txn.Query(ctx, query, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return api.ErrNotFound
	}
	var current int64
	if err := rows.Scan(&current); err != nil {
		return err
	}
	if current != expectedRevision {
		return api.ErrRevisionConflict
	}
	return api.ErrRevisionConflict
}

func scanSkillSummary(rows tx.Rows) (api.SkillSummary, error) {
	var (
		sk        api.SkillSummary
		tagsRaw   string
		createdAt string
		updatedAt string
	)
	if err := rows.Scan(
		&sk.ID, &sk.Slug, &sk.OwnerUserID, &sk.Scope, &sk.Name, &sk.Summary,
		&sk.Status, &tagsRaw, &sk.IconResourceID, &sk.CategoryID,
		&sk.CurrentVersionID, &sk.VersionLabel, &sk.FileCount, &sk.TotalBytes,
		&sk.Revision, &createdAt, &updatedAt,
	); err != nil {
		return api.SkillSummary{}, err
	}
	var err error
	if sk.Tags, err = unmarshalTags(tagsRaw); err != nil {
		return api.SkillSummary{}, err
	}
	if sk.CreatedAt, err = sqldb.ParseTimeText(createdAt); err != nil {
		return api.SkillSummary{}, err
	}
	if sk.UpdatedAt, err = sqldb.ParseTimeText(updatedAt); err != nil {
		return api.SkillSummary{}, err
	}
	return sk, nil
}

func scanSkillSummaryWithState(rows tx.Rows) (api.SkillSummary, error) {
	var (
		sk        api.SkillSummary
		tagsRaw   string
		createdAt string
		updatedAt string
		favInt    int64
		addInt    int64
	)
	if err := rows.Scan(
		&sk.ID, &sk.Slug, &sk.OwnerUserID, &sk.Scope, &sk.Name, &sk.Summary,
		&sk.Status, &tagsRaw, &sk.IconResourceID, &sk.CategoryID,
		&sk.CurrentVersionID, &sk.VersionLabel, &sk.FileCount, &sk.TotalBytes,
		&sk.Revision, &createdAt, &updatedAt,
		&favInt, &addInt, &sk.LibraryCategoryID,
	); err != nil {
		return api.SkillSummary{}, err
	}
	var err error
	if sk.Tags, err = unmarshalTags(tagsRaw); err != nil {
		return api.SkillSummary{}, err
	}
	if sk.CreatedAt, err = sqldb.ParseTimeText(createdAt); err != nil {
		return api.SkillSummary{}, err
	}
	if sk.UpdatedAt, err = sqldb.ParseTimeText(updatedAt); err != nil {
		return api.SkillSummary{}, err
	}
	sk.IsFavorite = favInt != 0
	sk.IsAdded = addInt != 0
	return sk, nil
}

func scanSkillFile(rows tx.Rows) (api.SkillPackageFile, error) {
	var (
		f         api.SkillPackageFile
		createdAt string
		updatedAt string
	)
	if err := rows.Scan(&f.ID, &f.SkillID, &f.VersionID, &f.Path, &f.Content, &f.MimeType, &f.SizeBytes, &createdAt, &updatedAt); err != nil {
		return api.SkillPackageFile{}, err
	}
	var err error
	if f.CreatedAt, err = sqldb.ParseTimeText(createdAt); err != nil {
		return api.SkillPackageFile{}, err
	}
	if f.UpdatedAt, err = sqldb.ParseTimeText(updatedAt); err != nil {
		return api.SkillPackageFile{}, err
	}
	return f, nil
}

func scanCategory(rows tx.Rows) (api.SkillLibraryCategory, error) {
	var (
		c         api.SkillLibraryCategory
		createdAt string
		updatedAt string
	)
	if err := rows.Scan(&c.ID, &c.UserID, &c.Name, &c.SortOrder, &createdAt, &updatedAt); err != nil {
		return api.SkillLibraryCategory{}, err
	}
	var err error
	if c.CreatedAt, err = sqldb.ParseTimeText(createdAt); err != nil {
		return api.SkillLibraryCategory{}, err
	}
	if c.UpdatedAt, err = sqldb.ParseTimeText(updatedAt); err != nil {
		return api.SkillLibraryCategory{}, err
	}
	return c, nil
}

func marshalTags(tags []string) (string, error) {
	if tags == nil {
		tags = []string{}
	}
	b, err := json.Marshal(tags)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func unmarshalTags(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return []string{}, nil
	}
	var tags []string
	if err := json.Unmarshal([]byte(raw), &tags); err != nil {
		return nil, err
	}
	if tags == nil {
		tags = []string{}
	}
	return tags, nil
}

// boolInt encodes booleans for INTEGER-affinity columns (0/1 across SQLite and PostgreSQL).
func boolInt(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

const (
	insertSkillSQL = `INSERT INTO skills
		(id, slug, owner_user_id, scope, name, summary, status, tags_json, icon_resource_id, category_id, current_version_id, version_label, file_count, total_bytes, revision, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	updateSkillMetaSQL = `UPDATE skills
		SET name = ?, summary = ?, tags_json = ?, icon_resource_id = ?, category_id = ?, revision = ?, updated_at = ?
		WHERE id = ? AND revision = ?`

	updateSkillStatusSQL = `UPDATE skills
		SET status = ?, revision = ?, updated_at = ?
		WHERE id = ? AND revision = ?`

	updateSkillVersionCAS = `UPDATE skills
		SET current_version_id = ?, version_label = ?, file_count = ?, total_bytes = ?, revision = ?, updated_at = ?
		WHERE id = ? AND current_version_id = ?`

	insertVersionSQL = `INSERT INTO skill_versions
		(id, skill_id, version_label, summary, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`

	insertFileSQL = `INSERT INTO skill_files
		(id, skill_id, version_id, path, content, mime_type, size_bytes, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`

	selectSkillsBaseSQL = `SELECT s.id, s.slug, s.owner_user_id, s.scope, s.name, s.summary, s.status, s.tags_json,
		s.icon_resource_id, s.category_id, s.current_version_id, s.version_label, s.file_count, s.total_bytes,
		s.revision, s.created_at, s.updated_at FROM skills s`

	selectSkillSummaryByIDSQL = selectSkillsBaseSQL + ` WHERE s.id = ?`

	selectSkillsWithStateBaseSQL = `SELECT s.id, s.slug, s.owner_user_id, s.scope, s.name, s.summary, s.status, s.tags_json,
		s.icon_resource_id, s.category_id, s.current_version_id, s.version_label, s.file_count, s.total_bytes,
		s.revision, s.created_at, s.updated_at,
		COALESCE(u.is_favorite, 0), COALESCE(u.is_added, 0), COALESCE(u.library_category_id, '')
		FROM skills s
		LEFT JOIN user_skill_states u ON u.skill_id = s.id AND u.user_id = ?`

	selectSkillSummaryWithStateByIDSQL = selectSkillsWithStateBaseSQL + ` WHERE s.id = ?`

	selectVersionsBySkillSQL = `SELECT id, skill_id, version_label, summary, created_by, created_at
		FROM skill_versions WHERE skill_id = ? ORDER BY created_at DESC, id DESC`

	selectFilesByVersionSQL = `SELECT id, skill_id, version_id, path, content, mime_type, size_bytes, created_at, updated_at
		FROM skill_files WHERE skill_id = ? AND version_id = ? ORDER BY path ASC`

	selectUserStateSQL = `SELECT is_favorite, is_added, library_category_id, updated_at
		FROM user_skill_states WHERE user_id = ? AND skill_id = ?`

	insertUserStateSQL = `INSERT INTO user_skill_states
		(user_id, skill_id, is_favorite, is_added, library_category_id, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`

	updateUserStateSQL = `UPDATE user_skill_states
		SET is_favorite = ?, is_added = ?, updated_at = ?
		WHERE user_id = ? AND skill_id = ?`

	updateUserStateCategorySQL = `UPDATE user_skill_states
		SET library_category_id = ?, updated_at = ?
		WHERE user_id = ? AND skill_id = ?`

	selectOwnedCategorySQL = `SELECT 1 FROM skill_library_categories WHERE id = ? AND user_id = ?`

	selectCategoriesSQL = `SELECT id, user_id, name, sort_order, created_at, updated_at
		FROM skill_library_categories WHERE user_id = ? ORDER BY sort_order ASC, name ASC, id ASC`

	insertCategorySQL = `INSERT INTO skill_library_categories
		(id, user_id, name, sort_order, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`

	countUserScopesSQL = `SELECT
		COALESCE(SUM(CASE WHEN s.scope IN ('system', 'marketplace') AND s.status = 'published' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN s.owner_user_id = ? OR ((COALESCE(u.is_added, 0) = 1 OR COALESCE(u.is_favorite, 0) = 1) AND s.scope IN ('system', 'marketplace') AND s.status = 'published') THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN s.owner_user_id = ? THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN COALESCE(u.is_favorite, 0) = 1 AND (s.owner_user_id = ? OR (s.scope IN ('system', 'marketplace') AND s.status = 'published')) THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN COALESCE(u.is_added, 0) = 1 AND (s.owner_user_id = ? OR (s.scope IN ('system', 'marketplace') AND s.status = 'published')) THEN 1 ELSE 0 END), 0)
		FROM skills s
		LEFT JOIN user_skill_states u ON u.skill_id = s.id AND u.user_id = ?`

	selectDefaultsWithMetaSQL = `SELECT d.scope, d.skill_id, d.version_id, d.sort_order, d.enabled,
		d.revision, d.updated_by, d.updated_at,
		COALESCE(s.id, ''), COALESCE(s.name, ''), COALESCE(s.status, ''),
		COALESCE(s.file_count, 0), COALESCE(s.total_bytes, 0),
		COALESCE(v.id, ''),
		COALESCE((SELECT COUNT(*) FROM skill_files f WHERE f.skill_id = d.skill_id AND f.version_id = d.version_id), 0),
		COALESCE((SELECT SUM(f.size_bytes) FROM skill_files f WHERE f.skill_id = d.skill_id AND f.version_id = d.version_id), 0)
		FROM skill_agent_defaults d
		LEFT JOIN skills s ON s.id = d.skill_id
		LEFT JOIN skill_versions v ON v.id = d.version_id AND v.skill_id = d.skill_id
		WHERE d.scope = ?
		ORDER BY d.sort_order ASC, d.skill_id ASC`
)
