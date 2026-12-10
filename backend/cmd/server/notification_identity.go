package main

import (
	"yingce/backend/internal/auth"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/handler"
	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings/secret"
)

type step16NotificationIdentity struct{ identity *auth.Service }

var _ handler.NotificationIdentityPort = step16NotificationIdentity{}

func (h step16NotificationIdentity) CurrentUser(cookie string) (*model.User, error) {
	if h.identity == nil {
		return nil, secret.ErrUnavailable
	}
	return h.identity.CurrentUser(cookie)
}

func (h step16NotificationIdentity) RecordRejectedLogin(method string, ctx auth.LoginContext, status int) error {
	if h.identity == nil {
		return secret.ErrUnavailable
	}
	return h.identity.RecordRejectedLogin(method, ctx, status)
}

func (h step16NotificationIdentity) RequireAdmin(actor *model.User) error {
	if h.identity == nil {
		return secret.ErrUnavailable
	}
	return channeladmin.RequireAdmin(actor)
}
