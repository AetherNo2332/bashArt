package pi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

func textDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
func nativeToolPairs(messages []map[string]any) error {
	return cloudAgentNativeCompactionToolPairs(messages)
}

func PrepareNativeCompaction(raw json.RawMessage, tokens int, sourceRaw json.RawMessage, branch []CompactionEntry) (*NativeCompaction, error) {
	var source cloudAgentPiCompactionSource
	if err := json.Unmarshal(sourceRaw, &source); err != nil {
		return nil, err
	}
	prep, err := DecodePreparationMetadata(raw, tokens)
	if err != nil {
		return nil, err
	}
	index, err := cloudAgentNativeCompactionKeptIndex(prep, &source, branch)
	if err != nil {
		return nil, err
	}
	previous := ""
	for _, entry := range branch {
		if entry.Type == "compaction" {
			previous = entry.Summary
		}
	}
	if prep.PreviousSummary != previous {
		return nil, fmt.Errorf("%w: Pi 原生压缩旧摘要与活动分支不一致", ErrPreparationInvalid)
	}
	start := 0
	if previous != "" {
		start = 2
	} // Go projects the previous checkpoint as user + acknowledgement.
	if index < start {
		return nil, fmt.Errorf("%w: Pi 压缩不能重新切入旧检查点", ErrPreparationInvalid)
	}
	historyEnd, err := cloudAgentNativeCompactionHistoryEnd(prep, &source, index, start)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPreparationInvalid, err)
	}
	if prep.MessagesToSummarizeCount != historyEnd-start || prep.TurnPrefixMessagesCount != index-historyEnd {
		return nil, fmt.Errorf("%w: Pi 压缩边界条数与持久会话不一致", ErrPreparationInvalid)
	}
	if err := nativeToolPairs(source.Messages[index:]); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPreparationInvalid, err)
	}
	messages, err := cloudAgentNativeCompactionPiMessages(&source, branch, start, historyEnd)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPreparationInvalid, err)
	}
	prefix, err := cloudAgentNativeCompactionPiMessages(&source, branch, historyEnd, index)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPreparationInvalid, err)
	}
	source.FirstKeptEntryID, source.FirstKeptIndex = prep.FirstKeptEntryID, index
	expanded := NativePreparation{
		ProtocolVersion: prep.ProtocolVersion, FirstKeptEntryID: prep.FirstKeptEntryID, TokensBefore: prep.TokensBefore,
		IsSplitTurn: prep.IsSplitTurn, Messages: messages, Prefix: prefix, PreviousSummary: prep.PreviousSummary,
		FileOps: prep.FileOps, Settings: NativePreparationSettings{Enabled: true, ReserveTokens: 1, KeepRecentTokens: 1},
	}
	expandedRaw, err := json.Marshal(expanded)
	if err != nil {
		return nil, err
	}
	return &NativeCompaction{
		Preparation: expandedRaw, PreparationDigest: textDigest(string(expandedRaw)), Calls: map[string]NativeCall{},
	}, nil
}
