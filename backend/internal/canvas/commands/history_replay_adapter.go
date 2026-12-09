package commands

import (
	"encoding/json"

	"yingce/backend/internal/canvas/snapshots"
)

// ReplaySnapshotBaseline assembles an explicit history baseline from field rows
// and replays action events on top of it. It is the read-side counterpart of
// snapshots.EncodeCanvasSnapshotBaseline and never writes to the database.
//
// Historical control keys (revision/entityVersions) describe the baseline
// revision, not the revision of events replayed after it. They are withheld
// during replay to avoid a false CAS conflict and restored on the result so the
// HTTP response keeps the same document shape as the legacy payload copy.
func ReplaySnapshotBaseline(baseline snapshots.CanvasSnapshotBaseline, events []ActionEvent) (json.RawMessage, error) {
	doc, err := ProjectFromAssembly(baseline.Entities, baseline.Fields, nil)
	if err != nil {
		return nil, err
	}
	revision, hasRevision := doc["revision"]
	versions, hasVersions := doc["entityVersions"]
	delete(doc, "revision")
	delete(doc, "entityVersions")
	if doc, err = ProjectHistory(doc, events); err != nil {
		return nil, err
	}
	if hasRevision {
		doc["revision"] = revision
	}
	if hasVersions {
		doc["entityVersions"] = versions
	}
	return json.Marshal(doc)
}
