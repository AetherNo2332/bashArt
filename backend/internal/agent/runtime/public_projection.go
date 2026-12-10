package runtime

import "encoding/json"

func PublicSkill(raw json.RawMessage) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	delete(fields, "instruction")
	delete(fields, "files")
	delete(fields, "nativeFiles")
	return json.Marshal(fields)
}

type CreditOrder struct {
	Settled            bool
	ActualMicrocredits int64
}

func SpentCredits(spent float64, orders []CreditOrder, scale int64) float64 {
	for _, order := range orders {
		if order.Settled {
			spent += float64(order.ActualMicrocredits) / float64(scale)
		}
	}
	return spent
}
func ActiveRunMessage(taskID, draft, taskDraft string) map[string]string {
	if draft == "" {
		draft = taskDraft
	}
	if draft == "" {
		return nil
	}
	return map[string]string{"messageId": taskID, "text": draft}
}
