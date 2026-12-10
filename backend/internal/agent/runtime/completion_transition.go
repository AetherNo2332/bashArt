package runtime

// FinishRequest contains already-validated finish_run arguments. Generation
// continuation admission belongs to the consumer and precedes this transition.
type FinishRequest struct {
	Summary          string
	AlreadyRequested bool
	Facts            CompletionFacts
}

type CompletionReceipt struct {
	Phase             string              `json:"phase"`
	Summary           string              `json:"summary"`
	CompletionBlocked bool                `json:"completionBlocked"`
	Duplicate         bool                `json:"duplicate,omitempty"`
	Blockers          []CompletionBlocker `json:"blockers,omitempty"`
	Fingerprint       string              `json:"fingerprint,omitempty"`
	Attempt           int                 `json:"attempt,omitempty"`
	MaxAttempts       int                 `json:"maxAttempts,omitempty"`
	RequiredAction    string              `json:"requiredAction,omitempty"`
	Text              string              `json:"text,omitempty"`
	Exhausted         bool                `json:"exhausted,omitempty"`
}

type CompletionEvent struct {
	Blockers    []CompletionBlocker `json:"blockers"`
	Attempt     int                 `json:"attempt"`
	MaxAttempts int                 `json:"maxAttempts"`
	Fingerprint string              `json:"fingerprint"`
	Text        string              `json:"text"`
}

type FinishTransition struct {
	Next    CompletionNudgeState
	Block   CompletionBlock
	Receipt CompletionReceipt
	Event   *CompletionEvent
}

func PlanFinishRequest(state CompletionNudgeState, request FinishRequest) FinishTransition {
	result := FinishTransition{Next: state, Receipt: CompletionReceipt{Phase: "completion", Summary: request.Summary}}
	if request.AlreadyRequested {
		result.Receipt.CompletionBlocked, result.Receipt.Duplicate = true, true
		result.Receipt.Text = "同一批里前面已经申请过一次收尾，本次未重复处理。"
		return result
	}
	result.Block = EvaluateCompletion(request.Facts)
	result.Receipt.CompletionBlocked = !result.Block.Final
	if result.Block.Final {
		return result
	}
	result.Receipt.Blockers = result.Block.Blockers
	if result.Block.Interjected {
		result.Receipt.RequiredAction = "answer_interjection"
		result.Receipt.Text = "用户刚发来插话，还没送进上下文；下一步会先按它处理，之后再申请收尾。"
		return result
	}
	attempt, exhausted := result.Next.NoteBlocked(result.Block.Fingerprint)
	result.Block.Attempt = attempt
	result.Receipt.Fingerprint = result.Block.Fingerprint
	result.Receipt.Attempt, result.Receipt.MaxAttempts = attempt, CompletionNudgeLimit
	result.Receipt.RequiredAction, result.Receipt.Exhausted = "resolve_blockers", exhausted
	text := CompletionBlockerText(result.Block)
	result.Receipt.Text = text + "；处理后再调用 finish_run。"
	result.Event = &CompletionEvent{Blockers: result.Block.Blockers, Attempt: attempt,
		MaxAttempts: result.Block.MaxAttempts, Fingerprint: result.Block.Fingerprint, Text: text + "；已将阻塞原因返回 Agent。"}
	return result
}
