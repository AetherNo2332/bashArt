// axis: drama.schedule | root: none

// Package schedule owns the D05 dispatch ordering invariants: concurrency
// 1..16 (default 4), a six-episode production window, priority first then
// arrival order, dependency waiting, and at most one in-flight job per shot.
// Drama decides dependencies; capability/task owns the real worker lease.
package schedule

import (
	"fmt"
	"sort"

	"bashart/backend/modules/drama/api"
)

// ValidateConcurrency enforces the 1..16 bound on an explicit value.
func ValidateConcurrency(n int) error {
	if n < api.MinConcurrency || n > api.MaxConcurrency {
		return &api.LimitError{Field: "concurrency", Limit: api.MaxConcurrency, Actual: n}
	}
	return nil
}

// Concurrency applies the default of 4 to an omitted value.
func Concurrency(n int) (int, error) {
	if n == 0 {
		return api.DefaultConcurrency, nil
	}
	if err := ValidateConcurrency(n); err != nil {
		return 0, err
	}
	return n, nil
}

// InFlight reports whether a job state holds a slot (dispatching or running).
func InFlight(state string) bool {
	return state == api.JobDispatching || state == api.JobRunning
}

// ShotInFlight reports whether the shot has any in-flight job.
func ShotInFlight(jobs []api.Job, shotID string) bool {
	if shotID == "" {
		return false
	}
	for _, j := range jobs {
		if j.ShotID == shotID && InFlight(j.State) {
			return true
		}
	}
	return false
}

// Window returns the IDs of the first size (default 6) not-yet-done episodes
// in index order. A done episode leaves the window and the next one enters.
func Window(episodes []api.Episode, size int) []string {
	if size <= 0 {
		size = api.ProductionWindow
	}
	ordered := append([]api.Episode(nil), episodes...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Index != ordered[j].Index {
			return ordered[i].Index < ordered[j].Index
		}
		return ordered[i].ID < ordered[j].ID
	})
	out := make([]string, 0, size)
	for _, ep := range ordered {
		if ep.Status == api.EpisodeDone {
			continue
		}
		out = append(out, ep.ID)
		if len(out) == size {
			break
		}
	}
	return out
}

// DependenciesSatisfied reports whether every job this job depends on exists in
// jobs and has succeeded. A missing dependency never counts as satisfied.
func DependenciesSatisfied(jobs []api.Job, job api.Job) bool {
	byID := make(map[string]api.Job, len(jobs))
	for _, j := range jobs {
		byID[j.ID] = j
	}
	for _, dep := range job.DependsOn {
		d, ok := byID[dep]
		if !ok || d.State != api.JobSucceeded {
			return false
		}
	}
	return true
}

// Pick returns the queued jobs that may be dispatched now, in order: priority
// descending, then creation time ascending, then id. It respects the episode
// window, dependency completion, free concurrency slots (concurrency minus
// currently in-flight jobs) and allows at most one candidate per shot.
func Pick(jobs []api.Job, windowIDs []string, concurrency int) []api.Job {
	if concurrency <= 0 {
		concurrency = api.DefaultConcurrency
	}
	inFlight := 0
	for _, j := range jobs {
		if InFlight(j.State) {
			inFlight++
		}
	}
	free := concurrency - inFlight
	if free <= 0 {
		return nil
	}
	inWindow := make(map[string]bool, len(windowIDs))
	for _, id := range windowIDs {
		inWindow[id] = true
	}
	candidates := make([]api.Job, 0)
	for _, j := range jobs {
		if j.State != api.JobQueued {
			continue
		}
		if j.EpisodeID == "" || !inWindow[j.EpisodeID] {
			continue
		}
		if !DependenciesSatisfied(jobs, j) {
			continue
		}
		if ShotInFlight(jobs, j.ShotID) {
			continue
		}
		candidates = append(candidates, j)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.Priority != b.Priority {
			return a.Priority > b.Priority
		}
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.Before(b.CreatedAt)
		}
		return a.ID < b.ID
	})
	out := make([]api.Job, 0, free)
	takenShot := map[string]bool{}
	for _, j := range candidates {
		if len(out) >= free {
			break
		}
		if j.ShotID != "" && takenShot[j.ShotID] {
			continue
		}
		if j.ShotID != "" {
			takenShot[j.ShotID] = true
		}
		out = append(out, j)
	}
	return out
}

// ValidateKind checks the four declared job kinds.
func ValidateKind(kind string) error {
	switch kind {
	case api.JobText, api.JobImage, api.JobVideo, api.JobRender:
		return nil
	}
	return fmt.Errorf("%w: unknown job kind %q", api.ErrInvalid, kind)
}

// NextAttempt returns the next attempt number for jobs of the same shot/kind.
func NextAttempt(jobs []api.Job, shotID, kind string) int {
	max := 0
	for _, j := range jobs {
		if j.ShotID == shotID && j.Kind == kind && j.Attempt > max {
			max = j.Attempt
		}
	}
	return max + 1
}

// TransitionAllowed reports whether the job state machine allows from -> to.
func TransitionAllowed(from, to string) bool {
	switch from {
	case api.JobQueued:
		return to == api.JobDispatching || to == api.JobCanceled
	case api.JobDispatching:
		return to == api.JobRunning || to == api.JobSucceeded || to == api.JobFailed || to == api.JobCanceled || to == api.JobQueued
	case api.JobRunning:
		return to == api.JobSucceeded || to == api.JobFailed || to == api.JobCanceled
	case api.JobFailed:
		return to == api.JobQueued || to == api.JobCanceled
	}
	return false
}
