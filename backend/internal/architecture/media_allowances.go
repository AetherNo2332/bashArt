package architecture

// Extra S1 checks cover legacy helpers outside the original four S0 symbols.
// A ceiling is specific to its declaration and symbol, including the old
// storage aliases. A neighboring function cannot reuse the allowance.
var scopedMediaCeilings = map[string]int{
	// These protocol adapters hand transient references or inline bytes to ingestion.
	// Step 11: the four legacy image touchpoints move intact to the existing
	// generation host, with the same declaration names, symbols and ceilings.
	"backend/internal/protocol/manifest_adapter.go:media.url-rewrite:mediaReferencesFromManifestValue:dataUrl":              1,
	"backend/internal/protocol/result_rules.go:media.url-rewrite:MediaResultOutput:dataUrl":                                 1,
	"backend/internal/app/generation_engine.go:media.ingest:generationHost.DownloadExternal:getProviderExternalBinary":      1,
	"backend/internal/app/provider_http_client.go:media.ingest:getProviderExternalBinary:getProviderExternalBinary":         1,
	"backend/internal/app/provider_http_client.go:media.ingest:sameProviderOrigin:SameProviderOrigin":                       1,
	"backend/internal/app/generation_engine.go:media.ingest:downloadLegacyImage:downloadLegacyImage":                        1,
	"backend/internal/app/generation_engine.go:media.ingest:downloadLegacyImage:downloadTaskMedia":                          1,
	"backend/internal/app/generation_engine.go:media.ingest:downloadLegacyImage:getProviderExternalBinary":                  1,
	"backend/internal/app/generation_engine.go:media.ingest:finishLegacyImageResult:downloadLegacyImage":                    1,
	"backend/internal/app/provider_video.go:media.ingest:runVideoTaskWithPolicy:getProviderExternalBinary":                  1,
	"backend/internal/app/task_media_assets.go:media.ingest:Service.planBrowserTaskMedia:SameProviderOrigin":                1,
	"backend/internal/app/task_media_download_checkpoint.go:media.ingest:Service.ensureTaskMediaDownload:downloadTaskMedia": 1,
	"backend/internal/app/task_media_recovery.go:media.ingest:Service.materializeTaskMedia:ensureTaskMediaDownload":         1,

	"backend/internal/handler/resource_delivery.go:media.deliver:serveResourceDelivery:DeliveryCDN":    1,
	"backend/internal/handler/resource_delivery.go:media.deliver:serveResourceDelivery:DeliveryOrigin": 1,

	"backend/internal/app/analytics_api_logs.go:media.url-rewrite:taskRefs:previewUrl":        1,
	"backend/internal/ark/library.go:media.url-rewrite:Service.createArkLibraryAsset:dataUrl": 1,
}
