package mediaflow

type ObservationCount struct {
	NodeID string
	Count  int
}
type ObservationEntry struct {
	NodeID      string
	Observation Observation
}
type ObservationNote struct {
	NodeID string
	Text   string
}
type ObservationSignature struct {
	NodeID    string
	Signature string
}

// ObservationSnapshot is a narrow vision projection, never a runtime copy.
type ObservationSnapshot struct {
	Counts          []ObservationCount
	Calls           int
	Observations    []ObservationEntry
	Signatures      []ObservationSignature
	Pending         []string
	ImagesInContext int
}

func NewObservationLedger(snapshot ObservationSnapshot) *ObservationLedger {
	l := &ObservationLedger{calls: snapshot.Calls, Pending: snapshot.Pending, ImagesInContext: snapshot.ImagesInContext}
	if snapshot.Counts != nil {
		l.counts = make(map[string]int, len(snapshot.Counts))
	}
	for _, entry := range snapshot.Counts {
		l.counts[entry.NodeID] = entry.Count
	}
	if snapshot.Observations != nil {
		l.observations = make(map[string]Observation, len(snapshot.Observations))
	}
	for _, entry := range snapshot.Observations {
		l.observations[entry.NodeID] = entry.Observation
	}
	if snapshot.Signatures != nil {
		l.signatures = make(map[string]string, len(snapshot.Signatures))
	}
	for _, entry := range snapshot.Signatures {
		l.signatures[entry.NodeID] = entry.Signature
	}
	return l
}
func (l *ObservationLedger) Snapshot() ObservationSnapshot {
	if l == nil {
		return ObservationSnapshot{}
	}
	s := ObservationSnapshot{Calls: l.calls, Pending: l.Pending, ImagesInContext: l.ImagesInContext}
	if l.counts != nil {
		s.Counts = make([]ObservationCount, 0, len(l.counts))
	}
	for id, count := range l.counts {
		s.Counts = append(s.Counts, ObservationCount{NodeID: id, Count: count})
	}
	if l.observations != nil {
		s.Observations = make([]ObservationEntry, 0, len(l.observations))
	}
	for id, value := range l.observations {
		s.Observations = append(s.Observations, ObservationEntry{NodeID: id, Observation: value})
	}
	if l.signatures != nil {
		s.Signatures = make([]ObservationSignature, 0, len(l.signatures))
	}
	for id, signature := range l.signatures {
		s.Signatures = append(s.Signatures, ObservationSignature{NodeID: id, Signature: signature})
	}
	return s
}
