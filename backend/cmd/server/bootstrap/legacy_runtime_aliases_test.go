package bootstrap

import (
	"yingce/backend/internal/platform"
	taskmod "yingce/backend/internal/task"
	taskapplication "yingce/backend/internal/task/application"
	taskruntime "yingce/backend/internal/task/runtime"
)

type (
	RuntimeResourcePolicy      = platform.RuntimeResourcePolicy
	RuntimeStoragePolicy       = platform.RuntimeStoragePolicy
	RuntimeTaskPolicy          = platform.RuntimeTaskPolicy
	RuntimeRequestPolicy       = platform.RuntimeRequestPolicy
	RuntimePolicySetting       = platform.RuntimePolicySetting
	PublicRuntimePolicySetting = platform.PublicRuntimePolicySetting
	PublicRuntimeLimits        = platform.PublicRuntimeLimits
	FeatureAvailability        = platform.FeatureAvailability
	PublicFeatureAvailability  = platform.PublicFeatureAvailability
)

const (
	FeatureShortDrama            = platform.FeatureShortDrama
	FeatureShortplay             = platform.FeatureShortplay
	FeatureTaskCenter            = platform.FeatureTaskCenter
	FeatureCredits               = platform.FeatureCredits
	FeatureCustomChannels        = platform.FeatureCustomChannels
	FeatureFrontendModels        = platform.FeatureFrontendModels
	FeaturePluginCenter          = platform.FeaturePluginCenter
	FeatureSystemPlugins         = platform.FeatureSystemPlugins
	FeatureInspirationSources    = platform.FeatureInspirationSources
	FeatureTimelineTranscription = platform.FeatureTimelineTranscription
	FeatureImageWorkbench        = platform.FeatureImageWorkbench
	FeatureVideoWorkbench        = platform.FeatureVideoWorkbench
	FeatureEcommerce             = platform.FeatureEcommerce
	FeatureEcommerceVideo        = platform.FeatureEcommerceVideo
)

const (
	TaskRouteLogicalModel  = taskmod.TaskRouteLogicalModel
	TaskRouteSystemChannel = taskmod.TaskRouteSystemChannel
	TaskRouteCustomChannel = taskmod.TaskRouteCustomChannel
	TaskRouteWorkflow      = taskmod.TaskRouteWorkflow
)

type taskBillingRepository = taskruntime.BillingRepository
type taskBillingCoordinator = taskruntime.BillingCoordinator

var newTaskBillingCoordinator = taskruntime.NewBillingCoordinator
var errTaskBillingReview = taskruntime.ErrBillingReview

type TaskListOptions = taskapplication.TaskListOptions
