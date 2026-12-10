package mediaflow

import "encoding/json"

// CompactHistoricalToolReceipt removes obsolete read bodies while keeping
// observed node facts explicitly non-authoritative for future writes.
func CompactHistoricalToolReceipt(raw json.RawMessage) (json.RawMessage, bool, error) {
	message, err := object(raw)
	if err != nil {
		return nil, false, err
	}
	if !compactHistoricalToolMessage(message) {
		return raw, false, nil
	}
	updated, err := json.Marshal(message)
	return updated, err == nil, err
}
func compactHistoricalToolMessage(message map[string]any) bool {

	if stringValue(message["role"]) != "tool" {

		return false

	}

	var result map[string]any

	if json.Unmarshal([]byte(stringValue(message["content"])), &result) != nil || result["contextCompacted"] == true {

		return false

	}

	omitted := false

	if nodes, ok := result["nodes"].([]any); ok {

		if facts := cloudAgentCompactedNodeFacts(nodes); len(facts) > 0 {

			result["observedFacts"] = facts

		}

	}

	for _, key := range []string{"content", "nodes"} {

		if _, exists := result[key]; exists {

			delete(result, key)

			omitted = true

		}

	}

	if !omitted {

		return false

	}

	result["contextCompacted"] = true

	result["guidance"] = "历史读取正文已移出模型上下文；需要时重新读取。保留的历史状态不是当前状态，也不是执行授权，不得据此重复提交生成。"

	body, err := json.Marshal(result)

	if err != nil || len(body) >= len(stringValue(message["content"])) {

		return false

	}

	message["content"] = string(body)

	return true

}
func cloudAgentCompactedNodeFacts(nodes []any) []map[string]any {

	facts := make([]map[string]any, 0, len(nodes))

	for _, value := range nodes {

		if node, ok := value.(map[string]any); ok {

			fact := map[string]any{"nodeId": node["id"]}

			for _, key := range []string{"generation", "generationDraft", "outputReference"} {

				if value, exists := node[key]; exists {

					fact[key] = value

				}

			}

			if len(fact) > 1 {

				facts = append(facts, fact)

			}

		}

	}

	return facts

}
func CompactedNodeFacts(raw json.RawMessage) (json.RawMessage, error) {
	var nodes []any
	if err := json.Unmarshal(raw, &nodes); err != nil {
		return nil, err
	}
	return json.Marshal(cloudAgentCompactedNodeFacts(nodes))
}
