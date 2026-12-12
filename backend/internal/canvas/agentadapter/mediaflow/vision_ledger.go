package mediaflow

import (
	"strings"
)

type Observation struct {
	Text      string `json:"text"`
	Signature string `json:"signature,omitempty"`
}
type ObservationLedger struct {
	counts          map[string]int
	calls           int
	observations    map[string]Observation
	signatures      map[string]string
	Pending         []string
	ImagesInContext int
}

// CountAttachment records model delivery without counting another tool call.
func (l *ObservationLedger) CountAttachment(nodeID string) {
	if l == nil {
		return
	}
	if l.counts == nil {
		l.counts = map[string]int{}
	}
	l.counts[nodeID]++
}

func (l *ObservationLedger) InspectionCalls() int {
	if l == nil {
		return 0
	}
	if l.calls > 0 {
		return l.calls
	}
	total := 0
	for _, count := range l.counts {
		if count > 0 {
			total += count
		}
	}
	return total
}
func (l *ObservationLedger) Observe(nodeID, signature string) string {
	if l == nil {
		return ""
	}
	observation, ok := l.observations[nodeID]
	if !ok {
		return ""
	}
	if signature != "" && observation.Signature != "" && observation.Signature != signature {
		delete(l.observations, nodeID)
		return ""
	}
	return strings.TrimSpace(observation.Text)
}
func (l *ObservationLedger) NoteDelivery(nodeID string) {
	if l == nil || strings.TrimSpace(nodeID) == "" {
		return
	}
	if _, ok := l.observations[nodeID]; ok {
		return
	}
	if !contains(l.Pending, nodeID) {
		l.Pending = append(l.Pending, nodeID)
	}
}
func (l *ObservationLedger) Mark(nodeID string, attached bool, signature string) {
	if l == nil || strings.TrimSpace(nodeID) == "" {
		return
	}
	if l.calls <= 0 {
		l.calls = l.InspectionCalls()
	}
	l.calls++
	if !attached {
		return
	}
	if l.counts == nil {
		l.counts = map[string]int{}
	}
	l.counts[nodeID]++
	l.Observe(nodeID, signature)
	if signature != "" {
		if l.signatures == nil {
			l.signatures = map[string]string{}
		}
		l.signatures[nodeID] = signature
	}
	l.NoteDelivery(nodeID)
}
func (l *ObservationLedger) Record(text string, hasToolCalls bool) int {
	if l == nil || len(l.Pending) == 0 {
		return 0
	}
	delivered := l.Pending
	l.Pending = nil
	if !hasToolCalls || strings.TrimSpace(text) == "" {
		return 0
	}
	if l.observations == nil {
		l.observations = map[string]Observation{}
	}
	single := len(delivered) == 1 && l.ImagesInContext <= 1
	recorded := 0
	for _, nodeID := range delivered {
		if _, ok := l.observations[nodeID]; ok {
			continue
		}
		observation := cloudAgentObservationForNode(text, nodeID, single)
		if observation == "" {
			continue
		}
		l.observations[nodeID] = Observation{Text: observation, Signature: l.signatures[nodeID]}
		recorded++
	}
	return recorded
}
func (l *ObservationLedger) Notes() []ObservationNote {
	if l == nil || len(l.observations) == 0 {
		return nil
	}
	notes := []ObservationNote{}
	for id, observation := range l.observations {
		if text := strings.TrimSpace(observation.Text); text != "" {
			notes = append(notes, ObservationNote{NodeID: id, Text: text})
		}
	}
	return notes
}
func (l *ObservationLedger) SettleDelivery(delivered []string, images int) {
	if l == nil {
		return
	}
	l.ImagesInContext = images
	if len(l.Pending) == 0 {
		return
	}
	kept := make([]string, 0, len(l.Pending))
	for _, id := range l.Pending {
		if contains(delivered, id) {
			kept = append(kept, id)
		}
	}
	l.Pending = kept
}
