package sessiontask

import "time"

type ModelState struct {
	ActiveTaskID, ActiveTextDraft, LastStepTaskID, LastStepOperation *string
	Step                                                             *int
	CompactionStatus                                                 *string
	NativeCallTaskID                                                 *string
}
type ModelRecord struct {
	TaskID, Operation string
	Pressure          bool
}

func RecordModel(s ModelState, f ModelRecord, pressure func()) error {
	if s.ActiveTaskID == nil || s.ActiveTextDraft == nil || s.LastStepTaskID == nil || s.LastStepOperation == nil || s.Step == nil || pressure == nil {
		return ErrUnavailable
	}
	*s.ActiveTaskID = f.TaskID
	*s.ActiveTextDraft = ""
	if s.CompactionStatus != nil && f.Operation == "cloud_agent_context_compaction" {
		*s.CompactionStatus = "running"
		if s.NativeCallTaskID != nil {
			*s.NativeCallTaskID = f.TaskID
		}
		return nil
	}
	if f.Pressure {
		pressure()
	}
	*s.LastStepTaskID = f.TaskID
	*s.LastStepOperation = f.Operation
	*s.Step++
	return nil
}

type MediaRecord struct {
	TaskID, NodeID, Mode, Title, CanvasID, ToolName, CallID string
	ReferenceNodeIDs                                        []string
	Duration                                                int
	HasCall                                                 bool
	SubmittedAt                                             time.Time
}
type Pending struct {
	TaskID, BatchID, NodeID, CallID, Mode, Title string
	SubmittedAt                                  time.Time
}
type MediaState struct {
	LastTaskID                *string
	Generations, VideoSeconds *int
}
type MediaPorts struct {
	Event   func(MediaRecord)
	Batch   func() (id string, expected int, err error)
	Append  func(Pending) int
	Receipt func(item Pending, pending, expected int) error
}

func RecordMedia(s MediaState, f MediaRecord, p MediaPorts) error {
	if s.LastTaskID == nil || s.Generations == nil || s.VideoSeconds == nil || p.Event == nil || p.Batch == nil || p.Append == nil || p.Receipt == nil {
		return ErrUnavailable
	}
	*s.LastTaskID = f.TaskID
	*s.Generations++
	*s.VideoSeconds += f.Duration
	if f.ToolName == "" {
		f.ToolName = "generate_media"
	}
	p.Event(f)
	if f.SubmittedAt.IsZero() {
		f.SubmittedAt = time.Now().UTC()
	}
	pending := Pending{TaskID: f.TaskID, NodeID: f.NodeID, Mode: f.Mode, Title: f.Title, CallID: f.CallID, SubmittedAt: f.SubmittedAt}
	id, expected, err := p.Batch()
	if err != nil {
		return err
	}
	pending.BatchID = id
	count := p.Append(pending)
	if f.HasCall {
		return p.Receipt(pending, count, expected)
	}
	return nil
}
