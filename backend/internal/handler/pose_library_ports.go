package handler

import (
	"context"

	"yingce/backend/internal/model"
	"yingce/backend/internal/poselibrary"
)

type PoseLibraryUserPort interface {
	CurrentUserReader
	RuntimePolicyReader
}

type PoseLibraryPort interface {
	Catalog(actor *model.User, query poselibrary.CatalogQuery) (*poselibrary.CatalogPage, error)
	OpenFile(actor *model.User, id string, variant poselibrary.FileVariant) (*poselibrary.OpenedFile, error)
	UseItems(actor *model.User, ids []string) ([]poselibrary.UseResult, error)
	AdminList(actor *model.User, query poselibrary.AdminQuery) (*poselibrary.AdminPage, error)
	Import(actor *model.User, req poselibrary.ImportRequest) (*poselibrary.ImportResult, error)
	SyncImages(ctx context.Context, actor *model.User, req poselibrary.SyncRequest) (*poselibrary.SyncResult, error)
	CreateCustomItem(actor *model.User, req poselibrary.CreateItemRequest) (*poselibrary.AdminItem, error)
	UpdateItem(actor *model.User, id string, req poselibrary.UpdateItemRequest) (*poselibrary.AdminItem, error)
	DeleteItem(actor *model.User, id string) error
	Bulk(actor *model.User, req poselibrary.BulkRequest) (*poselibrary.BulkResult, error)
}
