package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
)

type allowance struct {
	ID    string `json:"id"`
	Count int    `json:"count"`
}

func snapshot(points []touchpoint) []allowance {
	counts := make(map[string]int)
	for _, point := range points {
		if point.Capability == ingestCapability {
			counts[point.id()]++
		}
	}
	entries := make([]allowance, 0, len(counts))
	for id, count := range counts {
		entries = append(entries, allowance{ID: id, Count: count})
	}
	slices.SortFunc(entries, func(a, b allowance) int {
		return strings.Compare(a.ID, b.ID)
	})
	return entries
}

func loadBaseline(path string) (map[string]int, error) {
	counts := make(map[string]int)
	if path == "" {
		return counts, nil
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []allowance
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, err
	}
	if entries == nil {
		return nil, fmt.Errorf("expected a media.ingest baseline array")
	}
	for _, entry := range entries {
		file, rest, found := strings.Cut(entry.ID, ":")
		capability, symbol, separated := strings.Cut(rest, ":")
		if !found || !separated || !strings.HasPrefix(file, "backend/") || !strings.HasSuffix(file, ".go") ||
			capability != ingestCapability || backendSymbols[symbol] != ingestCapability || entry.Count <= 0 || counts[entry.ID] != 0 {
			return nil, fmt.Errorf("invalid or duplicate baseline entry %q", entry.ID)
		}
		counts[entry.ID] = entry.Count
	}
	return counts, nil
}

func markBaseline(points []touchpoint, baseline map[string]int) {
	seen := make(map[string]int)
	for i := range points {
		id := points[i].id()
		seen[id]++
		points[i].InBaseline = seen[id] <= baseline[id]
	}
}
