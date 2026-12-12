package runops

import (
	"encoding/json"

	agentprewarm "yingce/backend/internal/agent/prewarm"
	"yingce/backend/internal/agent/sessionprewarm"
)

// PrewarmSession carries the business-owned staged reader for pre-run reads.
// Clone, Execute and the safe-error projection stay with the caller; this type
// only makes the sessionprewarm contract explicit for every consumer.
type PrewarmSession[S any] struct {
	Current      S
	Clone        func(S) (S, error)
	CloneFailure func(program string, cause error) error
	Execute      func(S, agentprewarm.Tool, string) (sessionprewarm.StagedRead, error)
	ProjectError func(error) string
}

// StagedReader binds the caller's callbacks to one admission run. Callers read
// the committed state from the returned reader after Execute returns.
func (s *PrewarmSession[S]) StagedReader() *sessionprewarm.StagedReader[S] {
	return &sessionprewarm.StagedReader[S]{
		Current: s.Current, Clone: s.Clone, CloneFailure: s.CloneFailure,
		Execute: s.Execute, ProjectError: s.ProjectError,
	}
}

// PrewarmToolResults projects admitted entries into wire records. Results stay
// raw so the model-facing payload is never re-decoded and re-encoded.
func PrewarmToolResults(entries []sessionprewarm.Entry) ([]map[string]any, error) {
	results := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		result := map[string]any{"tool": entry.Tool}
		if len(entry.Arguments) > 0 {
			var arguments any
			if err := json.Unmarshal(entry.Arguments, &arguments); err != nil {
				return nil, err
			}
			result["arguments"] = arguments
		}
		if len(entry.Result) > 0 {
			result["result"] = entry.Result
		} else {
			result["error"] = entry.Error
		}
		results = append(results, result)
	}
	return results, nil
}
