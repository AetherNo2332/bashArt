package project

import (
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// ValidationError 表示调用方可修正的输入错误；HTTP 适配层应返回 400，而不是内部错误。
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

func invalidInput(message string) error { return &ValidationError{Message: message} }

var (
	// ErrAssetFolderNameConflict 是存储层唯一索引报告的同级同名冲突。
	ErrAssetFolderNameConflict = errors.New("同级目录下已存在同名文件夹")
	// ErrAssetFolderNotEmpty 表示文件夹仍有素材或子文件夹，删除被拒绝。
	ErrAssetFolderNotEmpty = errors.New("文件夹非空，请先移动其中的素材和子文件夹")
)

// CreateAssetFolderInput 是新建资产文件夹的已解包输入。
type CreateAssetFolderInput struct {
	Name     string `json:"name"`
	ParentID string `json:"parentId"`
	Style    string `json:"style"`
	Theme    string `json:"theme"`
}

// UpdateAssetFolderInput 只更新非 nil 字段；空父目录表示移动到顶层。
type UpdateAssetFolderInput struct {
	Name     *string `json:"name"`
	ParentID *string `json:"parentId"`
	Style    *string `json:"style"`
	Theme    *string `json:"theme"`
}

// AssetFolderStore 是资产文件夹 CRUD 的持久化端口。查询必须按用户校验项目归属，
// 名称唯一索引冲突与删除非空分别归一为 ErrAssetFolderNameConflict、ErrAssetFolderNotEmpty。
type AssetFolderStore interface {
	ProjectForUser(userID, projectID string) (*model.Project, error)
	AssetFolders(projectID string) ([]model.ProjectAssetFolder, error)
	AssetFolder(projectID, folderID string) (*model.ProjectAssetFolder, error)
	CreateAssetFolder(folder *model.ProjectAssetFolder) error
	UpdateAssetFolder(folder *model.ProjectAssetFolder) error
	DeleteAssetFolder(projectID, folderID string) error
}

// AssetFolderService 编排资产文件夹的归属校验、层级与命名规则；持久化只经 Store。
type AssetFolderService struct {
	store AssetFolderStore
	newID func() string
	now   func() time.Time
}

func NewAssetFolderService(store AssetFolderStore) *AssetFolderService {
	return &AssetFolderService{store: store, newID: kernel.NewID, now: time.Now}
}

// List 返回项目内全部文件夹；先按用户确认项目归属。
func (s *AssetFolderService) List(userID, projectID string) ([]model.ProjectAssetFolder, error) {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return nil, err
	}
	return s.store.AssetFolders(projectID)
}

// Create 校验名称、父目录层级与样式后追加到同级目录末尾。
func (s *AssetFolderService) Create(userID, projectID string, input CreateAssetFolderInput) (model.ProjectAssetFolder, error) {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return model.ProjectAssetFolder{}, err
	}
	folders, err := s.store.AssetFolders(projectID)
	if err != nil {
		return model.ProjectAssetFolder{}, err
	}
	name, err := ValidateAssetFolderName(input.Name)
	if err != nil {
		return model.ProjectAssetFolder{}, invalidInput(err.Error())
	}
	parentID := strings.TrimSpace(input.ParentID)
	if err := ValidateAssetFolderParent(folders, "", parentID); err != nil {
		return model.ProjectAssetFolder{}, invalidInput(err.Error())
	}
	if AssetFolderNameExists(folders, parentID, name, "") {
		return model.ProjectAssetFolder{}, invalidInput(ErrAssetFolderNameConflict.Error())
	}
	position := NextAssetFolderPosition(folders, parentID)
	style, err := ValidateAssetFolderStyle(input.Style)
	if err != nil {
		return model.ProjectAssetFolder{}, invalidInput(err.Error())
	}
	theme, err := ValidateAssetFolderTheme(input.Theme)
	if err != nil {
		return model.ProjectAssetFolder{}, invalidInput(err.Error())
	}
	now := s.now()
	folder := model.ProjectAssetFolder{
		ID: s.newID(), ProjectID: projectID, ParentID: parentID, Name: name,
		NameKey: AssetFolderNameKey(name), Style: style, Theme: theme, Position: position,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.store.CreateAssetFolder(&folder); err != nil {
		return model.ProjectAssetFolder{}, err
	}
	return folder, nil
}

// Update 只应用非 nil 字段；移动父目录时重新校验层级并追加到目标目录末尾。
func (s *AssetFolderService) Update(userID, projectID, folderID string, input UpdateAssetFolderInput) (model.ProjectAssetFolder, error) {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return model.ProjectAssetFolder{}, err
	}
	folder, err := s.store.AssetFolder(projectID, strings.TrimSpace(folderID))
	if err != nil {
		return model.ProjectAssetFolder{}, err
	}
	folders, err := s.store.AssetFolders(projectID)
	if err != nil {
		return model.ProjectAssetFolder{}, err
	}
	if input.Name != nil {
		name, nameErr := ValidateAssetFolderName(*input.Name)
		if nameErr != nil {
			return model.ProjectAssetFolder{}, invalidInput(nameErr.Error())
		}
		folder.Name = name
		folder.NameKey = AssetFolderNameKey(name)
	}
	if input.ParentID != nil {
		parentID := strings.TrimSpace(*input.ParentID)
		if err := ValidateAssetFolderParent(folders, folder.ID, parentID); err != nil {
			return model.ProjectAssetFolder{}, invalidInput(err.Error())
		}
		if parentID != folder.ParentID {
			folder.ParentID = parentID
			folder.Position = NextAssetFolderPosition(folders, parentID)
		}
	}
	if input.Style != nil {
		style, styleErr := ValidateAssetFolderStyle(*input.Style)
		if styleErr != nil {
			return model.ProjectAssetFolder{}, invalidInput(styleErr.Error())
		}
		folder.Style = style
	}
	if input.Theme != nil {
		theme, themeErr := ValidateAssetFolderTheme(*input.Theme)
		if themeErr != nil {
			return model.ProjectAssetFolder{}, invalidInput(themeErr.Error())
		}
		folder.Theme = theme
	}
	if AssetFolderNameExists(folders, folder.ParentID, folder.Name, folder.ID) {
		return model.ProjectAssetFolder{}, invalidInput(ErrAssetFolderNameConflict.Error())
	}
	folder.UpdatedAt = s.now()
	if err := s.store.UpdateAssetFolder(folder); err != nil {
		return model.ProjectAssetFolder{}, err
	}
	return *folder, nil
}

// Delete 先确认项目归属；非空拒绝由存储端口归一后原样返回。
func (s *AssetFolderService) Delete(userID, projectID, folderID string) error {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return err
	}
	return s.store.DeleteAssetFolder(projectID, strings.TrimSpace(folderID))
}

// ResolveID 校验目标文件夹属于当前项目；空引用表示顶层。
func (s *AssetFolderService) ResolveID(projectID string, requested *string) (string, error) {
	if requested == nil || strings.TrimSpace(*requested) == "" {
		return "", nil
	}
	folderID := strings.TrimSpace(*requested)
	if _, err := s.store.AssetFolder(projectID, folderID); err != nil {
		return "", invalidInput("目标文件夹不存在或不属于当前素材库")
	}
	return folderID, nil
}
