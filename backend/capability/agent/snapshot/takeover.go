package snapshot

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"bashart/backend/foundation/agentprotocol"
)

type storedRecoveryDoc struct {
	Format             string            `json:"format"`
	Entries            []json.RawMessage `json:"entries"`
	LeafID             *string           `json:"leaf_id"`
	InjectedMessageIDs []string          `json:"injected_message_ids"`
	ConfirmedSeq       int64             `json:"confirmed_seq"`
	Checkpoint         json.RawMessage   `json:"checkpoint"`
}

type storedRecoveryEntryProbe struct {
	ID        string  `json:"id"`
	ParentID  *string `json:"parent_id"`
	RunID     string  `json:"run_id"`
	Role      string  `json:"role"`
	MessageID string  `json:"message_id"`
	Content   []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

type takeoverRecoveryDoc struct {
	Format             string                 `json:"format"`
	Entries            []json.RawMessage      `json:"entries"`
	LeafID             *string                `json:"leaf_id"`
	InjectedMessageIDs []string               `json:"injected_message_ids"`
	ConfirmedSeq       int64                  `json:"confirmed_seq"`
	Checkpoint         *recoveryCheckpointDoc `json:"checkpoint,omitempty"`
}

func buildTakeover(in TakeoverInput) ([]byte, error) {
	if strings.TrimSpace(in.RunID) == "" || strings.TrimSpace(in.SessionID) == "" ||
		strings.TrimSpace(in.OwnerUserID) == "" || strings.TrimSpace(in.MessageID) == "" {
		return nil, fmt.Errorf("agent/snapshot: takeover needs run, session, owner and message ids")
	}
	if in.ConfirmedSeq < 0 {
		return nil, fmt.Errorf("agent/snapshot: takeover confirmed seq is invalid")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(in.Stored, &obj); err != nil || obj == nil {
		return nil, fmt.Errorf("agent/snapshot: stored snapshot is not a json object")
	}
	for _, bind := range []struct{ key, want string }{
		{"run_id", in.RunID}, {"session_id", in.SessionID}, {"owner_user_id", in.OwnerUserID},
	} {
		raw, ok := obj[bind.key]
		if !ok {
			return nil, fmt.Errorf("agent/snapshot: stored snapshot is missing %s", bind.key)
		}
		var got string
		if err := json.Unmarshal(raw, &got); err != nil || got != bind.want {
			return nil, fmt.Errorf("agent/snapshot: stored snapshot %s does not match the run", bind.key)
		}
	}
	var inputProbe struct {
		Text string `json:"text"`
	}
	if raw, ok := obj["input"]; !ok || json.Unmarshal(raw, &inputProbe) != nil {
		return nil, fmt.Errorf("agent/snapshot: stored snapshot has no valid input")
	}

	recRaw, ok := obj["recovery"]
	if !ok {
		return nil, fmt.Errorf("agent/snapshot: stored snapshot has no recovery ledger for a takeover")
	}
	var base storedRecoveryDoc
	if err := json.Unmarshal(recRaw, &base); err != nil {
		return nil, fmt.Errorf("agent/snapshot: stored recovery ledger is invalid: %w", err)
	}
	if base.Format != agentprotocol.RecoveryFormat {
		return nil, fmt.Errorf("agent/snapshot: stored recovery format %q is unsupported", base.Format)
	}
	if base.ConfirmedSeq < 0 || in.ConfirmedSeq < base.ConfirmedSeq {
		return nil, fmt.Errorf("agent/snapshot: snapshot confirmation watermark cannot move backwards from %d to %d", base.ConfirmedSeq, in.ConfirmedSeq)
	}
	if base.LeafID == nil {
		return nil, fmt.Errorf("agent/snapshot: stored recovery ledger has no active leaf")
	}

	// Probe the stored entries and rebuild the active branch root-first from the
	// leaf so a sibling branch can never leak into the takeover ledger.
	probes := make([]storedRecoveryEntryProbe, len(base.Entries))
	indexByID := make(map[string]int, len(base.Entries))
	maxIndex := 0
	for i, raw := range base.Entries {
		if err := json.Unmarshal(raw, &probes[i]); err != nil {
			return nil, fmt.Errorf("agent/snapshot: stored recovery entry %d is invalid: %w", i, err)
		}
		id := probes[i].ID
		if strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("agent/snapshot: stored recovery entry has an empty id")
		}
		if _, dup := indexByID[id]; dup {
			return nil, fmt.Errorf("agent/snapshot: stored recovery entry id %q is duplicated", id)
		}
		indexByID[id] = i
		if strings.HasPrefix(id, "e_") {
			if n, err := strconv.Atoi(strings.TrimPrefix(id, "e_")); err == nil && n > maxIndex {
				maxIndex = n
			}
		}
	}
	branch := make([]int, 0, len(base.Entries))
	seen := map[string]bool{}
	cur := *base.LeafID
	for cur != "" {
		if seen[cur] {
			return nil, fmt.Errorf("agent/snapshot: stored recovery parent cycle at %q", cur)
		}
		idx, ok := indexByID[cur]
		if !ok {
			return nil, fmt.Errorf("agent/snapshot: stored recovery link %q does not exist", cur)
		}
		seen[cur] = true
		branch = append(branch, idx)
		if probes[idx].ParentID == nil {
			break
		}
		cur = *probes[idx].ParentID
	}
	for i, j := 0, len(branch)-1; i < j; i, j = i+1, j-1 {
		branch[i], branch[j] = branch[j], branch[i]
	}
	if len(branch) == 0 {
		return nil, fmt.Errorf("agent/snapshot: stored recovery ledger has an empty active branch")
	}
	leafEntry := probes[branch[len(branch)-1]]
	if leafEntry.RunID != in.RunID || leafEntry.MessageID != in.MessageID || leafEntry.Role != "user" {
		return nil, fmt.Errorf("agent/snapshot: stored recovery leaf is not this run's user message")
	}
	if leafText(leafEntry.Content) != inputProbe.Text {
		return nil, fmt.Errorf("agent/snapshot: stored recovery leaf does not match the frozen input text")
	}

	entriesOut := make([]json.RawMessage, 0, len(base.Entries)+len(in.Progress))
	entriesOut = append(entriesOut, base.Entries...)
	allIDs := make(map[string]bool, len(indexByID)+len(in.Progress))
	for id := range indexByID {
		allIDs[id] = true
	}
	onBranch := make(map[string]bool, len(branch)+len(in.Progress))
	for _, idx := range branch {
		onBranch[probes[idx].ID] = true
	}
	branchMessage := make(map[string]bool, len(branch))
	for _, idx := range branch {
		p := probes[idx]
		if (p.Role == "user" || p.Role == "injected") && p.MessageID != "" {
			branchMessage[p.MessageID] = true
		}
	}

	parent := leafEntry.ID
	nextID := maxIndex
	for _, pe := range in.Progress {
		if pe.RunID != in.RunID {
			return nil, fmt.Errorf("agent/snapshot: takeover progress entry belongs to run %q, not %q", pe.RunID, in.RunID)
		}
		for {
			nextID++
			candidate := fmt.Sprintf("e_%d", nextID)
			if !allIDs[candidate] {
				pe.ID = candidate
				break
			}
		}
		p := parent
		pe.ParentID = &p
		doc, err := encodeRecoveryEntry(pe)
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			return nil, fmt.Errorf("agent/snapshot: encode recovery entry: %w", err)
		}
		entriesOut = append(entriesOut, raw)
		allIDs[pe.ID] = true
		onBranch[pe.ID] = true
		if (pe.Role == "user" || pe.Role == "injected") && pe.MessageID != "" {
			branchMessage[pe.MessageID] = true
		}
		parent = pe.ID
	}
	leafID := parent

	// Active branch root-first: the stored branch followed by the new progress
	// entries. It is the only basis for injected markers and checkpoint links.
	branchIDs := make([]string, 0, len(branch)+len(in.Progress))
	for _, idx := range branch {
		branchIDs = append(branchIDs, probes[idx].ID)
	}
	for _, raw := range entriesOut[len(base.Entries):] {
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &p); err != nil || p.ID == "" {
			return nil, fmt.Errorf("agent/snapshot: encoded progress entry is invalid")
		}
		branchIDs = append(branchIDs, p.ID)
	}

	injected := make([]string, 0, len(base.InjectedMessageIDs)+1)
	injectionSet := make(map[string]bool, len(base.InjectedMessageIDs)+1)
	for _, id := range base.InjectedMessageIDs {
		if injectionSet[id] {
			return nil, fmt.Errorf("agent/snapshot: injected message id %q is duplicated", id)
		}
		if id == "" || !branchMessage[id] {
			return nil, fmt.Errorf("agent/snapshot: injected message id %q is not on the active branch", id)
		}
		injectionSet[id] = true
		injected = append(injected, id)
	}
	if in.Injected {
		if !branchMessage[in.MessageID] {
			return nil, fmt.Errorf("agent/snapshot: injected message id %q is not on the active branch", in.MessageID)
		}
		if !injectionSet[in.MessageID] {
			injected = append(injected, in.MessageID)
			injectionSet[in.MessageID] = true
		}
	} else if len(in.Progress) > 0 {
		return nil, fmt.Errorf("agent/snapshot: takeover progress requires the run input to be confirmed as injected")
	}

	var checkpoint *recoveryCheckpointDoc
	switch {
	case in.Checkpoint != nil:
		cp := in.Checkpoint
		through, err := resolveTakeoverCheckpoint(cp.ThroughEntryID, cp.ConfirmedSeq, in.ConfirmedSeq, onBranch, branchIDs)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(cp.ID) == "" || strings.TrimSpace(cp.Summary) == "" {
			return nil, fmt.Errorf("agent/snapshot: checkpoint id and summary are required")
		}
		checkpoint = &recoveryCheckpointDoc{ID: cp.ID, Summary: cp.Summary,
			ThroughEntryID: through, ConfirmedSeq: cp.ConfirmedSeq}
	case len(bytes.TrimSpace(base.Checkpoint)) > 0 && !bytes.Equal(bytes.TrimSpace(base.Checkpoint), []byte("null")):
		var stored struct {
			ID             string `json:"id"`
			Summary        string `json:"summary"`
			ThroughEntryID string `json:"through_entry_id"`
			ConfirmedSeq   int64  `json:"confirmed_seq"`
		}
		if err := json.Unmarshal(base.Checkpoint, &stored); err != nil {
			return nil, fmt.Errorf("agent/snapshot: stored checkpoint is invalid: %w", err)
		}
		if strings.TrimSpace(stored.ID) == "" || strings.TrimSpace(stored.Summary) == "" {
			return nil, fmt.Errorf("agent/snapshot: stored checkpoint id and summary are required")
		}
		through, err := resolveTakeoverCheckpoint(stored.ThroughEntryID, stored.ConfirmedSeq, in.ConfirmedSeq, onBranch, branchIDs)
		if err != nil {
			return nil, err
		}
		checkpoint = &recoveryCheckpointDoc{ID: stored.ID, Summary: stored.Summary,
			ThroughEntryID: through, ConfirmedSeq: stored.ConfirmedSeq}
	}

	recDoc := takeoverRecoveryDoc{
		Format:             agentprotocol.RecoveryFormat,
		Entries:            entriesOut,
		LeafID:             &leafID,
		InjectedMessageIDs: injected,
		ConfirmedSeq:       in.ConfirmedSeq,
		Checkpoint:         checkpoint,
	}
	recBody, err := json.Marshal(recDoc)
	if err != nil {
		return nil, fmt.Errorf("agent/snapshot: encode recovery ledger: %w", err)
	}
	obj["recovery"] = recBody
	body, err := json.Marshal(obj)
	if err != nil {
		return nil, fmt.Errorf("agent/snapshot: encode takeover snapshot: %w", err)
	}
	frame, err := json.Marshal(struct {
		Type     string          `json:"type"`
		Protocol string          `json:"protocol"`
		Snapshot json.RawMessage `json:"snapshot"`
	}{Type: agentprotocol.TypeSnapshotResult, Protocol: agentprotocol.Protocol, Snapshot: body})
	if err != nil {
		return nil, fmt.Errorf("agent/snapshot: encode validation frame: %w", err)
	}
	if err := agentprotocol.Validate(frame); err != nil {
		return nil, fmt.Errorf("agent/snapshot: takeover snapshot violates agentprotocol: %w", err)
	}
	return body, nil
}

