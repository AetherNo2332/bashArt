package observability

import (
	"errors"
	"reflect"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrDiagnosticTaskNotFound = errors.New("diagnostics: task not found")

type DiagnosticFilter struct {
	UserID            string
	From, To          time.Time
	TaskID, ProjectID string
}

type DiagnosticTaskContext struct{ ProjectID string }

type DiagnosticStore interface {
	TaskContextForUser(userID, taskID string) (DiagnosticTaskContext, error)
	DiagnosticTasks(DiagnosticFilter) ([]model.Task, error)
	DiagnosticTaskLogs(DiagnosticFilter) ([]model.TaskLog, error)
	DiagnosticAPICallLogs(DiagnosticFilter) ([]model.ApiCallLog, error)
}

type DiagnosticBrand struct{ Name, Slug string }

type DiagnosticBrandReader interface {
	DiagnosticBrand() (DiagnosticBrand, error)
}

type DiagnosticOptions struct {
	Store DiagnosticStore
	Brand DiagnosticBrandReader
	NewID func() string
	Now   func() time.Time
}

type DiagnosticService struct {
	store DiagnosticStore
	brand DiagnosticBrandReader
	newID func() string
	now   func() time.Time
}

func NewDiagnosticService(options DiagnosticOptions) (*DiagnosticService, error) {
	if nilDiagnosticDependency(options.Store) || nilDiagnosticDependency(options.Brand) {
		return nil, errors.New("diagnostics: store and brand reader are required")
	}
	if options.NewID == nil {
		options.NewID = kernel.NewID
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	return &DiagnosticService{store: options.Store, brand: options.Brand, newID: options.NewID, now: options.Now}, nil
}

func nilDiagnosticDependency(port any) bool {
	if port == nil {
		return true
	}
	value := reflect.ValueOf(port)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	}
	return false
}
