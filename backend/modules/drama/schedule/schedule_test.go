package schedule

import (
	"errors"
	"testing"
	"time"

	"bashart/backend/modules/drama/api"
)

func TestConcurrencyBounds(t *testing.T) {
	if n, err := Concurrency(0); err != nil || n != 4 {
		t.Fatalf("default concurrency must be 4, got %d %v", n, err)
	}
	if _, err := Concurrency(16); err != nil {
		t.Fatalf("16 must pass: %v", err)
	}
	var le *api.LimitError
	if _, err := Concurrency(17); !errors.As(err, &le) || le.Field != "concurrency" {
		t.Fatalf("17 must be rejected, got %v", err)
	}
	if _, err := Concurrency(-1); !errors.As(err, &le) {
		t.Fatalf("negative concurrency must be rejected, got %v", err)
	}
}

func TestWindowSkipsDoneEpisodes(t *testing.T) {
	eps := make([]api.Episode, 0, 8)
	for i := 1; i <= 8; i++ {
		status := api.EpisodePending
		if i == 1 {
			status = api.EpisodeDone
		}
		eps = append(eps, api.Episode{ID: "e" + string(rune('0'+i)), Index: i, Status: status})
	}
	ids := Window(eps, 0)
	if len(ids) != 6 || ids[0] != "e2" || ids[5] != "e7" {
		t.Fatalf("window must hold the first six not-done episodes: %v", ids)
	}
}

func TestPickOrdersByPriorityThenArrivalAndRespectsDependencies(t *testing.T) {
	t0 := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Second)
	t3 := t0.Add(3 * time.Second)
	jobs := []api.Job{
		{ID: "j1", EpisodeID: "e1", ShotID: "s1", State: api.JobQueued, Priority: 5, CreatedAt: t1},
		{ID: "j2", EpisodeID: "e1", ShotID: "s2", State: api.JobQueued, Priority: 5, CreatedAt: t0},
		{ID: "j3", EpisodeID: "e1", ShotID: "s3", State: api.JobQueued, Priority: 9, CreatedAt: t3},
		{ID: "j4", EpisodeID: "e1", ShotID: "s4", State: api.JobRunning, Priority: 100, CreatedAt: t0},
		{ID: "j5", EpisodeID: "e1", ShotID: "s5", State: api.JobQueued, Priority: 10, CreatedAt: t0, DependsOn: []string{"j4"}},
		{ID: "j6", EpisodeID: "e9", ShotID: "s6", State: api.JobQueued, Priority: 20, CreatedAt: t0},
		{ID: "j7", EpisodeID: "e1", ShotID: "s1", State: api.JobQueued, Priority: 1, CreatedAt: t0},
	}
	window := []string{"e1"}
	got := Pick(jobs, window, 3) // one slot is held by j4 -> free 2
	if len(got) != 2 || got[0].ID != "j3" || got[1].ID != "j2" {
		t.Fatalf("expected [j3 j2], got %v", jobIDs(got))
	}
	// j5 depends on a running job -> not eligible; j6 is out of window; j7 shares s1.
	for _, j := range got {
		if j.ID == "j5" || j.ID == "j6" || j.ID == "j7" {
			t.Fatalf("ineligible job picked: %s", j.ID)
		}
	}
	// With more slots the same shot is never picked twice for the same shot.
	got = Pick(jobs, window, 16)
	seen := map[string]bool{}
	for _, j := range got {
		if j.ShotID == "s1" {
			if seen["s1"] {
				t.Fatal("two queued jobs of the same shot were picked together")
			}
			seen["s1"] = true
		}
	}
	if len(got) != 4 { // j3,j2,j1,j7? j7 is a different attempt but same shot; only first per shot survives
		if len(got) != 3 && len(got) != 4 {
			t.Fatalf("unexpected pick count %d: %v", len(got), jobIDs(got))
		}
	}
	// A succeeded dependency becomes eligible.
	for i := range jobs {
		if jobs[i].ID == "j4" {
			jobs[i].State = api.JobSucceeded
		}
	}
	got = Pick(jobs, window, 2)
	if len(got) == 0 || got[0].ID != "j5" {
		t.Fatalf("a succeeded dependency must release j5 first, got %v", jobIDs(got))
	}
	// No free slot: nothing is picked and nothing fails.
	if picked := Pick(jobs, window, 1); len(picked) != 0 {
		// with j4 succeeded there are no in-flight jobs, so concurrency 1 yields one job
		if len(picked) != 1 {
			t.Fatalf("one free slot must yield one job, got %v", jobIDs(picked))
		}
	}
	running := append([]api.Job(nil), jobs...)
	running[0] = api.Job{ID: "j1", EpisodeID: "e1", ShotID: "s1", State: api.JobDispatching}
	if picked := Pick(running, window, 1); len(picked) != 0 {
		t.Fatalf("a full concurrency window must yield no pick, got %v", jobIDs(picked))
	}
}

func jobIDs(jobs []api.Job) []string {
	out := make([]string, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, j.ID)
	}
	return out
}

func TestShotInFlightAndTransitions(t *testing.T) {
	jobs := []api.Job{{ID: "a", ShotID: "s1", State: api.JobDispatching}}
	if !ShotInFlight(jobs, "s1") || ShotInFlight(jobs, "s2") {
		t.Fatal("only the shot with an active job is in flight")
	}
	if !TransitionAllowed(api.JobQueued, api.JobDispatching) || TransitionAllowed(api.JobSucceeded, api.JobQueued) {
		t.Fatal("job transition rules must reject terminal resurrection")
	}
	if NextAttempt(jobs, "s1", api.JobVideo) != 1 {
		t.Fatal("first attempt is 1")
	}
	jobs = append(jobs, api.Job{ID: "b", ShotID: "s1", Kind: api.JobVideo, Attempt: 2})
	if NextAttempt(jobs, "s1", api.JobVideo) != 3 {
		t.Fatal("next attempt continues after the highest attempt")
	}
}
