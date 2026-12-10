package main

import "yingce/backend/cmd/server/bootstrap"

var decodeStep16TaskWire = bootstrap.DecodeStep16TaskWire
var ensureBuiltinWorkbenchCatalog = bootstrap.EnsureBuiltinWorkbenchCatalog
var newAppService = bootstrap.NewAppService
var newPaymentRuntime = bootstrap.NewPaymentRuntime
var newStep14SettingsRuntime = bootstrap.NewStep14SettingsRuntime
var newStep15ProjectRuntime = bootstrap.NewStep15ProjectRuntime
var newStep16EagleRuntime = bootstrap.NewStep16EagleRuntime
var prepareStep14ChannelDomain = bootstrap.PrepareStep14ChannelDomain
var prepareStep14ModelDomain = bootstrap.PrepareStep14ModelDomain
var prepareStep16Foundation = bootstrap.PrepareStep16Foundation
var prepareStep16Support = bootstrap.PrepareStep16Support
var prepareTaskServices = bootstrap.PrepareTaskServices
var step16CreateEcommercePlanningTask = bootstrap.Step16CreateEcommercePlanningTask

type step16EagleRuntime = bootstrap.Step16EagleRuntime
