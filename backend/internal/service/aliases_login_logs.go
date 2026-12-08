package service

import (
	"yingce/backend/internal/app"
	"yingce/backend/internal/auth"
)

type LoginContext = auth.LoginContext
type LoginLogQuery = app.LoginLogQuery
type LoginLogPage = app.LoginLogPage

type EmailLogQuery = auth.EmailLogQuery
type NotificationSettings = app.NotificationSettings
