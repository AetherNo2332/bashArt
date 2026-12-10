package scheduler

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSchedulerDefaultSettingsReadsEnvironment(t *testing.T) {
	env := map[string]string{
		"CANVAS_AGENT_CONCURRENCY":             "8",
		"CANVAS_AGENT_MAX_SESSIONS":            "32",
		"CANVAS_AGENT_MAX_SESSIONS_PER_USER":   "12",
		"CANVAS_AGENT_MAX_SESSIONS_PER_CANVAS": "20",
	}
	settings := DefaultSettings(func(key string) string { return env[key] })
	if settings.DispatchConcurrency != 8 || settings.MaxResidentSessions != 32 || settings.MaxResidentPerUser != 12 || settings.MaxResidentPerCanvas != 20 {
		t.Fatalf("environment defaults = %+v", settings)
	}
	defaults := DefaultSettings(nil)
	if defaults.DispatchConcurrency != 4 || defaults.MaxResidentSessions != 64 || defaults.MaxResidentPerUser != 32 || defaults.MaxResidentPerCanvas != 16 {
		t.Fatalf("built-in defaults = %+v", defaults)
	}
	lowSessions := DefaultSettings(func(key string) string {
		if key == "CANVAS_AGENT_MAX_SESSIONS" {
			return "4"
		}
		return ""
	})
	if lowSessions.MaxResidentPerCanvas != 4 {
		t.Fatalf("per-canvas ceiling = %d", lowSessions.MaxResidentPerCanvas)
	}
	invalid := DefaultSettings(func(string) string { return "-3" })
	if invalid.DispatchConcurrency != 4 || invalid.MaxResidentPerUser != 32 {
		t.Fatalf("invalid environment accepted: %+v", invalid)
	}
}

func TestSchedulerCapacityReportBounds(t *testing.T) {
	valid := CapacityReport{Active: 1, Capacity: 2, ClaimReservations: 1, DispatchActive: 1, ReadyQueued: 3, Readiness: "ready"}
	if !ValidCapacityReport("worker", valid) {
		t.Fatal("valid capacity report rejected")
	}
	if !ValidCapacityReport("worker", CapacityReport{Active: 32, Capacity: 16, Draining: true, Readiness: "draining"}) {
		t.Fatal("draining worker may exceed capacity")
	}
	for name, test := range map[string]struct {
		owner  string
		report CapacityReport
	}{
		"empty owner":       {"", valid},
		"negative active":   {"worker", CapacityReport{Active: -1, Capacity: 1, Readiness: "ready"}},
		"zero capacity":     {"worker", CapacityReport{Capacity: 0, Readiness: "ready"}},
		"over capacity":     {"worker", CapacityReport{Active: 3, Capacity: 2, Readiness: "ready"}},
		"claim overflow":    {"worker", CapacityReport{Capacity: 2, ClaimReservations: 17, Readiness: "ready"}},
		"dispatch overflow": {"worker", CapacityReport{Capacity: 2, DispatchActive: 17, Readiness: "ready"}},
		"unknown readiness": {"worker", CapacityReport{Capacity: 2, Readiness: "unknown"}},
		"long reason":       {"worker", CapacityReport{Capacity: 2, Readiness: "ready", ReadinessReason: strings.Repeat("x", 513)}},
	} {
		t.Run(name, func(t *testing.T) {
			if ValidCapacityReport(test.owner, test.report) {
				t.Fatalf("invalid report accepted: %+v", test.report)
			}
		})
	}
}

func TestSchedulerClaimCapacityBounds(t *testing.T) {
	if err := ValidateClaimCapacity("worker", 1, 2); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		owner    string
		active   int
		capacity int
	}{
		{"", 0, 1}, {"worker", -1, 1}, {"worker", 0, 0}, {"worker", 0, 65}, {"worker", 3, 2},
	} {
		if err := ValidateClaimCapacity(test.owner, test.active, test.capacity); !errors.Is(err, ErrInvalidCapacity) {
			t.Fatalf("capacity %+v error = %v", test, err)
		}
	}
}

func TestSchedulerAvailability(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	if got := ComputeAvailability(false, now, nil); got.Configured || got.QueueReason != "not_configured" {
		t.Fatalf("unconfigured availability = %+v", got)
	}
	if got := ComputeAvailability(true, now, nil); got.QueueReason != "worker_offline" {
		t.Fatalf("offline availability = %+v", got)
	}
	stale := Instance{Readiness: "ready", Capacity: 1, UpdatedAt: now.Add(-time.Minute)}
	if got := ComputeAvailability(true, now, []Instance{stale}); got.QueueReason != "worker_offline" || got.ReadyWorkers != 0 {
		t.Fatalf("stale worker counted: %+v", got)
	}
	degraded := Instance{Readiness: "degraded", Capacity: 1, UpdatedAt: now}
	if got := ComputeAvailability(true, now, []Instance{degraded}); got.QueueReason != "worker_not_ready" {
		t.Fatalf("degraded availability = %+v", got)
	}
	full := Instance{Readiness: "ready", Capacity: 1, Active: 1, UpdatedAt: now}
	if got := ComputeAvailability(true, now, []Instance{full}); got.QueueReason != "capacity" || got.ReadyWorkers != 1 {
		t.Fatalf("full availability = %+v", got)
	}
	free := Instance{Readiness: "ready", Capacity: 2, Active: 1, ClaimReservations: 0, UpdatedAt: now}
	if got := ComputeAvailability(true, now, []Instance{free}); got.QueueReason != "" || got.ReadyWorkers != 1 {
		t.Fatalf("free availability = %+v", got)
	}
	draining := Instance{Readiness: "ready", Draining: true, Capacity: 2, UpdatedAt: now}
	if got := ComputeAvailability(true, now, []Instance{draining}); got.QueueReason != "worker_not_ready" {
		t.Fatalf("draining worker counted ready: %+v", got)
	}
}

func TestSchedulerPhaseContract(t *testing.T) {
	for _, phase := range []string{"ready", "advancing", "waiting_model", "waiting_tool", "waiting_approval", "waiting_compaction", "waiting_resource", "retry_delay"} {
		if err := ValidatePhase(PhaseRequest{Phase: phase}); err != nil {
			t.Fatalf("phase %q rejected: %v", phase, err)
		}
	}
	for name, request := range map[string]PhaseRequest{
		"unknown phase": {Phase: "running"},
		"long kind":     {Phase: "ready", Kind: strings.Repeat("k", 33)},
		"long wait id":  {Phase: "ready", WaitID: strings.Repeat("w", 241)},
		"long reason":   {Phase: "ready", Reason: strings.Repeat("r", 161)},
	} {
		t.Run(name, func(t *testing.T) {
			if err := ValidatePhase(request); !errors.Is(err, ErrInvalidPhase) {
				t.Fatalf("phase error = %v", err)
			}
		})
	}
}

func TestSchedulerContinuationInstructionLimit(t *testing.T) {
	one := InstructionLimit(16000, 1)
	if one <= 0 || one >= 16000 {
		t.Fatalf("limit for one task = %d", one)
	}
	if many := InstructionLimit(16000, 3); many >= one {
		t.Fatalf("limit must shrink with task count: one=%d many=%d", one, many)
	}
	if floor := InstructionLimit(1000, 100); floor != continuationMinInstructionRunes {
		t.Fatalf("limit floor = %d", floor)
	}
	if negative := InstructionLimit(16000, -1); negative != InstructionLimit(16000, 0) {
		t.Fatalf("negative task count = %d", negative)
	}
}
