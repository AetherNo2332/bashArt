// axis: drama.versions | root: Impact

// Package versions owns the Drama dependency rule: a change affects the
// earliest production stage it feeds, older cuts are kept and marked stale,
// and shots with an in-flight job cannot be overwritten. It also builds the
// canonical version fingerprint a confirmation binds to.
package versions

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"bashart/backend/modules/drama/api"
)

// Change kinds accepted by ImpactOf.
const (
	ChangeScript          = "script"
	ChangeParagraphScript = "paragraph_script"
	ChangeCharacter       = "character"
	ChangeStyling         = "styling"
	ChangeStoryboard      = "storyboard"
	ChangePrompt          = "prompt"
	ChangeReference       = "reference"
)

// Impact describes what a change invalidates.
type Impact struct {
	EarliestStage string
	CutsStale     bool
	ShotScoped    bool
}

// ImpactOf maps one changed artifact to the earliest affected production stage.
// Script, paragraph script and character changes rewind to script; styling,
// storyboard, prompt and reference changes rewind to prompt. Every impact marks
// existing cuts stale but never deletes them.
func ImpactOf(change string) (Impact, error) {
	switch change {
	case ChangeScript, ChangeParagraphScript, ChangeCharacter:
		return Impact{EarliestStage: api.StageScript, CutsStale: true}, nil
	case ChangeStyling:
		return Impact{EarliestStage: api.StagePrompt, CutsStale: true}, nil
	case ChangeStoryboard:
		return Impact{EarliestStage: api.StagePrompt, CutsStale: true}, nil
	case ChangePrompt, ChangeReference:
		return Impact{EarliestStage: api.StagePrompt, CutsStale: true, ShotScoped: true}, nil
	default:
		return Impact{}, fmt.Errorf("%w: unknown change %q", api.ErrInvalid, change)
	}
}

// Hash returns the canonical content hash stored with every version.
func Hash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// Fingerprint is the canonical confirmation fingerprint of the current version
// set: script hash, paragraph-script hashes, storyboard hash and the prompt
// hashes of every shot. ID->hash maps are sorted so the result is stable.
func Fingerprint(scriptHash string, paragraphHashes map[string]string, storyboardHash string, promptHashes map[string]string) string {
	h := sha256.New()
	h.Write([]byte("drama-confirm/v1\n"))
	h.Write([]byte("script:" + scriptHash + "\n"))
	for _, id := range sortedKeys(paragraphHashes) {
		h.Write([]byte("paragraph:" + id + "=" + paragraphHashes[id] + "\n"))
	}
	h.Write([]byte("storyboard:" + storyboardHash + "\n"))
	for _, id := range sortedKeys(promptHashes) {
		h.Write([]byte("prompt:" + id + "=" + promptHashes[id] + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// AnyInFlight reports whether any job of the shot is dispatching or running;
// such a shot cannot be overwritten by a newer version.
func AnyInFlight(jobs []api.Job, shotID string) bool {
	for _, j := range jobs {
		if j.ShotID != shotID {
			continue
		}
		if j.State == api.JobDispatching || j.State == api.JobRunning {
			return true
		}
	}
	return false
}

// ContainsStage reports whether stage is one of the production stages; it is
// kept here so the dependency package can validate an impact without a cycle.
func ContainsStage(stage string) bool {
	switch stage {
	case api.StageScript, api.StagePrompt, api.StageConfirm, api.StageVideo, api.StageRender, api.StageDone:
		return true
	}
	return false
}

// TrimStage normalizes a stage name supplied over a wire boundary.
func TrimStage(stage string) string { return strings.TrimSpace(stage) }
