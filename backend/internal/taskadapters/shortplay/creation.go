package shortplay

import "yingce/backend/internal/model"

// CreationTxPort is the shortplay consumer's commit effect, bound to the task
// creation transaction by the host. It exposes no persistence handle.
type CreationTxPort interface {
	CreateTaskControlBinding(*model.TaskControlBinding) error
	LinkShortplayJobTaskIfEmpty(jobID, taskID, payloadJSON string) (bool, error)
	UpdateShortplayAssetImageStatus(shortplayID string, assetID int, status string) error
	UpdateShortplayAssetAudioStatus(shortplayID string, assetID int, status string) error
}

type TaskCreatedEffect func(CreationTxPort, *model.Task) error
