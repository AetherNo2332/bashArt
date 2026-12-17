package http

import (
	"context"
	"encoding/json"
	"fmt"
	nethttp "net/http"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/agent/api/dto"
	"bashart/backend/capability/agent/store"
)

// serveSessionRoutes handles the management routes below /agent/sessions.
// It returns true when the request was handled (including error responses).
func (h *Handler) serveSessionRoutes(w nethttp.ResponseWriter, r *nethttp.Request, caller dto.Caller) bool {
	if !strings.HasPrefix(r.URL.Path, "/agent/sessions/") {
		return false
	}
	rest := strings.TrimPrefix(r.URL.Path, "/agent/sessions/")
	parts := strings.Split(rest, "/")
	if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
		return false
	}
	sessionID := parts[0]
	switch {
	case len(parts) == 2 && parts[1] == "queue":
		switch r.Method {
		case nethttp.MethodGet:
			h.getQueue(w, r, caller, sessionID)
		case nethttp.MethodPost, nethttp.MethodPatch:
			h.updateQueue(w, r, caller, sessionID)
		default:
			writeErr(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		}
		return true
	case len(parts) == 2 && parts[1] == "archive" && r.Method == nethttp.MethodPost:
		h.archiveSession(w, r, caller, sessionID)
		return true
	case len(parts) == 1 && r.Method == nethttp.MethodDelete:
		h.deleteSession(w, r, caller, sessionID)
		return true
	case len(parts) == 3 && parts[1] == "messages" && strings.TrimSpace(parts[2]) != "":
		switch r.Method {
		case nethttp.MethodPatch:
			h.editMessage(w, r, caller, sessionID, parts[2])
		case nethttp.MethodDelete:
			h.withdrawMessage(w, r, caller, sessionID, parts[2])
		default:
			writeErr(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		}
		return true
	case len(parts) == 4 && parts[1] == "messages" && parts[3] == "withdraw" && r.Method == nethttp.MethodPost:
		h.withdrawMessage(w, r, caller, sessionID, parts[2])
		return true
	}
	return false
}

func decodeRevision(w nethttp.ResponseWriter, r *nethttp.Request, revision, expected *int64) (int64, bool) {
	if revision != nil && expected != nil && *revision != *expected {
		writeErr(w, nethttp.StatusBadRequest, "revision_mismatch")
		return 0, false
	}
	if revision != nil {
		if *revision < 0 {
			writeErr(w, nethttp.StatusBadRequest, "invalid_revision")
			return 0, false
		}
		return *revision, true
	}
	if expected != nil {
		if *expected < 0 {
			writeErr(w, nethttp.StatusBadRequest, "invalid_revision")
			return 0, false
		}
		return *expected, true
	}
	writeErr(w, nethttp.StatusBadRequest, "revision_required")
	return 0, false
}

func queueDTO(q store.Queue, items []store.Message) dto.Queue {
	out := dto.Queue{SessionID: q.SessionID, Paused: q.Paused, Revision: q.Revision,
		ActiveRunID: q.ActiveRunID, Items: make([]dto.QueuedMessage, 0, len(items))}
	for _, m := range items {
		out.Items = append(out.Items, messageDTO(m))
	}
	return out
}

func messageDTO(m store.Message) dto.QueuedMessage {
	return dto.QueuedMessage{ID: m.ID, SessionID: m.SessionID, Text: m.Text, Status: m.Status,
		Mode: m.Mode, Revision: m.Revision, CreatedAt: m.CreatedAt}
}

func (h *Handler) readQueue(ctx context.Context, userID, sessionID string) (dto.Queue, error) {
	q, items, err := h.store.GetQueue(ctx, userID, sessionID)
	if err != nil {
		return dto.Queue{}, err
	}
	return queueDTO(q, items), nil
}

func (h *Handler) getQueue(w nethttp.ResponseWriter, r *nethttp.Request, caller dto.Caller, sessionID string) {
	out, err := h.readQueue(r.Context(), caller.UserID, sessionID)
	if err != nil {
		writeErr(w, statusOf(err), "queue_read_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, out)
}

func (h *Handler) updateQueue(w nethttp.ResponseWriter, r *nethttp.Request, caller dto.Caller, sessionID string) {
	var body struct {
		Revision         *int64 `json:"revision"`
		ExpectedRevision *int64 `json:"expected_revision"`
		Paused           *bool  `json:"paused"`
		PromoteMessageID string `json:"promote_message_id"`
	}
	if err := json.NewDecoder(nethttp.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeErr(w, nethttp.StatusBadRequest, "invalid_json")
		return
	}
	rev, ok := decodeRevision(w, r, body.Revision, body.ExpectedRevision)
	if !ok {
		return
	}
	if _, err := h.store.UpdateQueue(r.Context(), caller.UserID, sessionID, rev, body.Paused, body.PromoteMessageID); err != nil {
		writeErr(w, statusOf(err), "queue_update_failed")
		return
	}
	out, err := h.readQueue(r.Context(), caller.UserID, sessionID)
	if err != nil {
		writeErr(w, statusOf(err), "queue_read_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, out)
}

func (h *Handler) editMessage(w nethttp.ResponseWriter, r *nethttp.Request, caller dto.Caller, sessionID, messageID string) {
	var body struct {
		Revision         *int64 `json:"revision"`
		ExpectedRevision *int64 `json:"expected_revision"`
		Text             string `json:"text"`
	}
	if err := json.NewDecoder(nethttp.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeErr(w, nethttp.StatusBadRequest, "invalid_json")
		return
	}
	rev, ok := decodeRevision(w, r, body.Revision, body.ExpectedRevision)
	if !ok {
		return
	}
	m, err := h.store.EditQueuedMessage(r.Context(), caller.UserID, sessionID, messageID, body.Text, rev)
	if err != nil {
		writeErr(w, statusOf(err), "message_edit_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, messageDTO(m))
}

func (h *Handler) withdrawMessage(w nethttp.ResponseWriter, r *nethttp.Request, caller dto.Caller, sessionID, messageID string) {
	var body struct {
		Revision         *int64 `json:"revision"`
		ExpectedRevision *int64 `json:"expected_revision"`
	}
	if err := json.NewDecoder(nethttp.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeErr(w, nethttp.StatusBadRequest, "invalid_json")
		return
	}
	rev, ok := decodeRevision(w, r, body.Revision, body.ExpectedRevision)
	if !ok {
		return
	}
	if _, err := h.store.WithdrawMessage(r.Context(), caller.UserID, sessionID, messageID, rev); err != nil {
		writeErr(w, statusOf(err), "message_withdraw_failed")
		return
	}
	out, err := h.readQueue(r.Context(), caller.UserID, sessionID)
	if err != nil {
		writeErr(w, statusOf(err), "queue_read_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, dto.WithdrawResult{Queue: out})
}

func sessionDTO(s store.Session) dto.Session {
	return dto.Session{ID: s.ID, Scope: dto.ScopeRef{Type: s.ScopeType, ID: s.ScopeID},
		DefinitionID: s.DefinitionID, DefinitionVersion: s.DefinitionVersion, Title: s.Title,
		Status: s.Status, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
		ArchivedAt: s.ArchivedAt, DeletedAt: s.DeletedAt}
}

func (h *Handler) archiveSession(w nethttp.ResponseWriter, r *nethttp.Request, caller dto.Caller, sessionID string) {
	s, err := h.store.ArchiveSession(r.Context(), caller.UserID, sessionID)
	if err != nil {
		writeErr(w, statusOf(err), "session_archive_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, sessionDTO(s))
}

func (h *Handler) deleteSession(w nethttp.ResponseWriter, r *nethttp.Request, caller dto.Caller, sessionID string) {
	if _, err := h.store.SoftDeleteSession(r.Context(), caller.UserID, sessionID); err != nil {
		writeErr(w, statusOf(err), "session_delete_failed")
		return
	}
	cleaned, err := h.store.CleanupSession(r.Context(), caller.UserID, sessionID)
	if err != nil {
		writeErr(w, statusOf(err), "session_cleanup_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, dto.DeleteResult{SessionID: sessionID, Deleted: true, CleanupPending: !cleaned})
}

func parseAfter(r *nethttp.Request) (int64, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("after"))
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("after_seq"))
	}
	if raw == "" {
		raw = strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	}
	if raw == "" {
		return 0, nil
	}
	seq, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || seq < 0 {
		return 0, fmt.Errorf("invalid after seq")
	}
	return seq, nil
}

func runTerminal(status string) bool {
	return status == "succeeded" || status == "failed" || status == "canceled"
}

// internalRunEvent reports run-log rows that exist for durability and
// coordination, not for the management stream. Control Task association,
// tool-batch state, compaction checkpoints and post-terminal lease-release
// traces stay server-side; exposing a lease release after terminal would also
// break the "terminal is last, then close" rule.
func internalRunEvent(kind string) bool {
	switch kind {
	case "control_task", "control_lease_release", "tool_batch", "checkpoint":
		return true
	}
	return false
}

func eventDTO(ev store.RunEvent) dto.Event {
	out := dto.Event{Seq: ev.Seq, RunID: ev.RunID, Kind: ev.Kind, At: ev.CreatedAt}
	var payload struct {
		Text      string `json:"text"`
		FinalText string `json:"final_text"`
		Message   string `json:"message"`
		CallID    string `json:"call_id"`
		Name      string `json:"name"`
		Status    string `json:"status"`
	}
	if json.Unmarshal([]byte(ev.PayloadJSON), &payload) == nil {
		out.Text = payload.Text
		if out.Text == "" {
			out.Text = payload.FinalText
		}
		if out.Text == "" {
			out.Text = payload.Message
		}
		out.CallID = payload.CallID
		out.Name = payload.Name
		out.Status = payload.Status
	}
	return out
}

func writeSSE(w nethttp.ResponseWriter, event, id string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if id != "" {
		if _, err := fmt.Fprintf(w, "id: %s\n", id); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, body); err != nil {
		return err
	}
	return nil
}

// streamRunEvents is the strict-resume run event stream. Numbers come only from
// the stored authoritative seq; the client resumes with a numeric Last-Event-ID
// or ?after= and receives strictly seq > after, ascending, without duplicates.
// The stream closes after the terminal event (or immediately when the run is
// already terminal and fully replayed).
func (h *Handler) streamRunEvents(w nethttp.ResponseWriter, r *nethttp.Request, caller dto.Caller) {
	path := strings.TrimPrefix(r.URL.Path, "/agent/runs/")
	runID := strings.TrimSuffix(path, "/events")
	if runID == "" || strings.Contains(runID, "/") {
		writeErr(w, nethttp.StatusNotFound, "not_found")
		return
	}
	after, err := parseAfter(r)
	if err != nil {
		writeErr(w, nethttp.StatusBadRequest, "invalid_after")
		return
	}
	run, err := h.store.GetRun(r.Context(), caller.UserID, runID)
	if err != nil {
		writeErr(w, statusOf(err), "run_not_found")
		return
	}
	flusher, ok := w.(nethttp.Flusher)
	if !ok {
		writeErr(w, nethttp.StatusInternalServerError, "streaming_unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(nethttp.StatusOK)
	snapshot := dto.Event{Seq: after, RunID: run.ID, Kind: "snapshot", At: time.Now().UTC()}
	view := runDTO(run)
	snapshot.Run = &view
	if err := writeSSE(w, "snapshot", "", snapshot); err != nil {
		return
	}
	flusher.Flush()

	cursor := after
	for {
		events, err := h.store.ListRunEventsAfter(r.Context(), caller.UserID, runID, cursor, 100)
		if err != nil {
			return
		}
		for _, ev := range events {
			if internalRunEvent(ev.Kind) {
				cursor = ev.Seq
				continue
			}
			out := eventDTO(ev)
			if ev.Kind == "terminal" {
				latest, err := h.store.GetRun(r.Context(), caller.UserID, runID)
				if err == nil {
					latestView := runDTO(latest)
					out.Run = &latestView
				}
			}
			if err := writeSSE(w, ev.Kind, strconv.FormatInt(ev.Seq, 10), out); err != nil {
				return
			}
			cursor = ev.Seq
			if ev.Kind == "terminal" {
				flusher.Flush()
				return
			}
		}
		if len(events) > 0 {
			flusher.Flush()
		}
		if runTerminal(run.Status) && cursor >= run.LatestSeq {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
		run, err = h.store.GetRun(r.Context(), caller.UserID, runID)
		if err != nil {
			return
		}
	}
}
