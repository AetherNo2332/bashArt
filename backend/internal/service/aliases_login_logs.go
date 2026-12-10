package service

import (
	"yingce/backend/internal/auth"
	"yingce/backend/internal/auth/loginadmin"
	"yingce/backend/internal/billing"
)

type LoginContext = auth.LoginContext
type LoginLogQuery = loginadmin.LoginLogQuery
type LoginLogPage = loginadmin.LoginLogPage

type EmailLogQuery = auth.EmailLogQuery
type NotificationSettings = billing.NotificationSettings
