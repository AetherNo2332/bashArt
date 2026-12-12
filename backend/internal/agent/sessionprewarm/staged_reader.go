package sessionprewarm

import (
	"encoding/json"
	"yingce/backend/internal/agent/prewarm"
)

// StagedRead defers receipt serialization until strict program outcomes have
// been checked. The executor retains business-specific outcome classification.
type StagedRead struct {
	Result  func() (json.RawMessage, error)
	Failure func(program string) error
}

// StagedReader owns the clone/read/admit/commit sequence. Clone must detach all
// authority-bearing state and restore any process-only fields omitted by codecs.
// Execute must mutate only its staged state; external writes are forbidden.
type StagedReader[S any] struct {
	Current      S
	Clone        func(S) (S, error)
	CloneFailure func(program string, cause error) error
	Execute      func(S, prewarm.Tool, string) (StagedRead, error)
	ProjectError func(error) string
}

func (r *StagedReader[S]) SafeError(err error) string {
	if r == nil || r.ProjectError == nil {
		return "预执行服务不可用"
	}
	return r.ProjectError(err)
}

func (r *StagedReader[S]) Read(item prewarm.Tool, id string) (Attempt, error) {
	if r == nil || r.Clone == nil || r.Execute == nil || r.ProjectError == nil {
		return nil, ErrUnavailable
	}
	next, err := r.Clone(r.Current)
	if err != nil {
		return &stagedAttempt[S]{read: StagedRead{Failure: func(program string) error {
			if r.CloneFailure != nil {
				return r.CloneFailure(program, err)
			}
			return err
		}}}, err
	}
	read, err := r.Execute(next, item, id)
	return &stagedAttempt[S]{reader: r, next: next, read: read}, err
}

type stagedAttempt[S any] struct {
	reader *StagedReader[S]
	next   S
	read   StagedRead
}

func (a *stagedAttempt[S]) Result() (json.RawMessage, error) {
	if a.read.Result == nil {
		return nil, ErrUnavailable
	}
	return a.read.Result()
}

func (a *stagedAttempt[S]) Failure(program string) error {
	if a.read.Failure == nil {
		return nil
	}
	return a.read.Failure(program)
}

func (a *stagedAttempt[S]) Commit() { a.reader.Current = a.next }
