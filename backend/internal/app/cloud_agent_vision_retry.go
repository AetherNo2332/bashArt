package app

import "yingce/backend/internal/provider"

type cloudAgentVisionBatchErrorClass = provider.VisionBatchErrorClass

const (
	cloudAgentVisionBatchCapacity  = provider.VisionBatchCapacity
	cloudAgentVisionBatchPermanent = provider.VisionBatchPermanent
)

func classifyCloudAgentVisionBatchError(err error) cloudAgentVisionBatchErrorClass {
	return provider.ClassifyVisionBatchError(err)
}
