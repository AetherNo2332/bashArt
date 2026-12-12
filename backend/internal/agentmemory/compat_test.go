package agentmemory

import (
	"testing"
	"time"

	agentmemorycore "yingce/backend/internal/agent/memory"
	"yingce/backend/internal/model"
)

func TestCompatConstantsMatchOwningPackage(t *testing.T) {
	if DefaultCapacity != agentmemorycore.DefaultCapacity || EntryMaxRunes != agentmemorycore.EntryMaxRunes ||
		EntriesMax != agentmemorycore.EntriesMax || LessonImportSource != agentmemorycore.LessonImportSource {
		t.Fatal("compat constants drifted from internal/agent/memory")
	}
}

func TestCompatForwardsPureRules(t *testing.T) {
	entries := []model.AgentMemoryEntry{{ID: "n7", Section: model.AgentMemorySectionNotes, Text: "已有"}}
	if NextSeq(3, entries) != 8 {
		t.Fatalf("NextSeq() = %d", NextSeq(3, entries))
	}
	if Hash([]byte("body")) != agentmemorycore.Hash([]byte("body")) {
		t.Fatal("Hash() drifted from internal/agent/memory")
	}
	text, err := ValidateText("  跨会话 偏好 ", "记忆")
	if err != nil || text != "跨会话 偏好" {
		t.Fatalf("ValidateText() = %q, %v", text, err)
	}
	added, next := AppendLessons(entries, 8, []model.AgentLesson{{Situation: "场景", Lesson: "做法"}}, DefaultCapacity, time.Now())
	if len(added) != 1 || added[0].ID != "n8" || next != 9 {
		t.Fatalf("AppendLessons() = %+v next=%d", added, next)
	}
}
