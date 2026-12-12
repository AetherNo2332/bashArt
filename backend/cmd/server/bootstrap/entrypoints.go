package bootstrap

import "yingce/backend/internal/assets/eagle"

var DecodeTaskWire = decodeTaskWire
var EnsureBuiltinWorkbenchCatalog = ensureBuiltinWorkbenchCatalog
var NewPaymentRuntime = newPaymentRuntime
var NewSettingsRuntime = newSettingsRuntime
var NewProjectRuntime = newProjectRuntime
var NewEagleRuntime = eagle.NewRuntime
var PrepareChannelRuntime = composeChannelRuntime
var PrepareModelRuntime = composeModelRuntime
var PrepareFoundation = composeFoundation
var PrepareSupportRuntime = composeSupportRuntime
var PrepareTaskServices = prepareTaskServices
var CreateEcommercePlanningTask = createEcommercePlanningTask

type EagleRuntime = eagle.Runtime
