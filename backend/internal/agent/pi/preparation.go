package pi

import (
	"encoding/json"
	"errors"
	"fmt"
)

// PreparationProtocol 是 Pi 原生压缩准备信息的协议版本。
const PreparationProtocol = "canvas-pi-preparation/v1"

var (
	// ErrPreparationInvalid 表示 Pi 原生压缩准备信息不符合协议。
	ErrPreparationInvalid = errors.New("Pi 原生压缩准备信息无效")
	// ErrPreparationTooLarge 表示边界元数据超过 64 KiB。
	ErrPreparationTooLarge = fmt.Errorf("%w：边界元数据超过 64 KiB", ErrPreparationInvalid)
)

// PreparationFileOps 是准备阶段声明的文件操作集合。
type PreparationFileOps struct {
	Read    []string `json:"read"`
	Written []string `json:"written"`
	Edited  []string `json:"edited"`
}

// PreparationMetadata 是 Worker 在原生压缩前提交的边界元数据。
type PreparationMetadata struct {
	ProtocolVersion          string             `json:"protocolVersion"`
	FirstKeptEntryID         string             `json:"firstKeptEntryId"`
	TokensBefore             int                `json:"tokensBefore"`
	IsSplitTurn              bool               `json:"isSplitTurn"`
	MessagesToSummarizeCount int                `json:"messagesToSummarizeCount"`
	TurnPrefixMessagesCount  int                `json:"turnPrefixMessagesCount"`
	PreviousSummary          string             `json:"previousSummary"`
	FileOps                  PreparationFileOps `json:"fileOps"`
}

var preparationFields = map[string]bool{
	"protocolVersion": true, "firstKeptEntryId": true, "tokensBefore": true, "isSplitTurn": true,
	"messagesToSummarizeCount": true, "turnPrefixMessagesCount": true, "previousSummary": true, "fileOps": true,
}

// DecodePreparationMetadata 严格解码并校验准备信息：字段集合必须完全一致，
// 协议版本、切点、token 水位与计数都必须与调用方已知值一致。
func DecodePreparationMetadata(raw json.RawMessage, tokens int) (PreparationMetadata, error) {
	var prep PreparationMetadata
	if len(raw) > 64<<10 {
		return prep, ErrPreparationTooLarge
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return prep, ErrPreparationInvalid
	}
	for field := range fields {
		if !preparationFields[field] {
			return prep, ErrPreparationInvalid
		}
	}
	for field := range preparationFields {
		if _, ok := fields[field]; !ok {
			return prep, ErrPreparationInvalid
		}
	}
	if json.Unmarshal(raw, &prep) != nil || prep.ProtocolVersion != PreparationProtocol ||
		prep.FirstKeptEntryID == "" || prep.TokensBefore != tokens ||
		prep.MessagesToSummarizeCount < 0 || prep.TurnPrefixMessagesCount < 0 {
		return prep, ErrPreparationInvalid
	}
	return prep, nil
}
