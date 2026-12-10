package analytics

import (
	"strings"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Application) AdminAPICallLogs(actor *model.User, query LogQuery) (*LogPage, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	if query.RecordType != "" && query.RecordType != "request" && query.RecordType != "download" && query.RecordType != "all" {
		return nil, kernel.BadAuthRequest("请求明细类型无效")
	}
	filter := NormalizeFilter(query.AnalyticsQuery)
	logs, total, err := s.deps.Logs.QueryAPICallLogs(LogFilter{Filter: filter, RecordType: query.RecordType, Keyword: query.Keyword, Status: query.Status, Page: query.Page, Limit: query.Limit})
	if err != nil {
		return nil, err
	}
	if err := s.decorateAPICallLogs(logs); err != nil {
		return nil, err
	}
	// 原始报文只允许通过详情接口按单条读取。
	StripLogBodies(logs)
	page, limit := query.Page, query.Limit
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return &LogPage{Logs: logs, Total: total, Page: page, Limit: limit}, nil
}

// decorateAPICallLogs 加载展示所需的只读引用并交给 analytics 填充；渠道只读取
// 名称，不读取或返回密钥。
func (s *Application) decorateAPICallLogs(logs []model.ApiCallLog) error {
	channels, err := s.deps.Logs.HistoricalChannelNames()
	if err != nil {
		return err
	}
	users, err := s.deps.Overview.Users()
	if err != nil {
		return err
	}
	orderIDs, taskIDs := LogReferences(logs)
	tasks, err := s.deps.Logs.APICallLogTasks(taskIDs)
	if err != nil {
		return err
	}
	orders, err := s.billingOrders(orderIDs)
	if err != nil {
		return err
	}
	return DecorateLogs(logs, Decoration{
		ChannelNames: channelNameRefs(channels),
		Users:        userRefs(users),
		Tasks:        taskRefs(tasks),
		Orders:       orders,
	}, s.dependencies())
}

// DecorateAPICallLogs applies the authoritative read-only display enrichment
// to caller-supplied log rows. It does not query or authorize the rows.
func (s *Application) DecorateAPICallLogs(logs []model.ApiCallLog) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.decorateAPICallLogs(logs)
}

func channelNameRefs(channels []ChannelName) map[string]string {
	names := make(map[string]string, len(channels))
	for _, channel := range channels {
		names[channel.ID] = channel.Name
	}
	return names
}

func userRefs(users []model.User) map[string]UserRef {
	refs := make(map[string]UserRef, len(users))
	for _, user := range users {
		refs[user.ID] = UserRef{DisplayName: user.DisplayName, Username: user.Username}
	}
	return refs
}

func taskRefs(tasks []TaskReference) map[string]TaskRef {
	refs := make(map[string]TaskRef, len(tasks))
	for _, task := range tasks {
		ref := TaskRef{UserID: task.UserID, Status: task.Status, MediaStage: task.MediaStage, PreviewKind: task.PreviewKind}
		if task.PreviewResourceID != "" {
			ref.PreviewURL = assets.FileURL(task.PreviewResourceID)
		}
		refs[task.ID] = ref
	}
	return refs
}

// 管理员媒体读取必须同时校验日志、任务和资源归属，不能绕过用户资源边界按资源 ID 任意读取。
func (s *Application) OpenAdminAPICallLogMediaRange(actor *model.User, logID string, rangeHeader string) (*assets.ResourceStream, error) {
	userID, resource, err := s.adminAPICallLogMediaResource(actor, logID)
	if err != nil {
		return nil, err
	}
	return s.deps.Media.OpenStoredResourceRange(userID, resource, rangeHeader)
}

func (s *Application) PrepareAdminAPICallLogMediaDelivery(actor *model.User, logID string, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
	userID, resource, err := s.adminAPICallLogMediaResource(actor, logID)
	if err != nil {
		return nil, err
	}
	if options.Purpose == "" {
		options.Purpose = assets.PurposeDisplay
	}
	return s.deps.Media.PrepareStoredResourceDelivery(userID, resource, options, rangeHeader)
}

func (s *Application) adminAPICallLogMediaResource(actor *model.User, logID string) (string, *model.Resource, error) {
	if err := s.requireAdmin(actor); err != nil {
		return "", nil, err
	}
	log, err := s.deps.Logs.APICallLog(strings.TrimSpace(logID))
	if err != nil {
		return "", nil, err
	}
	if log == nil {
		return "", nil, ErrUnavailable
	}
	if log.TaskID == "" || (log.Capability != "image" && log.Capability != "video") {
		return "", nil, kernel.BadAuthRequest("该请求没有可预览媒体")
	}
	task, err := s.deps.Logs.TaskMedia(log.TaskID)
	if err != nil {
		return "", nil, err
	}
	if task.UserID != log.UserID {
		return "", nil, kernel.BadAuthRequest("请求与媒体归属不一致")
	}
	resourceID := task.PreviewResourceID
	if resourceID == "" {
		return "", nil, kernel.BadAuthRequest("该请求没有已持久化媒体")
	}
	resource, err := s.deps.Logs.ResourceForUser(log.UserID, resourceID)
	if err != nil {
		return "", nil, err
	}
	if resource == nil || resource.UserID != log.UserID {
		return "", nil, ErrUnavailable
	}
	return log.UserID, resource, nil
}

func (s *Application) AdminAPICallLog(actor *model.User, id string) (*model.ApiCallLog, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	log, err := s.deps.Logs.APICallLog(strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if log == nil {
		return nil, ErrUnavailable
	}
	logs := []model.ApiCallLog{*log}
	if err := s.decorateAPICallLogs(logs); err != nil {
		return nil, err
	}
	return &logs[0], nil
}

func (s *Application) AdminAPICallLogsCSV(actor *model.User, query LogQuery) ([]byte, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	if query.RecordType != "" && query.RecordType != "request" && query.RecordType != "download" && query.RecordType != "all" {
		return nil, kernel.BadAuthRequest("请求明细类型无效")
	}
	filter := NormalizeFilter(query.AnalyticsQuery)
	ids := kernel.UniqueNonEmpty(query.IDs)
	if len(query.IDs) > 0 && len(ids) == 0 {
		return nil, kernel.BadAuthRequest("请选择要导出的请求明细")
	}
	if len(ids) > 200 {
		return nil, kernel.BadAuthRequest("单次最多导出 200 条已选请求明细")
	}
	logs, err := s.deps.Logs.ExportAPICallLogs(LogFilter{Filter: filter, RecordType: query.RecordType, Keyword: query.Keyword, Status: query.Status, IDs: ids}, 10_000)
	if err != nil {
		return nil, err
	}
	if err := s.decorateAPICallLogs(logs); err != nil {
		return nil, err
	}
	return APICallLogsCSV(logs)
}

func (s *Application) AdminAnalyticsCSV(actor *model.User, query Query) ([]byte, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	filter := NormalizeFilter(query)
	logs, err := s.deps.Overview.AnalyticsAPICallLogs(filter)
	if err != nil {
		return nil, err
	}
	records, err := s.analyticsFinancialRecords(logs)
	if err != nil {
		return nil, err
	}
	return AnalyticsCSV(logs, records)
}
