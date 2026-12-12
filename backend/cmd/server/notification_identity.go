package main

import (
	"yingce/backend/internal/auth"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/handler"
	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings/secret"
)

type notificationIdentity struct{ identity *auth.Service }

var _ handler.NotificationIdentityPort = notificationIdentity{}

func (h notificationIdentity) CurrentUser(cookie string) (*model.User, error) {
	if h.identity == nil {
		return nil, secret.ErrUnavailable
	}
	return h.identity.CurrentUser(cookie)
}

func (h notificationIdentity) RecordRejectedLogin(method string, ctx auth.LoginContext, status int) error {
	if h.identity == nil {
		return secret.ErrUnavailable
	}
	return h.identity.RecordRejectedLogin(method, ctx, status)
}

func (h notificationIdentity) RequireAdmin(actor *model.User) error {
	if h.identity == nil {
		return secret.ErrUnavailable
	}
	return channeladmin.RequireAdmin(actor)
}
