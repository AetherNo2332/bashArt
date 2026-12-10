package architecture

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"path"
	"strings"
)

const (
	mediaIngestRule  = "media.ingest"
	mediaIngestLimit = "media.ingest.baseline_growth"
)

// Seeded from cmd/media-boundary-audit/ingest-baseline.json. The local copy
// keeps Check usable against any source tree and lets S1 retire allowances.
//
//go:embed media_ingest_baseline.json
var mediaIngestBaseline []byte

func isS0IngestSymbol(symbol string) bool {
	switch symbol {
	case "downloadRemoteResource", "persistGeneratedMediaResult", "sameProviderOrigin", "applyProviderAuth":
		return true
	}
	return false
}

func decodeMediaIngestCeilings(body []byte) (map[string]int, error) {
	var rows []struct {
		ID    string `json:"id"`
		Count int    `json:"count"`
	}
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, fmt.Errorf("decode media ingest ceilings: %w", err)
	}
	if rows == nil {
		return nil, fmt.Errorf("expected an array of media ingest ceilings")
	}
	counts := make(map[string]int, len(rows))
	for _, row := range rows {
		file, rest, _ := strings.Cut(row.ID, ":")
		capability, symbol, _ := strings.Cut(rest, ":")
		rel, ok := strings.CutPrefix(file, "backend/")
		if !ok || path.Clean(rel) != rel || strings.ContainsAny(rel, `\*?`) || !InScope(rel) ||
			capability != mediaIngestRule || !isS0IngestSymbol(symbol) || row.Count < 1 || counts[row.ID] != 0 {
			return nil, fmt.Errorf("invalid or duplicate media ingest ceiling %q", row.ID)
		}
		counts[row.ID] = row.Count
	}
	return counts, nil
}

// CompareMediaIngestCeilings rejects additions and increases against a trusted
// S0 or S1 manifest. The caller selects the manifest from the explicit Git base.
func CompareMediaIngestCeilings(previous []byte) ([]Finding, error) {
	old, err := decodeMediaIngestCeilings(previous)
	if err != nil {
		return nil, err
	}
	// The generation host moved intact into its existing engine file. Transfer
	// the trusted allowance without granting an additional touchpoint.
	const previousID = "backend/internal/app/generation_bridge.go:media.ingest:persistGeneratedMediaResult"
	const currentID = "backend/internal/app/generation_engine.go:media.ingest:persistGeneratedMediaResult"
	if count, ok := old[previousID]; ok {
		if _, duplicate := old[currentID]; duplicate {
			return nil, fmt.Errorf("duplicate media ingest allowance for the generation host")
		}
		old[currentID] = count
		delete(old, previousID)
	}
	current, err := decodeMediaIngestCeilings(mediaIngestBaseline)
	if err != nil {
		return nil, err
	}
	return mediaOverCeiling(current, old, mediaIngestLimit, "media ingest ceiling grew against the trusted Git base"), nil
}
