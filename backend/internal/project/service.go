package project

import (
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Service 编排项目、章节、镜头与工作流的读写在业务项目内的规则。
// 持久化只经仓储访问，查询必须按用户过滤项目归属。
type Service struct {
	repo *repository.Repository
}

func NewService(repo *repository.Repository) *Service {
	return &Service{repo: repo}
}

// NotFoundError 表示项目内的业务对象不存在；HTTP 适配层应返回 404。
type NotFoundError struct{ Message string }

func (e *NotFoundError) Error() string { return e.Message }

// ActiveProjectForUser 读取项目并拒绝已归档项目；归档项目不能再写入制作数据。
func (s *Service) ActiveProjectForUser(userID string, projectID string) (*model.Project, error) {
	project, err := s.repo.ProjectForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	if project.Status == model.ProjectStatusArchived {
		return nil, invalidInput("项目已归档，不能修改短剧生产数据")
	}
	return project, nil
}
