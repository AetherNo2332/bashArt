package handler

import "yingce/backend/internal/tools"

type ToolPort interface {
	List(userID string, req tools.ToolListRequest) (*tools.ToolList, error)
	Detail(userID string, toolID int64) (*tools.ToolItem, error)
	Create(userID string, req tools.ToolMutationRequest) (*tools.ToolItem, error)
	SetFavorite(userID string, toolID int64, favorite bool) (*tools.ToolItem, error)
	Delete(userID string, toolID int64) error
}
