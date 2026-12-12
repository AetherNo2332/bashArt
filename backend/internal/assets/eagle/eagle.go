// Package eagle 封装本机 Eagle 素材库的 HTTP API 与只读文件访问。
//
// HTTP 与文件系统都通过窄接口注入，调用方不需要连接数据库或 app 包；
// 地址校验只允许回环地址与默认端口，避免把插件变成内网代理。
package eagle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"yingce/backend/internal/kernel"
)

const (
	DefaultBaseURL = "http://127.0.0.1:41595"
	DefaultPort    = "41595"
	MaxItemsLimit  = 200
	DefaultLimit   = 60
)

type Folder struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	ParentID string   `json:"parentId,omitempty"`
	Children []Folder `json:"children,omitempty"`
}

type Library struct {
	ApplicationVersion string   `json:"applicationVersion"`
	LibraryName        string   `json:"libraryName"`
	LibraryPath        string   `json:"-"`
	Folders            []Folder `json:"folders"`
}

type Item struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Size             int64    `json:"size"`
	Extension        string   `json:"extension"`
	Tags             []string `json:"tags"`
	FolderIDs        []string `json:"folderIds"`
	URL              string   `json:"url"`
	Annotation       string   `json:"annotation"`
	ModificationTime int64    `json:"modificationTime"`
	Width            int      `json:"width,omitempty"`
	Height           int      `json:"height,omitempty"`
	Deleted          bool     `json:"deleted"`
}

