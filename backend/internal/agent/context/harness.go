package context

import (
	"strings"
	"yingce/backend/internal/agent/promptcontract"
)

// WorkspaceSegmentMarker matches the headings appended by the Node harness.
const WorkspaceSegmentMarker = "\n\n## Workspace "

type HarnessPart = promptcontract.HarnessPart

type HarnessSegment struct {
	Key   string
	Label string
	Text  string
}

// HarnessSegments reports only blocks present in this exact system envelope.
func HarnessSegments(parts []HarnessPart, system string) []HarnessSegment {
	var segments []HarnessSegment
	for _, entry := range parts {
		if strings.TrimSpace(entry.Name) == "" || strings.TrimSpace(entry.Text) == "" {
			continue
		}
		block := WorkspaceSegmentMarker + entry.Name + "\n" + entry.Text
		if !strings.Contains(system, block) {
			continue
		}
		segments = append(segments, HarnessSegment{
			Key: "workspace:" + entry.Name, Label: "Workspace " + entry.Name, Text: block,
		})
	}
	return segments
}
