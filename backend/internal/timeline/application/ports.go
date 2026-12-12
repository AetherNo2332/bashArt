package application

import (
	"context"
	"errors"
	"io"
	"reflect"
	"time"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/model"
	taskapp "yingce/backend/internal/task/application"
)

var ErrUnavailable = errors.New("timeline application unavailable")
var ErrTaskStateConflict = errors.New("timeline task state conflict")

type Store interface {
	SaveCompletion(*model.Task, model.TaskStatus) error
	UpdateTerminal(string, string, model.TaskStatus, model.TaskStatus, string, string, time.Time) (bool, error)
	UpdateProgress(string, string, string, int) error
}
type MediaPort interface {
	Resource(string, string) (*model.Resource, error)
	OpenResource(string, string) (*model.Resource, io.ReadCloser, error)
	StoreResource(resource.WriteRequest, io.Reader) (*model.Resource, bool, error)
}
type SubmissionPort interface {
	SubmitLocalTask(context.Context, string, taskapp.TaskIntent, taskapp.SubmissionAuthority) (*model.Task, error)
}
type Effects struct {
	Draining             func() bool
	RequireTranscription func() error
	Policy               func() error
	Log                  func(string, string, string, string, string) error
}
type Service struct {
	store   Store
	media   MediaPort
	submit  SubmissionPort
	effects Effects
}

func portNil(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return r.IsNil()
	}
	return false
}
func New(store Store, media MediaPort, submit SubmissionPort, effects Effects) (*Service, error) {
	if portNil(store) || portNil(media) || portNil(submit) || effects.Draining == nil || effects.RequireTranscription == nil || effects.Policy == nil || effects.Log == nil {
		return nil, ErrUnavailable
	}
	return &Service{store: store, media: media, submit: submit, effects: effects}, nil
}
func (s *Service) ready() error {
	if s == nil || portNil(s.store) || portNil(s.media) || portNil(s.submit) {
		return ErrUnavailable
	}
	return nil
}
