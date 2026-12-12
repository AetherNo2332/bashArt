package drama

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
	"yingce/backend/internal/timeline"
)

var (
	ErrJobActiveTaskLimit         = errors.New("drama job active task limit reached")
	ErrJobInsufficientCredits     = errors.New("drama job insufficient credits")
	ErrJobLogicalModelUnavailable = errors.New("drama job logical model unavailable")
)

// JobAdmission is the quota slice the job commit needs. It is a narrow copy of
// the runtime policy: the store validates the task quota, the service maps the
// active-task limit back to the user-facing error.
type JobAdmission struct {
	ActiveTaskLimit int
	TaskCountLimit  int64
	TaskDataGB      int64
}

// JobCommit carries the frozen values of one job/task binding. The store owns
// the transaction; the service owns authority, stamping and error mapping.
type JobCommit struct {
	Task           *model.Task
	Order          *model.BillingOrder
	BoundJob       *model.DramaJob
	ExpectedStatus string
	ExpectedTaskID string
	Owner          identity.OwnerScope
	Grant          identity.Grant
	Admission      JobAdmission
	Submissions    []*model.PlatformSubmission
}

// JobTaskStore commits the task, its control binding and the job CAS in one
// transaction. The same configured repository must serve the job and the task.
type JobTaskStore interface {
	CommitJobTask(JobCommit) error
}

// JobTasksOptions binds the job task service to narrow owners. No repository
// or transaction callback crosses this boundary; the store receives the
// frozen commit record instead.
type JobTasksOptions struct {
	Store     JobTaskStore
	Principal func(string) (identity.Principal, error)
	Grant     func(context.Context, identity.Principal, taskmod.TargetRef) (identity.Grant, error)
	Admission func() (JobAdmission, error)
	Activity  func(string, string, int)
	Log       func(*model.TaskLog) error
	Wake      func()
	Locker    func() sync.Locker
	Draining  func() bool
}

// JobTasks implements JobTaskPort over the narrow options above.
type JobTasks struct{ options JobTasksOptions }

func NewJobTasks(options JobTasksOptions) (*JobTasks, error) {
	for _, value := range []any{options.Store, options.Principal, options.Grant, options.Admission, options.Activity, options.Log, options.Wake, options.Locker, options.Draining} {
		if jobPortMissing(value) {
			return nil, ErrTaskControlUnavailable
		}
	}
	return &JobTasks{options: options}, nil
}

var _ JobTaskPort = (*JobTasks)(nil)

func (s *JobTasks) ready() error {
	if s == nil {
		return ErrTaskControlUnavailable
	}
	for _, value := range []any{s.options.Store, s.options.Principal, s.options.Grant, s.options.Admission, s.options.Activity, s.options.Log, s.options.Wake, s.options.Locker, s.options.Draining} {
		if jobPortMissing(value) {
			return ErrTaskControlUnavailable
		}
	}
	return nil
}

// jobAuthority is the server-side owner/target pair a submission is stamped
// with. It contains no client-supplied field.
type jobAuthority struct {
	principal identity.Principal
	grant     identity.Grant
}

func (s *JobTasks) submissionGrant(job *model.DramaJob, row *model.Task) (jobAuthority, error) {
	if job == nil || row == nil || strings.TrimSpace(row.UserID) == "" {
		return jobAuthority{}, taskmod.ErrControlBindingTask
	}
	if strings.TrimSpace(job.ProjectID) == "" || strings.TrimSpace(row.ProjectID) != strings.TrimSpace(job.ProjectID) {
		return jobAuthority{}, taskmod.ErrControlBindingTarget
	}
	principal, err := s.options.Principal(row.UserID)
	if err != nil {
		return jobAuthority{}, err
	}
	grant, err := s.options.Grant(context.Background(), principal, TargetForProject(job.ProjectID))
	return jobAuthority{principal: principal, grant: grant}, err
}

func (a jobAuthority) stamp(row *model.Task) {
	row.OwnerKind = string(a.principal.Owner.Kind)
	row.TargetKind = string(a.grant.Target.Kind)
	row.TargetID = a.grant.Target.ID
	row.ConsumerKind = string(Consumer)
	row.GrantID = a.grant.ID
	row.ControlEpoch = a.grant.Epoch
}

