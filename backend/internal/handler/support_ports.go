package handler

import (
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"net/http"
	"yingce/backend/internal/observability"
	"yingce/backend/internal/shortplay"
)

func shortplayRoute(identity CurrentUserReader, domain ShortplayPort, limit int64, fn func(*gin.Context, string) (any, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		if productSupportPortMissing(identity) || productSupportPortMissing(domain) {
			failService(c, errors.New("shortplay: routes are not configured"))
			return
		}
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		if limit > 0 {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		}
		result, err := fn(c, user.ID)
		if err != nil {
			failService(c, shortplay.HTTPError(err))
			return
		}
		ok(c, result)
	}
}

type ShortplayPort interface {
	CreateShortplay(string, shortplay.CreateShortplayRequest) (shortplay.ShortplaySummary, error)
	ListShortplays(string) ([]shortplay.ShortplayListItem, error)
	ShortplayDetail(string, string) (shortplay.ShortplayDetail, error)
	ShortplayAssets(string, string) ([]shortplay.AssetSummary, error)
	UpsertShortplayAsset(string, string, shortplay.UpsertAssetRequest) (shortplay.AssetSummary, error)
	EnsureShortplayEpisodeCanvas(string, string, string) (shortplay.EnsureCanvasResult, error)
	ShortplayByCanvas(string, string) (shortplay.CanvasBinding, bool, error)
	QueueShortplayExtract(string, string) (shortplay.ExtractQueueResult, error)
	QueueShortplayAssetImages(string, string, shortplay.QueueAssetImagesRequest) (shortplay.ImageQueueResult, error)
	QueueShortplayAssetAudio(string, string, shortplay.QueueAssetAudioRequest) (shortplay.AudioQueueResult, error)
	PlaceShortplayAssetCards(string, string, string, shortplay.PlaceAssetRequest) (shortplay.PlaceAssetResult, error)
	AdoptShortplayAsset(string, string, shortplay.AdoptAssetRequest) (shortplay.AdoptAssetResult, error)
	ApplyShortplayAssetImageFromCanvas(string, string, int, string) (shortplay.AssetSummary, bool, error)
	UpdateShortplaySettings(string, string, json.RawMessage) (shortplay.SettingsUpdateResult, error)
}
type DiagnosticPort interface {
	PreviewDiagnosticBundle(string, observability.DiagnosticExportRequest) (*observability.DiagnosticPreview, error)
	ExportDiagnosticBundle(string, observability.DiagnosticExportRequest) (*observability.DiagnosticBundle, error)
}