func leafText(parts []struct {
	Type string `json:"type"`
	Text string `json:"text"`
}) string {
	texts := make([]string, 0, len(parts))
	for _, p := range parts {
		if p.Type == "text" && p.Text != "" {
			texts = append(texts, p.Text)
		}
	}
	return strings.Join(texts, "\n")
}

func resolveTakeoverCheckpoint(through string, seq, watermark int64, onBranch map[string]bool, branchIDs []string) (string, error) {
	if strings.TrimSpace(through) == "" {
		return "", fmt.Errorf("agent/snapshot: checkpoint has no through entry")
	}
	if seq < 0 || seq > watermark {
		return "", fmt.Errorf("agent/snapshot: checkpoint confirmed seq %d is ahead of the snapshot watermark %d", seq, watermark)
	}
	if strings.HasPrefix(through, "index:") {
		n, err := strconv.Atoi(strings.TrimPrefix(through, "index:"))
		if err != nil || n < 0 || n >= len(branchIDs) {
			return "", fmt.Errorf("agent/snapshot: checkpoint through %q is outside the active branch", through)
		}
		return branchIDs[n], nil
	}
	if !onBranch[through] {
		return "", fmt.Errorf("agent/snapshot: checkpoint through entry %q is not on the active branch", through)
	}
	return through, nil
}
