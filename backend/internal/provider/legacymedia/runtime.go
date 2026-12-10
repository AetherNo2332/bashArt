// Package legacymedia implements legacy provider wire protocols through injected effects.
package legacymedia

import (
	"context"
	"io"
	"net/http"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
)

// Runtime keeps provider protocol rules independent of application state and storage.
type Runtime struct {
	PostJSON                 func(context.Context, generation.Config, string, any, any) error
	GetJSON                  func(context.Context, generation.Config, string, any) error
	PostBinary               func(context.Context, generation.Config, string, any) ([]byte, string, error)
	GetBinary                func(context.Context, generation.Config, string) ([]byte, string, error)
	GetExternalBinary        func(context.Context, string) ([]byte, string, error)
	PostGeminiJSON           func(context.Context, generation.Config, string, any, any) error
	PostForm                 func(context.Context, generation.Config, string, string, io.Reader, any) error
	DoJSON                   func(*http.Request, any) error
	GeneratedFileLimit       func(context.Context) (int64, error)
	FormatStorageLimit       func(int64) string
	PollingDeadline          func(context.Context) time.Time
	ResumedProviderRequestID func(context.Context) string
	WithProviderRequestKind  func(context.Context, string) context.Context
	RunDeclarative           func(context.Context, generation.Input) (map[string]any, error)
	RecoverProtocolMedia     func(context.Context, generation.Config, string, []protocol.MediaReference) (map[string]any, bool, error)
	MaxResponseBytes         int64
	FinishImageResult        func(context.Context, generation.Config, []protocol.MediaReference) (map[string]any, error)
	ValidateAudioBinding     func(generation.Input) error
}
