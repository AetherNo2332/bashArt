// axis: none

// Package api is the only public surface of capability/assets: the storage and
// media capability of bashArt. It owns object ingest (direct, server-side and
// chunked), signed read URLs, deletion arbitration, the OSS-offload outbox,
// media probing and the asset catalog. Storage quota accounting (grant ledger,
// admission, reservation and used-counter lifecycle) lives in the
// storagequota capability; assets consumes it through the injected StorageQuota
// port. The port's own DTOs mirror the storagequota contract field-by-field;
// assembly maps between them and forwards to the concrete capability (thin
// forward, no second quota rule).
//
// The contract is deliberately made of narrow ports (one capability each) plus
// plain value types. Multi-instance state is never a field of an implementation:
// every mutable fact lives behind a port that the composition root injects.
//
// This file is the orientation of the package: every capability axis lives in
// its own file, and each file answers "which axis do I own":
//
//	resourcemanager.go  resource lifecycle axis: reserve, ingest, delete, trash, restore, scope binding and signed read URL
//	resourcereader.go   stored-bytes read axis
//	usagescope.go       quota net-caliber exclusion axis
//	quota.go            injected storage-quota port vocabulary axis
//	resource.go         resource row axis
//	resourcescope.go    resource ownership-scope axis
//	deletion.go         delete / trash / restore arbitration axis
//	catalog.go          asset catalog axis: assets, folders, versions and representations
//	mediaprobe.go       media probe axis
//	adminresources.go   administrative storage-management read axis
//	offload.go          OSS-offload outbox axis
//	deletionoutbox.go   deletion outbox axis
//	migration.go        storage migration axis
//	location.go         placement snapshot axis
//	locationbackend.go  resolved placement backend axis
//	useross.go          user OSS settings axis
//	route.go            write routing axis
package api
