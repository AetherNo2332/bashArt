package sessionskill

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	agentskill "yingce/backend/internal/agent/skill"
)

const UsageRunWindow = 200
const UsageTopCards = 5

type Usage struct {
	ScannedRuns int          `json:"scannedRuns"`
	SearchCalls int          `json:"searchCalls"`
	Skills      []UsageEntry `json:"skills"`
}

type UsageEntry struct {
	SkillID      string      `json:"skillId"`
	SkillName    string      `json:"skillName,omitempty"`
	RunsEnabled  int         `json:"runsEnabled"`
	SearchHits   int         `json:"searchHits"`
	ReadCalls    int         `json:"readCalls"`
	ReadFailures int         `json:"readFailures"`
	EntryReads   int         `json:"entryReads"`
	CardReads    int         `json:"cardReads"`
	TopCards     []CardUsage `json:"topCards,omitempty"`
}

type CardUsage struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}

type UsageEvent struct {
	RunID   string          `json:"runId"`
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

type UsageStore interface {
	RecentSkillEvents(userID string, runLimit int) ([]json.RawMessage, error)
}

func ReadUsage(store UsageStore, userID string) (*Usage, error) {
	if nilPort(store) {
		return nil, ErrUnavailable
	}
	records, err := store.RecentSkillEvents(userID, UsageRunWindow)
	if err != nil {
		return nil, err
	}
	events := make([]UsageEvent, 0, len(records))
	for _, record := range records {
		var event UsageEvent
		if err := json.Unmarshal(record, &event); err != nil {
			return nil, fmt.Errorf("decode Agent skill usage receipt: %w", err)
		}
		events = append(events, event)
	}
	return UsageFromEvents(events), nil
}

type usageAccumulator struct {
	usage   Usage
	entries map[string]*UsageEntry
	cards   map[string]map[string]int
	runs    map[string]bool
}

func (a *usageAccumulator) entry(id string) *UsageEntry {
	if entry := a.entries[id]; entry != nil {
		return entry
	}
	entry := &UsageEntry{SkillID: id}
	a.entries[id] = entry
	return entry
}

func UsageFromEvents(events []UsageEvent) *Usage {
	a := usageAccumulator{usage: Usage{Skills: []UsageEntry{}}, entries: map[string]*UsageEntry{}, cards: map[string]map[string]int{}, runs: map[string]bool{}}
	for _, event := range events {
		a.collect(event)
	}
	a.usage.ScannedRuns = len(a.runs)
	for id, entry := range a.entries {
		entry.TopCards = hotCards(a.cards[id])
		a.usage.Skills = append(a.usage.Skills, *entry)
	}
	sort.Slice(a.usage.Skills, func(i, j int) bool {
		left, right := a.usage.Skills[i], a.usage.Skills[j]
		if left.RunsEnabled != right.RunsEnabled {
			return left.RunsEnabled > right.RunsEnabled
		}
		if left.ReadCalls != right.ReadCalls {
			return left.ReadCalls > right.ReadCalls
		}
		return left.SkillID < right.SkillID
	})
	return &a.usage
}

func eventString(fields map[string]json.RawMessage, key string) string {
	var result string
	_ = json.Unmarshal(fields[key], &result)
	return result
}

func (a *usageAccumulator) collect(event UsageEvent) {
	if event.Type != "tool_completed" && event.Type != "tool_failed" && event.Type != "native_skill_enabled" && event.Type != "native_skill_read" && event.Type != "native_skill_read_failed" {
		return
	}
	var payload map[string]json.RawMessage
	if json.Unmarshal(event.Payload, &payload) != nil {
		return
	}
	name := eventString(payload, "toolName")
	if event.Type == "native_skill_enabled" {
		name = "native_skill_enabled"
	}
	if event.Type == "native_skill_read" || event.Type == "native_skill_read_failed" {
		name = "native_skill_read"
	}
	switch name {
	case "native_skill_enabled":
		id := strings.TrimSpace(eventString(payload, "skillId"))
		if id != "" {
			a.runs[event.RunID] = true
			entry := a.entry(id)
			entry.RunsEnabled++
			entry.SkillName = strings.TrimSpace(eventString(payload, "skillName"))
		}
	case "skills_load":
		a.runs[event.RunID] = true
		var ids []json.RawMessage
		_ = json.Unmarshal(payload["skillIds"], &ids)
		for _, raw := range ids {
			var id string
			if json.Unmarshal(raw, &id) == nil && strings.TrimSpace(id) != "" {
				a.entry(id).RunsEnabled++
			}
		}
	case "skill_search":
		a.search(payload)
	case "native_skill_read", "skill_read_file":
		a.read(event.Type, payload)
	}
}

func (a *usageAccumulator) search(payload map[string]json.RawMessage) {
	a.usage.SearchCalls++
	var result struct {
		Matches []json.RawMessage `json:"matches"`
	}
	_ = json.Unmarshal(payload["result"], &result)
	for _, raw := range result.Matches {
		var match struct {
			SkillID string `json:"skillId"`
		}
		if json.Unmarshal(raw, &match) == nil && strings.TrimSpace(match.SkillID) != "" {
			a.entry(match.SkillID).SearchHits++
		}
	}
}

func (a *usageAccumulator) read(eventType string, payload map[string]json.RawMessage) {
	id := eventString(payload, "skillId")
	if strings.TrimSpace(id) == "" {
		return
	}
	entry := a.entry(id)
	if eventType == "tool_failed" || eventType == "native_skill_read_failed" {
		entry.ReadFailures++
		return
	}
	entry.ReadCalls++
	if label := strings.TrimSpace(eventString(payload, "skillName")); label != "" {
		entry.SkillName = label
	}
	path := strings.TrimSpace(eventString(payload, "path"))
	if path == "" || path == agentskill.EntryPath {
		entry.EntryReads++
		return
	}
	entry.CardReads++
	if a.cards[id] == nil {
		a.cards[id] = map[string]int{}
	}
	a.cards[id][path]++
}

func hotCards(counts map[string]int) []CardUsage {
	if len(counts) == 0 {
		return nil
	}
	cards := make([]CardUsage, 0, len(counts))
	for path, count := range counts {
		cards = append(cards, CardUsage{Path: path, Count: count})
	}
	sort.Slice(cards, func(i, j int) bool {
		if cards[i].Count != cards[j].Count {
			return cards[i].Count > cards[j].Count
		}
		return cards[i].Path < cards[j].Path
	})
	if len(cards) > UsageTopCards {
		cards = cards[:UsageTopCards]
	}
	return cards
}
