package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"time"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
)

// shortplayCanvas 实现集画布建行与资产卡写入；commands 合同留在组合层。
type Canvas struct {
	Commands   *commands.Service
	Repository *repository.Repository
}

func (c Canvas) CreateEpisodeCanvas(userID string, owner *model.Shortplay, episode *model.ShortplayEpisode) (bool, error) {
	if c.Commands == nil || c.Repository == nil {
		return false, errors.New("shortplay: canvas is not configured")
	}
	cmds := c.Commands
	raw := shortplay.EpisodeCanvasPayloadJSON(kernel.NewID(), episode.Title, episode.ScriptText, time.Now())
	var doc commands.Document
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return false, err
	}
	projectID, title := owner.ProjectID, episode.Title
	res, err := cmds.CommitDocument(context.Background(), commands.DocumentCommitRequest{
		// 统一身份口径：主体只能由 authz 铸造，或由 task.ExecutionLease 派生。
		// 本直调点仍属 ID-08 迁移债务，退出阶段 R6。
		Principal:   identity.Principal{ID: userID, OwnerID: userID, Role: "owner", Scopes: []string{"canvas.read", "canvas.write"}},
		CanvasID:    episode.CanvasID,
		ClientID:    "program:shortplay",
		Surface:     repository.CanvasChangeSurfaceProgram,
		Actor:       repository.CanvasChangeActorBrowser,
		LeaseHolder: repository.LeaseHolder{Kind: repository.LeaseHolderBrowser},
		AllowCreate: true,
		CreateOnly:  true,
		Mutate: func(_ *repository.Repository, _ *model.CanvasProject, _ commands.Document, now time.Time) (commands.DocumentCommitMutation, error) {
			doc["createdAt"] = now.UTC().Format(time.RFC3339Nano)
			doc["updatedAt"] = now.UTC().Format(time.RFC3339Nano)
			doc["projectId"] = projectID
			doc["title"] = title
			return commands.DocumentCommitMutation{
				Document:  doc,
				ProjectID: &projectID,
				Title:     &title,
			}, nil
		},
	})
	if err != nil {
		if errors.Is(err, repository.ErrCanvasRevisionConflict) {
			if _, findErr := c.Repository.CanvasProjectForUser(userID, episode.CanvasID); findErr == nil {
				return false, nil
			}
		}
		return false, err
	}
	return res.Created, nil
}

func (c Canvas) InjectCards(userID, canvasID string, cards []shortplay.CardSnapshot) error {
	if len(cards) == 0 {
		return nil
	}
	if c.Commands == nil || c.Repository == nil {
		return errors.New("shortplay: canvas is not configured")
	}
	cmds := c.Commands
	_, err := cmds.CommitDocument(context.Background(), commands.DocumentCommitRequest{
		// 统一身份口径：主体只能由 authz 铸造，或由 task.ExecutionLease 派生。
		Principal:   identity.Principal{ID: userID, OwnerID: userID, Role: "owner", Scopes: []string{"canvas.read", "canvas.write"}},
		CanvasID:    canvasID,
		ClientID:    "program:shortplay-cards",
		Surface:     repository.CanvasChangeSurfaceProgram,
		Actor:       repository.CanvasChangeActorBrowser,
		LeaseHolder: repository.LeaseHolder{Kind: repository.LeaseHolderBrowser},
		Mutate: func(_ *repository.Repository, _ *model.CanvasProject, beforeDoc commands.Document, now time.Time) (commands.DocumentCommitMutation, error) {
			changed, err := shortplay.InjectCardsIntoDocument(beforeDoc, cards, now)
			if err != nil {
				return commands.DocumentCommitMutation{}, err
			}
			if !changed {
				return commands.DocumentCommitMutation{NoOp: true}, nil
			}
			return commands.DocumentCommitMutation{Document: beforeDoc, PreserveTitle: true}, nil
		},
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	return err
}
