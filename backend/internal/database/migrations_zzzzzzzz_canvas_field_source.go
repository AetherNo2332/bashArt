package database

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/canvas/fieldsource"
	"yingce/backend/internal/model"
)

// CurrentSchemaVersion introduces S1 structured canvas entity and field rows
// (canvas_entities, canvas_fields) and losslessly backfills active projects.
const CurrentSchemaVersion int64 = 115

const canvasStructuredFieldSourceChecksum = "sha256:canvas-structured-field-source-v115-20261204"

func init() {
	schemaMigrations = append(schemaMigrations, migration{
		version:  CurrentSchemaVersion,
		name:     "canvas_structured_field_source",
		checksum: canvasStructuredFieldSourceChecksum,
		apply:    migrateCanvasStructuredSource,
	})
}

func migrateCanvasStructuredSource(tx *gorm.DB) error {
	if err := tx.AutoMigrate(&model.CanvasEntity{}, &model.CanvasField{}); err != nil {
		return fmt.Errorf("create canvas field source tables: %w", err)
	}
	var projects []model.CanvasProject
	return tx.Order("id ASC").FindInBatches(&projects, 100, func(batch *gorm.DB, _ int) error {
		for i := range projects {
			if err := backfillCanvasProjectFields(tx, &projects[i]); err != nil {
				return err
			}
		}
		return nil
	}).Error
}

func backfillCanvasProjectFields(tx *gorm.DB, project *model.CanvasProject) error {
	var origDoc map[string]any
	if err := json.Unmarshal([]byte(project.PayloadJSON), &origDoc); err != nil || origDoc == nil {
		return fmt.Errorf("canvas %q has unreadable payload_json during v115 backfill: %v", project.ID, err)
	}
	epoch, err := loadOrCreateCanvasMigrationEpoch(tx, project, origDoc)
	if err != nil {
		return err
	}
	existing, err := loadCanvasEntitySeed(tx, project.ID, epoch.Epoch, project.Revision, project.UpdatedAt)
	if err != nil {
		return err
	}
	entities, fields, err := fieldsource.FlattenDocument(project.ID, epoch.Epoch, origDoc, project.Revision, "migration:v115", migrationTimestamp(project.UpdatedAt), existing)
	if err != nil {
		return err
	}
	if len(entities) > 0 {
		if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).CreateInBatches(entities, 200).Error; err != nil {
			return fmt.Errorf("persist canvas_entities for %q: %w", project.ID, err)
		}
	}
	if len(fields) > 0 {
		if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).CreateInBatches(fields, 200).Error; err != nil {
			return fmt.Errorf("persist canvas_fields for %q: %w", project.ID, err)
		}
	}
	return verifyBackfilledCanvasProject(tx, project.ID, epoch.Epoch, origDoc)
}

func loadOrCreateCanvasMigrationEpoch(tx *gorm.DB, project *model.CanvasProject, doc map[string]any) (*model.CanvasDocumentEpoch, error) {
	var epoch model.CanvasDocumentEpoch
	err := tx.Where("owner_id = ? AND canvas_id = ?", project.UserID, project.ID).First(&epoch).Error
	if err == nil && epoch.Epoch != "" {
		return &epoch, nil
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	epochID, randErr := randomMigrationEpochID()
	if randErr != nil {
		return nil, randErr
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		epoch = model.CanvasDocumentEpoch{
			CanvasID:  project.ID,
			OwnerID:   project.UserID,
			Epoch:     epochID,
			EventSeq:  0,
			Deleted:   doc["_deleted"] == true,
			UpdatedAt: migrationTimestamp(project.UpdatedAt),
		}
		if saveErr := tx.Create(&epoch).Error; saveErr != nil {
			return nil, saveErr
		}
		return &epoch, nil
	}
	epoch.Epoch = epochID
	epoch.UpdatedAt = migrationTimestamp(project.UpdatedAt)
	if saveErr := tx.Save(&epoch).Error; saveErr != nil {
		return nil, saveErr
	}
	return &epoch, nil
}

func loadCanvasEntitySeed(tx *gorm.DB, canvasID, epoch string, revision int64, updatedAt time.Time) (map[string]model.CanvasEntity, error) {
	var legacy []model.CanvasEntityVersion
	if err := tx.Where("canvas_id = ? AND epoch = ?", canvasID, epoch).Find(&legacy).Error; err != nil {
		return nil, err
	}
	seed := make(map[string]model.CanvasEntity, len(legacy))
	ts := migrationTimestamp(updatedAt)
	for _, row := range legacy {
		seed[row.EntityKey] = model.CanvasEntity{
			CanvasID:       row.CanvasID,
			Epoch:          row.Epoch,
			EntityKey:      row.EntityKey,
			Version:        row.Version,
			Generation:     row.Generation,
			Deleted:        row.Deleted,
			CommitRevision: revision,
			UpdatedAt:      ts,
		}
	}
	return seed, nil
}

func verifyBackfilledCanvasProject(tx *gorm.DB, canvasID, epoch string, origDoc map[string]any) error {
	var storedEntities []model.CanvasEntity
	if err := tx.Where("canvas_id = ? AND epoch = ?", canvasID, epoch).Find(&storedEntities).Error; err != nil {
		return err
	}
	var storedFields []model.CanvasField
	if err := tx.Where("canvas_id = ? AND epoch = ? AND deleted = ?", canvasID, epoch, false).Order("entity_key ASC, path ASC").Find(&storedFields).Error; err != nil {
		return err
	}
	assembled, err := fieldsource.AssembleDocument(storedEntities, storedFields)
	if err != nil {
		return fmt.Errorf("assemble backfilled canvas %q: %w", canvasID, err)
	}
	equal, err := fieldsource.JSONEqualDocuments(origDoc, assembled)
	if err != nil {
		return fmt.Errorf("compare backfilled canvas %q: %w", canvasID, err)
	}
	if !equal {
		return fmt.Errorf("canvas %q v115 assemble parity check failed", canvasID)
	}
	return nil
}

func randomMigrationEpochID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func migrationTimestamp(ts time.Time) time.Time {
	if ts.IsZero() {
		return time.Now().UTC()
	}
	return ts
}
