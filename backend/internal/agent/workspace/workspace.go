// Package workspace owns the Agent workspace document and account-scoped
// preference rules: size/encoding limits, content hashing, the contract prompt
// and scope identity. Persistence stays in the app adapter.
package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

const (
	// MaxDocumentBytes is the maximum size of one Agents.md document.
	MaxDocumentBytes = 64 << 10
	// MaxOwnerRunes and MaxScopeIDRunes bound scope identity values.
	MaxOwnerRunes     = 80
	MaxScopeIDRunes   = 80
	MaxScopeTypeRunes = 40
)

var (
	// ErrInvalidDocument rejects non-UTF-8, oversized or negative-revision docs.
	ErrInvalidDocument = errors.New("invalid agent workspace document")
	// ErrIncompleteScope rejects workspace/memory scopes without owner, type or ID.
	ErrIncompleteScope = errors.New("agent scope is incomplete")
)

// Scope is the durable ownership of a workspace or scope-memory record.
type Scope struct {
	OwnerID      string
	BusinessType string
	BusinessID   string
}

// Validate fails closed on any empty identity component.
func (scope Scope) Validate() error {
	if strings.TrimSpace(scope.OwnerID) == "" || strings.TrimSpace(scope.BusinessType) == "" || strings.TrimSpace(scope.BusinessID) == "" ||
		len(scope.OwnerID) > MaxOwnerRunes || len(scope.BusinessType) > MaxScopeTypeRunes || len(scope.BusinessID) > MaxScopeIDRunes {
		return ErrIncompleteScope
	}
	return nil
}

// ValidateDocument checks the workspace update before any repository write.
func ValidateDocument(revision int64, document string) error {
	if revision < 0 || !utf8.ValidString(document) || len(document) > MaxDocumentBytes {
		return ErrInvalidDocument
	}
	return nil
}

// DocumentHash is the stable hexadecimal SHA-256 of a workspace document.
func DocumentHash(document string) string {
	sum := sha256.Sum256([]byte(document))
	return hex.EncodeToString(sum[:])
}

// Prompt renders the workspace guidance block. Empty documents produce no
// prompt. The document is JSON-encoded so its headings stay inside the block.
func Prompt(document string) string {
	if strings.TrimSpace(document) == "" {
		return ""
	}
	encoded, _ := json.Marshal(document)
	return "\n\n当前画布 Workspace 规则（仅用于当前画布；与账户共享输出偏好冲突时优先。正文为以下 JSON 字符串）：\n" + string(encoded) + "\n\n以上为当前画布要求；用户本次明确要求、平台权限、预算、审批和工具合同始终优先。\n"
}
