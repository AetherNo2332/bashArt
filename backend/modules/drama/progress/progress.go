// axis: drama.progress | root: ConfirmCheck

// Package progress owns the persistent Drama progress state machine: the
// ordered episode stages (script -> prompt -> confirm -> video -> render ->
// done), the three production modes and the version-bound confirmation gate.
package progress

import (
	"fmt"
	"strings"

	"bashart/backend/modules/drama/api"
)

// Stages returns the ordered production stages.
func Stages() []string {
	return []string{api.StageScript, api.StagePrompt, api.StageConfirm, api.StageVideo, api.StageRender, api.StageDone}
}

// Rank returns the stage position, or -1 for an unknown stage.
func Rank(stage string) int {
	for i, s := range Stages() {
		if s == stage {
			return i
		}
	}
	return -1
}

// Valid reports whether stage is a declared production stage.
func Valid(stage string) bool { return Rank(stage) >= 0 }

// Next returns the stage after stage. done has no next stage.
func Next(stage string) (string, bool) {
	r := Rank(stage)
	if r < 0 || r+1 >= len(Stages()) {
		return "", false
	}
	return Stages()[r+1], true
}

// ValidateTransition allows a no-op or exactly one forward step. Backward moves
// are not generic transitions: they happen only through dependency
// invalidation or restart.
func ValidateTransition(from, to string) error {
	if !Valid(from) || !Valid(to) {
		return fmt.Errorf("%w: unknown stage %q -> %q", api.ErrInvalidTransition, from, to)
	}
	if from == to {
		return nil
	}
	if Rank(to) != Rank(from)+1 {
		return fmt.Errorf("%w: %s -> %s", api.ErrInvalidTransition, from, to)
	}
	return nil
}

// RestartStage returns the stage a restart resumes from. A finished episode
// restarts from script (older cuts stay, marked stale by the caller); a failed
// in-progress episode resumes from its current stage.
func RestartStage(stage string) (string, error) {
	if !Valid(stage) {
		return "", fmt.Errorf("%w: unknown stage %q", api.ErrInvalid, stage)
	}
	if stage == api.StageDone {
		return api.StageScript, nil
	}
	return stage, nil
}

// NormalizeMode validates and defaults the production mode. The default is
// per-episode confirmation, the safest mode.
func NormalizeMode(mode string) (string, error) {
	mode = strings.TrimSpace(mode)
	if mode == "" {
		return api.ModeEpisodeConfirm, nil
	}
	switch mode {
	case api.ModeSampleConfirm, api.ModeEpisodeConfirm, api.ModeAuto:
		return mode, nil
	}
	return "", fmt.Errorf("%w: unknown mode %q", api.ErrInvalid, mode)
}

// ConfirmationScope reports which confirmation, if any, the mode requires for
// an episode. In sample mode only episode 1 needs the sample confirmation; all
// later episodes are gated by that sample. In episode mode every episode needs
// its own confirmation. Auto mode needs none.
func ConfirmationScope(mode string, episodeIndex int) (scope string, required bool, err error) {
	if episodeIndex < 1 {
		return "", false, fmt.Errorf("%w: episode index must be >= 1", api.ErrInvalid)
	}
	switch mode {
	case api.ModeAuto:
		return "", false, nil
	case api.ModeEpisodeConfirm:
		return api.ScopeEpisode, true, nil
	case api.ModeSampleConfirm:
		if episodeIndex == 1 {
			return api.ScopeSample, true, nil
		}
		return "", false, nil
	}
	return "", false, fmt.Errorf("%w: unknown mode %q", api.ErrInvalid, mode)
}

// ConfirmCheck is the state the video gate evaluates. CurrentFingerprint is
// computed from the current versions; ConfirmedFingerprint is the fingerprint
// stored with the episode's latest confirmation. SampleConfirmed/SampleStale
// describe episode 1 when the current episode is not the sample episode.
type ConfirmCheck struct {
	Mode                 string
	EpisodeIndex         int
	CurrentFingerprint   string
	HasConfirmation      bool
	ConfirmedFingerprint string
	SampleConfirmed      bool
	SampleStale          bool
}

// VideoGate decides whether a video job of the episode may be dispatched.
func VideoGate(c ConfirmCheck) error {
	if c.EpisodeIndex < 1 {
		return fmt.Errorf("%w: episode index must be >= 1", api.ErrInvalid)
	}
	switch c.Mode {
	case api.ModeAuto:
		return nil
	case api.ModeEpisodeConfirm:
		return episodeConfirmation(c)
	case api.ModeSampleConfirm:
		if c.EpisodeIndex == 1 {
			return episodeConfirmation(c)
		}
		if c.SampleStale {
			return fmt.Errorf("%w: the sample episode changed after confirmation", api.ErrConfirmationStale)
		}
		if !c.SampleConfirmed {
			return fmt.Errorf("%w: the sample episode has not been confirmed", api.ErrConfirmationRequired)
		}
		return nil
	}
	return fmt.Errorf("%w: unknown mode %q", api.ErrInvalid, c.Mode)
}

func episodeConfirmation(c ConfirmCheck) error {
	if !c.HasConfirmation {
		return fmt.Errorf("%w: episode %d", api.ErrConfirmationRequired, c.EpisodeIndex)
	}
	if c.ConfirmedFingerprint == "" || c.ConfirmedFingerprint != c.CurrentFingerprint {
		return fmt.Errorf("%w: episode %d", api.ErrConfirmationStale, c.EpisodeIndex)
	}
	return nil
}
