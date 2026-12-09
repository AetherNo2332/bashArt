package architecture

// Extra S1 checks cover legacy helpers outside the original four S0 symbols.
// A ceiling is specific to its declaration and symbol, including the old
// storage aliases. A neighboring function cannot reuse the allowance.
var scopedMediaCeilings = map[string]int{
	// These protocol adapters hand transient references or inline bytes to ingestion.
	// Step 11: the four legacy image touchpoints move intact to the existing
	// generation host, with the same declaration names, symbols and ceilings.
	"backend/internal/protocol/manifest_adapter.go:media.url-rewrite:mediaReferencesFromManifestValue:dataUrl":                          1,
	"backend/internal/protocol/result_rules.go:media.url-rewrite:MediaResultOutput:dataUrl":                                             1,
	"backend/internal/app/generation_engine.go:media.ingest:generationHost.DownloadExternal:getProviderExternalBinary":                  1,
	"backend/internal/app/provider_http_client.go:media.ingest:getProviderExternalBinary:getProviderExternalBinary":                     1,
	"backend/internal/app/provider_http_client.go:media.ingest:sameProviderOrigin:SameProviderOrigin":                                   1,
	"backend/internal/app/generation_engine.go:media.ingest:downloadLegacyImage:downloadLegacyImage":                                    1,
	"backend/internal/app/generation_engine.go:media.ingest:downloadLegacyImage:downloadTaskMedia":                                      1,
	"backend/internal/app/generation_engine.go:media.ingest:downloadLegacyImage:getProviderExternalBinary":                              1,
	"backend/internal/app/generation_engine.go:media.ingest:finishLegacyImageResult:downloadLegacyImage":                                1,
	"backend/internal/app/provider_video.go:media.ingest:runVideoTaskWithPolicy:getProviderExternalBinary":                              1,
	"backend/internal/app/resource_generated.go:media.ingest:Service.persistGeneratedMediaResult:persistGeneratedMediaResultMode":       1,
	"backend/internal/app/resource_generated.go:media.ingest:Service.persistLegacyGeneratedMediaResult:persistGeneratedMediaResultMode": 1,
	"backend/internal/app/resource_generated.go:media.ingest:Service.persistGeneratedMediaResultMode:persistGeneratedMediaValueMode":    1,
	"backend/internal/app/resource_generated.go:media.ingest:Service.persistGeneratedMediaValue:persistGeneratedMediaValueMode":         1,
	"backend/internal/app/resource_generated.go:media.ingest:Service.persistGeneratedMediaValueMode:persistGeneratedMediaValueMode":     2,
	"backend/internal/app/storage_migration.go:media.ingest:Service.MigrateLegacyStorage:persistLegacyGeneratedMediaResult":             4,
	"backend/internal/app/task_media_assets.go:media.ingest:Service.planBrowserTaskMedia:SameProviderOrigin":                            1,
	"backend/internal/app/task_media_download_checkpoint.go:media.ingest:Service.ensureTaskMediaDownload:downloadTaskMedia":             1,
	"backend/internal/app/task_media_recovery.go:media.ingest:Service.materializeTaskMedia:ensureTaskMediaDownload":                     1,

	"backend/internal/app/resource.go:media.deliver:Service.verifyPublicResourceSignature:signPublicResource":        1,
	"backend/internal/app/resource_access.go:media.deliver:Service.resolveResourceAccess:ResolveAccess":              1,
	"backend/internal/app/resource_access.go:media.deliver:Service.resolveResourceAccess:signedResourceAccessURL":    1,
	"backend/internal/app/resource_access.go:media.deliver:Service.signedResourceAccessURL:sessionResourceAccessURL": 1,
	"backend/internal/app/resource_access.go:media.deliver:Service.signedResourceAccessURL:signPublicResource":       1,
	"backend/internal/app/resource_access.go:media.deliver:Service.signedResourceAccessURL:signature":                1,
	"backend/internal/app/resource_access.go:media.deliver:Service.sessionResourceAccessURL:signPublicResource":      1,
	"backend/internal/app/resource_access.go:media.deliver:Service.sessionResourceAccessURL:signature":               1,
	"backend/internal/handler/resource_delivery.go:media.deliver:serveResourceDelivery:DeliveryCDN":                  1,
	"backend/internal/handler/resource_delivery.go:media.deliver:serveResourceDelivery:DeliveryOrigin":               1,

	"backend/internal/app/storage_adapters.go:media.deliver:var.signedOSSObjectURL:SignedOSSObjectURL":             1,
	"backend/internal/app/storage_adapters.go:media.deliver:var.signedOSSObjectURL:signedOSSObjectURL":             1,
	"backend/internal/app/storage_adapters.go:media.deliver:var.signedOriginObjectURL:SignedOriginObjectURL":       1,
	"backend/internal/app/storage_adapters.go:media.deliver:var.signedOriginObjectURL:signedOriginObjectURL":       1,
	"backend/internal/app/storage_adapters.go:media.deliver:var.signedAliyunOSSObjectURL:SignedAliyunOSSObjectURL": 1,
	"backend/internal/app/storage_adapters.go:media.deliver:var.signedAliyunOSSObjectURL:signedAliyunOSSObjectURL": 1,
	"backend/internal/app/storage_adapters.go:media.deliver:var.signedCOSObjectURL:SignedCOSObjectURL":             1,
	"backend/internal/app/storage_adapters.go:media.deliver:var.signedCOSObjectURL:signedCOSObjectURL":             1,
	"backend/internal/app/storage_adapters.go:media.deliver:var.signedQiniuObjectURL:SignedQiniuObjectURL":         1,
	"backend/internal/app/storage_adapters.go:media.deliver:var.signedQiniuObjectURL:signedQiniuObjectURL":         1,
	"backend/internal/app/storage_adapters.go:media.deliver:var.signedQiniuS3ObjectURL:SignedQiniuS3ObjectURL":     1,
	"backend/internal/app/storage_adapters.go:media.deliver:var.signedQiniuS3ObjectURL:signedQiniuS3ObjectURL":     1,
	"backend/internal/app/storage_adapters.go:media.deliver:var.ossCDNObjectURL:OssCDNObjectURL":                   1,
	"backend/internal/app/storage_adapters.go:media.deliver:var.ossCDNObjectURL:ossCDNObjectURL":                   1,
	"backend/internal/app/storage_adapters.go:media.deliver:var.signedS3ObjectURL:SignedS3ObjectURL":               1,
	"backend/internal/app/storage_adapters.go:media.deliver:var.signedS3ObjectURL:signedS3ObjectURL":               1,

	"backend/internal/app/analytics_api_logs.go:media.url-rewrite:taskRefs:previewUrl":                     1,
	"backend/internal/app/ecommerce_agent_provider.go:media.url-rewrite:Service.ecommerceChatJSON:dataUrl": 1,
	"backend/internal/ark/library.go:media.url-rewrite:Service.createArkLibraryAsset:dataUrl":              1,
}
