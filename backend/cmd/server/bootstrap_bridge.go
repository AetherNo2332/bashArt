package main

import "yingce/backend/cmd/server/bootstrap"

var decodeTaskWire = bootstrap.DecodeTaskWire
var ensureBuiltinWorkbenchCatalog = bootstrap.EnsureBuiltinWorkbenchCatalog
var newAppService = bootstrap.NewAppService
var newPaymentRuntime = bootstrap.NewPaymentRuntime
var newSettingsRuntime = bootstrap.NewSettingsRuntime
var newProjectRuntime = bootstrap.NewProjectRuntime
var newEagleRuntime = bootstrap.NewEagleRuntime
var prepareChannelRuntime = bootstrap.PrepareChannelRuntime
var prepareModelRuntime = bootstrap.PrepareModelRuntime
var prepareFoundation = bootstrap.PrepareFoundation
var prepareSupportRuntime = bootstrap.PrepareSupportRuntime
var prepareTaskServices = bootstrap.PrepareTaskServices
var createEcommercePlanningTask = bootstrap.CreateEcommercePlanningTask

type eagleRuntime = bootstrap.EagleRuntime