func (item *Item) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID               string   `json:"id"`
		Name             string   `json:"name"`
		Size             int64    `json:"size"`
		Extension        string   `json:"ext"`
		Tags             []string `json:"tags"`
		FolderIDs        []string `json:"folders"`
		URL              string   `json:"url"`
		Annotation       string   `json:"annotation"`
		ModificationTime int64    `json:"modificationTime"`
		Width            int      `json:"width"`
		Height           int      `json:"height"`
		Deleted          bool     `json:"isDeleted"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*item = Item{
		ID: raw.ID, Name: raw.Name, Size: raw.Size, Extension: raw.Extension,
		Tags: raw.Tags, FolderIDs: raw.FolderIDs, URL: raw.URL, Annotation: raw.Annotation,
		ModificationTime: raw.ModificationTime, Width: raw.Width, Height: raw.Height, Deleted: raw.Deleted,
	}
	return nil
}

type ItemQuery struct {
	FolderID string
	Keyword  string
	Limit    int
	Offset   int
}

type AddItemRequest struct {
	URL              string   `json:"url"`
	Name             string   `json:"name"`
	FolderID         string   `json:"folderId,omitempty"`
	Tags             []string `json:"tags,omitempty"`
	Annotation       string   `json:"annotation,omitempty"`
	Website          string   `json:"website,omitempty"`
	ModificationTime int64    `json:"modificationTime,omitempty"`
}

type CreatedItem struct {
	ID string `json:"id,omitempty"`
}

type File struct {
	Path     string
	Name     string
	Size     int64
	MimeType string
	Body     io.ReadCloser
}

// HTTPDoer 只暴露一次请求，便于测试注入固定响应。
type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// Filesystem 是读取素材库目录的最小面；生产使用 OSFilesystem。
type Filesystem interface {
	Open(name string) (io.ReadCloser, error)
	Stat(name string) (FileInfo, error)
	ReadDir(name string) ([]DirEntry, error)
}

type FileInfo interface {
	IsDir() bool
	Size() int64
}

type DirEntry interface {
	Name() string
	IsDir() bool
}

type OSFilesystem struct{}

func (OSFilesystem) Open(name string) (io.ReadCloser, error) {
	return os.Open(name)
}

func (OSFilesystem) Stat(name string) (FileInfo, error) {
	info, err := os.Stat(name)
	if err != nil {
		return nil, err
	}
	return info, nil
}

func (OSFilesystem) ReadDir(name string) ([]DirEntry, error) {
	entries, err := os.ReadDir(name)
	if err != nil {
		return nil, err
	}
	result := make([]DirEntry, 0, len(entries))
	for _, entry := range entries {
		result = append(result, entry)
	}
	return result, nil
}

// Client 是 Eagle 适配器；nil HTTP 客户端使用绕过系统代理的本机客户端。
type Client struct {
	HTTP HTTPDoer
	FS   Filesystem
}

func NewClient(httpClient HTTPDoer) *Client {
	if httpClient == nil {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		// Eagle 只允许连接回环地址；本机 API 必须绕过 Clash，否则代理可能把本机请求改写成 404。
		transport.Proxy = nil
		httpClient = &http.Client{Timeout: 2 * time.Minute, Transport: transport}
	}
	return &Client{HTTP: httpClient, FS: OSFilesystem{}}
}

func (client *Client) Library(ctx context.Context, rawBaseURL string) (*Library, error) {
	baseURL, err := ValidateBaseURL(rawBaseURL)
	if err != nil {
		return nil, err
	}
	var response struct {
		Status string `json:"status"`
		Data   struct {
			Folders            []Folder `json:"folders"`
			ApplicationVersion string   `json:"applicationVersion"`
			Library            struct {
				Path string `json:"path"`
				Name string `json:"name"`
			} `json:"library"`
		} `json:"data"`
	}
	if err := client.doJSON(ctx, http.MethodGet, baseURL, "/api/library/info", nil, &response); err != nil {
		return nil, err
	}
	if response.Status != "success" {
		return nil, errors.New("Eagle 未返回成功状态，请确认 Eagle 已启动并打开素材库")
	}
	return &Library{
		ApplicationVersion: response.Data.ApplicationVersion,
		LibraryName:        response.Data.Library.Name,
		LibraryPath:        response.Data.Library.Path,
		Folders:            FlattenFolders(response.Data.Folders, ""),
	}, nil
}

func (client *Client) Items(ctx context.Context, rawBaseURL string, query ItemQuery) ([]Item, error) {
	baseURL, err := ValidateBaseURL(rawBaseURL)
	if err != nil {
		return nil, err
	}
	limit := query.Limit
	if limit <= 0 || limit > MaxItemsLimit {
		limit = DefaultLimit
	}
	offset := query.Offset
	if offset < 0 {
		offset = 0
	}
	params := url.Values{}
	params.Set("limit", fmt.Sprintf("%d", limit))
	params.Set("offset", fmt.Sprintf("%d", offset))
	if query.FolderID != "" {
		params.Set("folders", query.FolderID)
	}
	if strings.TrimSpace(query.Keyword) != "" {
		params.Set("keyword", strings.TrimSpace(query.Keyword))
	}
	var response struct {
		Status string `json:"status"`
		Data   []Item `json:"data"`
	}
	if err := client.doJSON(ctx, http.MethodGet, baseURL, "/api/item/list?"+params.Encode(), nil, &response); err != nil {
		return nil, err
	}
	if response.Status != "success" {
		return nil, errors.New("Eagle 未返回素材列表")
	}
	for index := range response.Data {
		item := &response.Data[index]
		item.Extension = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(item.Extension)), ".")
		NormalizeItemCollections(item)
	}
	return response.Data, nil
}

func (client *Client) AddItem(ctx context.Context, rawBaseURL string, request AddItemRequest) (*CreatedItem, error) {
	if !IsMediaDataURL(request.URL) {
		return nil, kernel.BadAuthRequest("写入 Eagle 只接受图片、视频或音频数据")
	}
	if strings.TrimSpace(request.Name) == "" {
		return nil, kernel.BadAuthRequest("写入 Eagle 时必须提供素材名称")
	}
	baseURL, err := ValidateBaseURL(rawBaseURL)
	if err != nil {
		return nil, err
	}
	var response struct {
		Status string      `json:"status"`
		Data   CreatedItem `json:"data"`
	}
	if err := client.doJSON(ctx, http.MethodPost, baseURL, "/api/item/addFromURL", request, &response); err != nil {
		return nil, err
	}
	if response.Status != "success" {
		return nil, errors.New("Eagle 拒绝写入素材")
	}
	return &response.Data, nil
}

func (client *Client) CreateFolder(ctx context.Context, rawBaseURL string, name string, parentID string) error {
	if strings.TrimSpace(name) == "" {
		return kernel.BadAuthRequest("Eagle 文件夹名称不能为空")
	}
	baseURL, err := ValidateBaseURL(rawBaseURL)
	if err != nil {
		return err
	}
	payload := struct {
		FolderName string `json:"folderName"`
		Parent     string `json:"parent,omitempty"`
	}{FolderName: strings.TrimSpace(name), Parent: strings.TrimSpace(parentID)}
	var response struct {
		Status string `json:"status"`
	}
	if err := client.doJSON(ctx, http.MethodPost, baseURL, "/api/folder/create", payload, &response); err != nil {
		return err
	}
	if response.Status != "success" {
		return errors.New("Eagle 文件夹创建失败")
	}
	return nil
}

func (client *Client) doJSON(ctx context.Context, method string, baseURL *url.URL, endpoint string, payload any, target any) error {
	requestURL := *baseURL
	endpointURL, err := url.Parse(endpoint)
	if err != nil || endpointURL.IsAbs() || endpointURL.Host != "" || endpointURL.Path == "" {
		return errors.New("Eagle API 路径无效")
	}
	requestURL.Path = strings.TrimRight(requestURL.Path, "/") + endpointURL.Path
	requestURL.RawQuery = endpointURL.RawQuery
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = strings.NewReader(string(encoded))
	}
	request, err := http.NewRequestWithContext(ctx, method, requestURL.String(), body)
	if err != nil {
		return err
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.HTTP.Do(request)
	if err != nil {
		return errors.New("无法连接 Eagle，请确认 Eagle 已启动并打开素材库")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if response.StatusCode == http.StatusNotFound {
			return errors.New("Eagle 未找到当前接口或素材，请确认 Eagle 已打开素材库并使用默认 API 地址")
		}
		return fmt.Errorf("Eagle API 返回 HTTP %d", response.StatusCode)
	}
	if err := json.NewDecoder(response.Body).Decode(target); err != nil {
		return errors.New("Eagle API 返回了无法解析的数据")
	}
	return nil
}

// ValidateBaseURL 只允许 http 回环地址和默认端口。
func ValidateBaseURL(raw string) (*url.URL, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		value = DefaultBaseURL
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "http" || parsed.User != nil || parsed.Path != "" && parsed.Path != "/" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, kernel.BadAuthRequest("Eagle 地址必须是 http://127.0.0.1:41595")
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return nil, kernel.BadAuthRequest("为避免内网代理风险，Eagle 插件只允许连接本机地址")
	}
	if parsed.Port() != DefaultPort {
		return nil, kernel.BadAuthRequest("当前 Eagle 插件只支持默认端口 41595")
	}
	parsed.Path = ""
	return parsed, nil
}

// ValidItemID 拒绝空值与路径分隔符，防止拼接出素材库之外的路径。
func ValidItemID(itemID string) bool {
	return strings.TrimSpace(itemID) != "" && !strings.ContainsAny(itemID, "/\\?&")
}

// IsMediaDataURL 判断 data URL 是否为允许写入 Eagle 的媒体类型。
func IsMediaDataURL(value string) bool {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) < len("data:,") || !strings.EqualFold(trimmed[:5], "data:") {
		return false
	}
	comma := strings.IndexByte(trimmed, ',')
	if comma <= len("data:") {
		return false
	}
	mediaType := strings.TrimSpace(trimmed[len("data:"):comma])
	if semicolon := strings.IndexByte(mediaType, ';'); semicolon >= 0 {
		mediaType = mediaType[:semicolon]
	}
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	return strings.HasPrefix(mediaType, "image/") || strings.HasPrefix(mediaType, "video/") || strings.HasPrefix(mediaType, "audio/")
}

// NormalizeItemCollections 保证空集合序列化为 [] 而不是 null。
func NormalizeItemCollections(item *Item) {
	item.FolderIDs = normalizeStringSlice(item.FolderIDs)
	item.Tags = normalizeStringSlice(item.Tags)
}

func normalizeStringSlice(values []string) []string {
	normalized := make([]string, len(values))
	copy(normalized, values)
	return normalized
}

// FlattenFolders 展开父子层级并记录 parentId，前端因此不需要递归。
func FlattenFolders(folders []Folder, parentID string) []Folder {
	result := make([]Folder, 0, len(folders))
	for _, folder := range folders {
		folder.ParentID = parentID
		children := FlattenFolders(folder.Children, folder.ID)
		folder.Children = nil
		result = append(result, folder)
		result = append(result, children...)
	}
	return result
}
