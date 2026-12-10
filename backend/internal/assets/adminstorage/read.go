package adminstorage

import (
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage/settingsapp"
)

type AdminResourceQuery struct {
	Keyword   string
	Kind      string
	Status    string
	Provider  string
	UserQuery string
	Page      int
	Limit     int
}

type AdminStorageResourceView struct {
	ID            string               `json:"id"`
	UserID        string               `json:"userId"`
	UserName      string               `json:"userName"`
	Kind          string               `json:"kind"`
	Status        model.ResourceStatus `json:"status"`
	Provider      string               `json:"provider"`
	Bucket        string               `json:"bucket,omitempty"`
	ObjectKey     string               `json:"objectKey"`
	MimeType      string               `json:"mimeType"`
	Size          int64                `json:"size"`
	PhysicalBytes int64                `json:"physicalBytes"`
	Width         int                  `json:"width"`
	Height        int                  `json:"height"`
	DurationMs    int64                `json:"durationMs"`
	FileURL       string               `json:"fileUrl"`
	CreatedAt     time.Time            `json:"createdAt"`
	UpdatedAt     time.Time            `json:"updatedAt"`
}

type AdminResourcePage struct {
	Items []AdminStorageResourceView `json:"items"`
	Total int64                      `json:"total"`
	Page  int                        `json:"page"`
	Limit int                        `json:"pageSize"`
}

type AdminStorageStats struct {
	ResourceStorageSummary
	ByKind     []ResourceKindStat     `json:"byKind"`
	ByProvider []ResourceProviderStat `json:"byProvider"`
	// Offload 是对象存储写入失败后先保存在本地、等待补传的生成作品。
	Offload ResourceOffloadSummary `json:"offload"`
}

func (s *Service) AdminResourcePage(actor *model.User, query AdminResourceQuery) (*AdminResourcePage, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	filter, page, limit, err := normalizeAdminResourceQuery(query)
	if err != nil {
		return nil, err
	}
	resources, total, err := s.repo.AdminResources(filter)
	if err != nil {
		return nil, err
	}
	userIDs := make([]string, 0, len(resources))
	seen := make(map[string]struct{}, len(resources))
	for _, resource := range resources {
		if _, exists := seen[resource.UserID]; exists {
			continue
		}
		seen[resource.UserID] = struct{}{}
		userIDs = append(userIDs, resource.UserID)
	}
	userRows, err := s.repo.UsersByIDs(userIDs)
	if err != nil {
		return nil, err
	}
	users := make(map[string]model.User, len(userRows))
	for _, user := range userRows {
		users[user.ID] = user
	}
	items := make([]AdminStorageResourceView, 0, len(resources))
	for _, resource := range resources {
		provider := NormalizedResourceProvider(resource.Provider)
		items = append(items, AdminStorageResourceView{
			ID: resource.ID, UserID: resource.UserID, UserName: ResourceUserName(users[resource.UserID]),
			Kind: resource.Kind, Status: resource.Status, Provider: provider, Bucket: resource.Bucket,
			ObjectKey: resource.ObjectKey, MimeType: resource.MimeType, Size: resource.Size,
			PhysicalBytes: ReadyResourceBytes(resource), Width: resource.Width, Height: resource.Height, DurationMs: resource.DurationMs,
			FileURL: "/api/admin/resources/" + resource.ID + "/file", CreatedAt: resource.CreatedAt, UpdatedAt: resource.UpdatedAt,
		})
	}
	return &AdminResourcePage{Items: items, Total: total, Page: page, Limit: limit}, nil
}

func (s *Service) AdminStorageStats(actor *model.User) (*AdminStorageStats, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	summary, err := s.repo.ResourceStorageSummary()
	if err != nil {
		return nil, err
	}
	byKind, err := s.repo.ResourceKindStats()
	if err != nil {
		return nil, err
	}
	byProvider, err := s.repo.ResourceProviderStats()
	if err != nil {
		return nil, err
	}
	offload, err := s.repo.ResourceOffloadSummary()
	if err != nil {
		return nil, err
	}
	return &AdminStorageStats{ResourceStorageSummary: summary, ByKind: byKind, ByProvider: byProvider, Offload: offload}, nil
}

func (s *Service) OpenResourceRangeAsAdmin(actor *model.User, id string, rangeHeader string) (*assets.ResourceStream, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	resource, err := s.repo.Resource(strings.TrimSpace(id))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, kernel.NotFound("资源不存在")
		}
		return nil, err
	}
	resource.Provider = NormalizedResourceProvider(resource.Provider)
	return s.deps.Media.OpenStoredResourceRange(resource.UserID, resource, rangeHeader)
}

func (s *Service) PrepareResourceDeliveryAsAdmin(actor *model.User, id string, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	resource, err := s.repo.Resource(strings.TrimSpace(id))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, kernel.NotFound("资源不存在")
		}
		return nil, err
	}
	resource.Provider = NormalizedResourceProvider(resource.Provider)
	if options.Purpose == "" {
		options.Purpose = assets.PurposeDisplay
	}
	return s.deps.Media.PrepareStoredResourceDelivery(resource.UserID, resource, options, rangeHeader)
}

func normalizeAdminResourceQuery(query AdminResourceQuery) (AdminResourceFilter, int, int, error) {
	page, limit := normalizePage(query.Page, query.Limit)
	filter := AdminResourceFilter{
		Keyword:   strings.TrimSpace(query.Keyword),
		Kind:      strings.ToLower(strings.TrimSpace(query.Kind)),
		Status:    strings.ToLower(strings.TrimSpace(query.Status)),
		Provider:  strings.ToLower(strings.TrimSpace(query.Provider)),
		UserQuery: strings.TrimSpace(query.UserQuery),
		Limit:     limit,
		Offset:    (page - 1) * limit,
	}
	if filter.Kind != "" && !oneOf(filter.Kind, "image", "video", "audio", "file", "live2d") {
		return AdminResourceFilter{}, 0, 0, kernel.BadAuthRequest("资源类型筛选无效")
	}
	if filter.Status != "" && !oneOf(filter.Status, string(model.ResourceStatusPending), string(model.ResourceStatusReady), string(model.ResourceStatusFailed), string(model.ResourceStatusDeleted)) {
		return AdminResourceFilter{}, 0, 0, kernel.BadAuthRequest("资源状态筛选无效")
	}
	if filter.Provider != "" && filter.Provider != "local" && !settingsapp.SupportedProvider(filter.Provider) {
		return AdminResourceFilter{}, 0, 0, kernel.BadAuthRequest("资源存储位置筛选无效")
	}
	if len(filter.Keyword) > 200 || len(filter.UserQuery) > 160 {
		return AdminResourceFilter{}, 0, 0, kernel.BadAuthRequest("资源筛选条件过长")
	}
	return filter, page, limit, nil
}

func NormalizedResourceProvider(provider string) string {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" {
		return "local"
	}
	return provider
}

func ReadyResourceBytes(resource model.Resource) int64 {
	if resource.Status != model.ResourceStatusReady {
		return 0
	}
	return resource.Size
}

func ResourceUserName(user model.User) string {
	if value := strings.TrimSpace(user.DisplayName); value != "" {
		return value
	}
	if value := strings.TrimSpace(user.Username); value != "" {
		return value
	}
	return user.ID
}

func oneOf(value string, allowed ...string) bool {
	for _, item := range allowed {
		if value == item {
			return true
		}
	}
	return false
}

func NormalizeQuery(q AdminResourceQuery) (AdminResourceFilter, int, int, error) {
	return normalizeAdminResourceQuery(q)
}