func (s *JobTasks) CommitJobTask(job *model.DramaJob, row *model.Task, order *model.BillingOrder, submission ...*model.PlatformSubmission) (*model.Task, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	admission, err := s.options.Admission()
	if err != nil {
		return nil, err
	}
	control, err := s.submissionGrant(job, row)
	if err != nil {
		return nil, err
	}
	control.stamp(row)
	if order != nil {
		row.BillingOrderID = order.ID
	}
	bound := *job
	bound.Status, bound.TaskID, bound.CostMicrocredits = model.DramaJobRunning, row.ID, 0
	if bound.StartedAt == nil {
		now := time.Now()
		bound.StartedAt = &now
	}
	commit := JobCommit{
		Task: row, Order: order, BoundJob: &bound,
		ExpectedStatus: job.Status, ExpectedTaskID: job.TaskID,
		Owner: control.principal.Owner, Grant: control.grant,
		Admission: admission, Submissions: submission,
	}
	locker := s.options.Locker()
	if locker == nil {
		return nil, ErrTaskControlUnavailable
	}
	locker.Lock()
	err = s.options.Store.CommitJobTask(commit)
	locker.Unlock()
	if err = jobCommitError(err, admission.ActiveTaskLimit); err != nil {
		return nil, err
	}
	*job = bound
	s.options.Activity(row.UserID, "task", 1)
	_ = s.options.Log(&model.TaskLog{ID: kernel.NewID(), UserID: row.UserID, TaskID: row.ID, TraceID: row.TraceID, RequestID: row.RequestID, Level: "info", Message: "短剧任务已进入队列并绑定作业"})
	s.options.Wake()
	output := taskmod.PublicTask(*row)
	return &output, nil
}

func (s *JobTasks) CreateRenderTask(project *model.Project, plan timeline.RenderProject, job *model.DramaJob) (*model.Task, bool, error) {
	if err := s.ready(); err != nil {
		return nil, false, err
	}
	if project == nil || job == nil {
		return nil, false, taskmod.ErrControlBindingTarget
	}
	if s.options.Draining() {
		return nil, false, &kernel.AppError{Status: 503, Code: 503, Message: "服务正在维护，暂不接受新的生成任务", Retryable: true}
	}
	if !timeline.BuildRenderPlan(plan).HasMedia {
		return nil, false, kernel.BadAuthRequest("时间线没有可渲染的媒体片段")
	}
	// The former prepare-only path reads policy before building the task; retain
	// this readiness check even though CommitJobTask reads the current policy.
	if _, err := s.options.Admission(); err != nil {
		return nil, false, err
	}
	input, err := json.Marshal(struct {
		ProjectID string                 `json:"projectId"`
		Timeline  timeline.RenderProject `json:"timeline"`
	}{ProjectID: strings.TrimSpace(project.ID), Timeline: plan})
	if err != nil {
		return nil, false, err
	}
	row := &model.Task{ID: kernel.NewID(), UserID: project.UserID, ProjectID: strings.TrimSpace(project.ID), Type: model.TaskTypeTimelineRender, Status: model.TaskStatusQueued, Stage: "等待队列调度", Progress: 5, Prompt: "时间线渲染", Provider: "local", Model: "ffmpeg", InputJSON: string(input)}
	row, err = s.CommitJobTask(job, row, nil)
	return row, false, err
}

func (s *JobTasks) ActiveTaskLimit() (int, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	admission, err := s.options.Admission()
	return admission.ActiveTaskLimit, err
}

func jobCommitError(err error, limit int) error {
	switch {
	case errors.Is(err, ErrJobActiveTaskLimit):
		return kernel.BadAuthRequest(fmt.Sprintf("同时排队或运行的任务最多 %d 个，请等待已有任务完成", limit))
	case errors.Is(err, ErrJobInsufficientCredits):
		return kernel.BadAuthRequest("积分不足，请先使用兑换码充值")
	case errors.Is(err, ErrJobLogicalModelUnavailable):
		return kernel.BadAuthRequest("所选模型已停用、归档或配置已更新，请重新选择")
	default:
		return err
	}
}
