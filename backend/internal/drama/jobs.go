package drama

// JobView is the queue-facing snapshot of one drama job. It carries no payload
// and no provider configuration.
type JobView struct {
	ID               string `json:"id"`
	Kind             string `json:"kind"`
	Status           string `json:"status"`
	Label            string `json:"label"`
	Error            string `json:"error,omitempty"`
	EpisodeID        string `json:"episodeId,omitempty"`
	ShotID           string `json:"shotId,omitempty"`
	TaskID           string `json:"taskId,omitempty"`
	CostMicrocredits int64  `json:"costMicrocredits"`
	Attempt          int    `json:"attempt"`
	CreatedAt        string `json:"createdAt"`
	StartedAt        string `json:"startedAt,omitempty"`
	FinishedAt       string `json:"finishedAt,omitempty"`
	UpdatedAt        string `json:"updatedAt"`
	// ProviderStage is the upstream progress text while a task is generating
	// (for example a queue position); empty until the upstream accepted it.
	ProviderStage string `json:"providerStage,omitempty"`
	// Wait explains why a queued job has not been submitted yet (production
	// paused, account task limit, pool limit); empty when the next round will
	// submit it.
	Wait string `json:"wait,omitempty"`
}
