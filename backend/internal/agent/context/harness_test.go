package context

import (
	"strings"
	"testing"
)

func TestHarnessSegmentsRecordOnlyAssembledFiles(t *testing.T) {
	body := strings.Repeat("策略正文\n", 200)
	workspace := WorkspaceSegmentMarker + "SYSTEM_POLICY.md\n" + body
	system := "策略正文" + workspace
	parts := []HarnessPart{
		{Name: "SYSTEM_POLICY.md", Text: body},
		{Name: "AGENTS.md", Text: "未出现在提示里的约定"},
		{Name: " ", Text: "空名称"},
		{Name: "EMPTY.md", Text: " "},
	}
	segments := HarnessSegments(parts, system)
	if len(segments) != 1 {
		t.Fatalf("只登记已装配的文件：%+v", segments)
	}
	segment := segments[0]
	if segment.Key != "workspace:SYSTEM_POLICY.md" || segment.Label != "Workspace SYSTEM_POLICY.md" || segment.Text != workspace {
		t.Fatalf("工作区分段不对：%+v", segment)
	}
	if got := HarnessSegments(parts[1:], system); len(got) != 0 {
		t.Fatalf("未装配的文件不应登记：%+v", got)
	}
}
