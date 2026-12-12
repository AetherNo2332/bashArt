package sessionmemory

import (
	"yingce/backend/internal/agentmemory/document"
	"yingce/backend/internal/model"
)

type AdminStore interface {
	AdminAgentMemoryDocuments(userID string, limit int) ([]model.AgentMemoryDocument, error)
	MemoryUsers(ids []string) ([]UserLabel, error)
}

type UserLabel struct{ ID, Username, DisplayName string }

type DocumentRenderer interface {
	ViewOf(*model.AgentMemoryDocument) (document.View, error)
}

func AdminDocuments(store AdminStore, renderer DocumentRenderer, userID string, limit int) ([]document.AdminView, error) {
	if unavailable(store) || unavailable(renderer) {
		return nil, ErrUnavailable
	}
	rows, err := store.AdminAgentMemoryDocuments(userID, limit)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.UserID)
	}
	users, err := store.MemoryUsers(ids)
	if err != nil {
		return nil, err
	}
	labels := make(map[string]UserLabel, len(users))
	for _, user := range users {
		labels[user.ID] = user
	}
	views := make([]document.AdminView, 0, len(rows))
	for index := range rows {
		view, err := renderer.ViewOf(&rows[index])
		if err != nil {
			return nil, err
		}
		user := labels[rows[index].UserID]
		views = append(views, document.AdminView{UserID: rows[index].UserID, Username: user.Username, DisplayName: user.DisplayName, View: view})
	}
	return views, nil
}
