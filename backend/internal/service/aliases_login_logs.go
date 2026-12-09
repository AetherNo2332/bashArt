package service

import (
	"yingce/backend/internal/app"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/auth/loginadmin"
)

type LoginContext = auth.LoginContext
type LoginLogQuery = loginadmin.LoginLogQuery
type LoginLogPage = loginadmin.LoginLogPage

type EmailLogQuery = auth.EmailLogQuery
type NotificationSettings = app.NotificationSettings
