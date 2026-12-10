package pi

import (
	"encoding/json"
	"sort"
	"strings"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/kernel"
)

type NativeCompaction struct {
	Preparation       json.RawMessage          `json:"-"`
	PreparationDigest string                   `json:"preparationDigest"`
	MaxTokens         int                      `json:"maxTokens"`
	ActiveCall        string                   `json:"activeCall,omitempty"`
	Calls             map[string]NativeCall    `json:"calls"`
	Checkpoint        *agentcontext.Checkpoint `json:"checkpoint,omitempty"`
	Mode              string                   `json:"mode,omitempty"`
	Reason            string                   `json:"reason,omitempty"`
	Usage             json.RawMessage          `json:"usage,omitempty"`
}

type NativeCall struct {
	Fingerprint string `json:"fingerprint"`
	TaskID      string `json:"taskId,omitempty"`
}

type NativePreparation struct {
	ProtocolVersion  string                    `json:"protocolVersion"`
	FirstKeptEntryID string                    `json:"firstKeptEntryId"`
	TokensBefore     int                       `json:"tokensBefore"`
	IsSplitTurn      bool                      `json:"isSplitTurn"`
	Messages         []json.RawMessage         `json:"messagesToSummarize"`
	Prefix           []json.RawMessage         `json:"turnPrefixMessages"`
	PreviousSummary  string                    `json:"previousSummary"`
	FileOps          PreparationFileOps        `json:"fileOps"`
	Settings         NativePreparationSettings `json:"settings"`
}

type NativePreparationSettings struct {
	Enabled          bool `json:"enabled"`
	ReserveTokens    int  `json:"reserveTokens"`
	KeepRecentTokens int  `json:"keepRecentTokens"`
}

type NativeModelRequest struct {
	CallID       string `json:"callId"`
	SystemPrompt string `json:"systemPrompt"`
	Prompt       string `json:"prompt"`
	MaxTokens    int    `json:"maxTokens"`
}

type NativeModelView struct {
	Status string          `json:"status"`
	TaskID string          `json:"taskId"`
	Result json.RawMessage `json:"result,omitempty"`
}

type NativeComplete struct {
	Summary  string          `json:"summary"`
	Fallback bool            `json:"fallback"`
	Usage    json.RawMessage `json:"usage,omitempty"`
}

func NativeCallIDs(prep NativePreparation) []string {
	if prep.IsSplitTurn && len(prep.Prefix) > 0 {
		if len(prep.Messages) > 0 {
			return []string{"history", "turnPrefix"}
		}
		return []string{"turnPrefix"}
	}
	return []string{"history"}
}

func ValidateNativeModelRequest(prep NativePreparation, native *NativeCompaction, input NativeModelRequest) error {
	if native == nil {
		return ErrOwnerUnavailable
	}
	allowed := false
	for _, id := range NativeCallIDs(prep) {
		if id == input.CallID {
			allowed = true
		}
	}
	if !allowed || input.MaxTokens < 1 || input.MaxTokens > native.MaxTokens || len(input.SystemPrompt) == 0 || len(input.SystemPrompt) > 16<<10 || len(input.Prompt) == 0 || len(input.Prompt) > 1<<20 {
		return kernel.BadAuthRequest("Pi 摘要子调用参数无效")
	}
	return nil
}

// piEnqueueNativeCompactionCall records and enqueues a new native summary
// sub-call, and returns the call with the task ID set by the enqueue.

func NativeFileSuffix(prep NativePreparation) string {
	modified := map[string]bool{}
	for _, path := range append(prep.FileOps.Written, prep.FileOps.Edited...) {
		modified[path] = true
	}
	read := map[string]bool{}
	for _, path := range prep.FileOps.Read {
		if !modified[path] {
			read[path] = true
		}
	}
	sections := []string{}
	for _, group := range []struct {
		name  string
		paths map[string]bool
	}{{"read-files", read}, {"modified-files", modified}} {
		paths := []string{}
		for path := range group.paths {
			paths = append(paths, path)
		}
		sort.Strings(paths)
		if len(paths) > 0 {
			sections = append(sections, "<"+group.name+">\n"+strings.Join(paths, "\n")+"\n</"+group.name+">")
		}
	}
	if len(sections) == 0 {
		return ""
	}
	return "\n\n" + strings.Join(sections, "\n\n")
}
