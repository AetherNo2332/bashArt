package platform

import (
	"context"
	"errors"
	"time"

	"yingce/backend/internal/policysettings"
)

// SnapshotMode makes freshness explicit. Strong paths (task admission, Agent
// claim, billing) must use SnapshotFresh; UI projections may use
// SnapshotCached.
type SnapshotMode string

const (
	SnapshotFresh  SnapshotMode = "fresh"
	SnapshotCached SnapshotMode = "cached"
)

// PolicyRevision is the combined revision of a policy snapshot. Until the
// system_settings revision column lands (D1) it stays 0; callers must not
// treat 0 as "unchanged".
type PolicyRevision int64

// PolicySnapshot is one coherent read of runtime policy and feature flags.
// Model access is deliberately absent; that belongs to AUTHZ-01.
type PolicySnapshot struct {
	Revision PolicyRevision
	Runtime  RuntimePolicySetting
	Features FeatureAvailability
	ReadAt   time.Time
	Mode     SnapshotMode
}

type policySnapshotContextKey struct{}

// WithPolicySnapshot attaches an already-loaded snapshot to a request context.
func WithPolicySnapshot(ctx context.Context, snapshot PolicySnapshot) context.Context {
	return context.WithValue(ctx, policySnapshotContextKey{}, snapshot)
}

// PolicySnapshotFrom returns the snapshot attached by WithPolicySnapshot.
func PolicySnapshotFrom(ctx context.Context) (PolicySnapshot, bool) {
	snapshot, ok := ctx.Value(policySnapshotContextKey{}).(PolicySnapshot)
	return snapshot, ok
}

// Snapshot loads runtime policy and feature flags once. Fresh always reads the
// database; cached reuses the bounded 2-second read cache.
func (s *Service) Snapshot(ctx context.Context, mode SnapshotMode) (PolicySnapshot, error) {
	if s == nil {
		return PolicySnapshot{}, &policysettings.ErrStoreUnavailable{Cause: errors.New("platform service is nil")}
	}
	if mode == SnapshotFresh {
		return s.loadPolicySnapshot(ctx, SnapshotFresh)
	}
	if s.policySnapshotCache == nil {
		return s.loadPolicySnapshot(ctx, SnapshotCached)
	}
	return s.policySnapshotCache.Get(ctx, "policy", func(ctx context.Context) (PolicySnapshot, int, error) {
		reader := &Service{repo: s.repo.WithContext(ctx), host: s.host, Coordinator: s.Coordinator}
		snapshot, err := reader.loadPolicySnapshot(ctx, SnapshotCached)
		return snapshot, 2048, err
	})
}

func (s *Service) loadPolicySnapshot(ctx context.Context, mode SnapshotMode) (PolicySnapshot, error) {
	runtime, err := s.loadRuntimePolicy(ctx)
	if err != nil {
		return PolicySnapshot{}, err
	}
	features, err := s.loadFeatureAvailability(ctx)
	if err != nil {
		return PolicySnapshot{}, err
	}
	return PolicySnapshot{
		Runtime:  runtime,
		Features: features,
		ReadAt:   time.Now(),
		Mode:     mode,
	}, nil
}

func (s *Service) loadRuntimePolicy(ctx context.Context) (RuntimePolicySetting, error) {
	reader := s
	if ctx != nil {
		reader = &Service{repo: s.repo.WithContext(ctx), host: s.host, Coordinator: s.Coordinator}
	}
	_, value, err := reader.readRuntimePolicy()
	return value, err
}

func (s *Service) loadFeatureAvailability(ctx context.Context) (FeatureAvailability, error) {
	reader := s
	if ctx != nil {
		reader = &Service{repo: s.repo.WithContext(ctx), host: s.host, Coordinator: s.Coordinator}
	}
	_, value, err := reader.readFeatureAvailability()
	return value, err
}

// clearPolicyCaches drops every derived view after a policy write so a cached
// snapshot cannot outlive the row it was built from.
func (s *Service) clearPolicyCaches() {
	if s.concurrencyCache != nil {
		s.concurrencyCache.Clear()
	}
	if s.runtimePolicyCache != nil {
		s.runtimePolicyCache.Clear()
	}
	if s.policySnapshotCache != nil {
		s.policySnapshotCache.Clear()
	}
}
