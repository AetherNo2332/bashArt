package main

import (
	"io"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

type step17MediaReads struct {
	repo *repository.Repository
	svc  *service.Service
}

func (h *step17MediaReads) Orders(userID string, ids []string) ([]mediaflow.Order, error) {
	if h == nil || h.repo == nil {
		return nil, mediaflow.ErrUnavailable
	}
	rows, err := h.repo.BillingOrdersByTaskIDs(userID, ids)
	if err != nil {
		return nil, err
	}
	out := make([]mediaflow.Order, 0, len(rows))
	for taskID, row := range rows {
		out = append(out, mediaflow.Order{TaskID: taskID, Amount: row.AmountMicrocredits})
	}
	return out, nil
}
func (h *step17MediaReads) ActiveTasks(userID string) (int64, error) {
	if h == nil || h.repo == nil {
		return 0, mediaflow.ErrUnavailable
	}
	return h.repo.ActiveTaskCountForUser(userID)
}
func (h *step17MediaReads) Policy() (platform.RuntimePolicySetting, error) {
	if h == nil || h.svc == nil || h.svc.Platform() == nil {
		return platform.RuntimePolicySetting{}, mediaflow.ErrUnavailable
	}
	return h.svc.Platform().RuntimePolicy()
}
func (h *step17MediaReads) Open(userID, id string) (io.ReadCloser, error) {
	if h == nil || h.svc == nil {
		return nil, mediaflow.ErrUnavailable
	}
	_, reader, err := h.svc.OpenResource(userID, id)
	return reader, err
}

var _ mediaflow.BillingReader = (*step17MediaReads)(nil)
var _ mediaflow.PolicyReader = (*step17MediaReads)(nil)
var _ mediaflow.ResourceOpener = (*step17MediaReads)(nil)
