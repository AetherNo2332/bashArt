package shortplay

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"
)

func TestResolveResultJobFindsBoundTask(t *testing.T) {
	jobs := []model.ShortplayJob{
		{ID: "job-1", TaskID: "task-old", Status: JobSucceeded},
		{ID: "job-2", TaskID: "task-new", Status: JobRunning},
	}
	job, done, err := ResolveResultJob(jobs, " task-new ")
	if err != nil || done || job == nil || job.ID != "job-2" {
		t.Fatalf("job = %+v, done = %v, err = %v", job, done, err)
	}
}

func TestResolveResultJobTreatsTerminalAsIdempotent(t *testing.T) {
	jobs := []model.ShortplayJob{{ID: "job-1", TaskID: "task-1", Status: JobSucceeded}}
	job, done, err := ResolveResultJob(jobs, "task-1")
	if err != nil || !done || job == nil || job.ID != "job-1" {
		t.Fatalf("job = %+v, done = %v, err = %v", job, done, err)
	}
}

func TestResolveResultJobFailsClosed(t *testing.T) {
	jobs := []model.ShortplayJob{{ID: "job-1", TaskID: "task-1", Status: JobRunning}}
	if _, _, err := ResolveResultJob(jobs, ""); !errors.Is(err, ErrResultTaskRequired) {
		t.Fatalf("empty task = %v, want ErrResultTaskRequired", err)
	}
	if _, _, err := ResolveResultJob(jobs, "task-missing"); !errors.Is(err, ErrResultJobNotFound) {
		t.Fatalf("missing task = %v, want ErrResultJobNotFound", err)
	}
	if _, _, err := ResolveResultJob(nil, "task-1"); !errors.Is(err, ErrResultJobNotFound) {
		t.Fatalf("empty window = %v, want ErrResultJobNotFound", err)
	}
}
