package runops

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	canvasapp "yingce/backend/internal/canvas/application"
)

type DeliveredCanvasNode struct {
	Node  json.RawMessage
	Keys  []string
	Whole bool
}
type CanvasDelivery struct {
	Document, Result  json.RawMessage
	Revision          int64
	Args              CanvasStateReadArgs
	View, Connections string
	Nodes             []DeliveredCanvasNode
}
type DeliveryRevisionRecorder interface {
	RecordDeliveryRevisions(json.RawMessage, []DeliveredCanvasNode) (json.RawMessage, error)
}

// RecordCanvasDelivery derives freshness solely from the snapshot actually
// delivered. The optional revision port observes those same nodes, never a new
// canvas read; partial projections cannot grant whole-canvas write authority.
func RecordCanvasDelivery(raw json.RawMessage, read CanvasDelivery, revisions DeliveryRevisionRecorder) (json.RawMessage, error) {
	var ledger *canvasruntime.CanvasReadLedger
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &ledger); err != nil {
			return nil, err
		}
	}
	next, err := recordCanvasDelivery(ledger, read, revisions)
	if err != nil {
		return nil, err
	}
	return json.Marshal(next)
}
func recordCanvasDelivery(ledger *canvasruntime.CanvasReadLedger, read CanvasDelivery, revisions DeliveryRevisionRecorder) (*canvasruntime.CanvasReadLedger, error) {
	var doc, body map[string]any
	if err := json.Unmarshal(read.Document, &doc); err != nil {
		return ledger, err
	}
	if err := json.Unmarshal(read.Result, &body); err != nil {
		return ledger, err
	}
	nodes := make([]map[string]any, 0, len(read.Nodes))
	for _, item := range read.Nodes {
		var node map[string]any
		if err := json.Unmarshal(item.Node, &node); err != nil {
			return ledger, err
		}
		nodes = append(nodes, node)
		ledger = canvasruntime.CloudAgentReadLedgerRecordFields(ledger, node, read.Revision, item.Keys)
		if item.Whole {
			ledger = canvasruntime.CloudAgentReadLedgerRecordNode(ledger, node, read.Revision)
		}
	}
	if !missing(revisions) {
		raw, err := json.Marshal(ledger)
		if err != nil {
			return ledger, err
		}
		raw, err = revisions.RecordDeliveryRevisions(raw, read.Nodes)
		if err != nil {
			return ledger, err
		}
		if err = json.Unmarshal(raw, &ledger); err != nil {
			return ledger, err
		}
	}
	incident := read.Connections == "incident" && body["hasMoreConnections"] != true && read.Args.ConnectionOffset == 0
	if incident {
		ids := map[string]bool{}
		for _, node := range nodes {
			ids[stringValue(node["id"])] = true
		}
		ledger = canvasruntime.CloudAgentReadLedgerRecordEdges(ledger, doc, read.Revision, ids)
	}
	total := len(deliveryMaps(doc["nodes"]))
	complete := read.View == "edit" && read.Args.Offset == 0 && body["hasMore"] != true && len(deliveryMaps(body["nodes"])) == total
	if complete {
		ledger = recordCanvasIDs(ledger, read.Document, read.Revision)
	}
	return recordWholeCanvasDelivery(ledger, read, doc, complete, total, incident), nil
}
func recordWholeCanvasDelivery(ledger *canvasruntime.CanvasReadLedger, read CanvasDelivery, doc map[string]any, complete bool, total int, incident bool) *canvasruntime.CanvasReadLedger {
	whole := complete && len(read.Nodes) == total
	for _, item := range read.Nodes {
		whole = whole && item.Whole
	}
	if whole && ledger != nil {
		indexed, err := deliveryIndex(doc["nodes"])
		if err == nil {
			if ledger.Globals == nil {
				ledger.Globals = map[string]string{}
			}
			ledger.Globals[canvasruntime.CloudAgentReadSetGlobalLayoutAll], _ = canvasruntime.CloudAgentReadSetGlobalHash(doc, canvasruntime.CloudAgentReadSetGlobalLayoutAll, indexed)
			ledger.AllEdges = incident
		}
	}
	return ledger
}
func RecordCanvasIDs(raw, document json.RawMessage, revision int64) (json.RawMessage, error) {
	var ledger *canvasruntime.CanvasReadLedger
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &ledger); err != nil {
			return nil, err
		}
	}
	return json.Marshal(recordCanvasIDs(ledger, document, revision))
}
func recordCanvasIDs(ledger *canvasruntime.CanvasReadLedger, document json.RawMessage, revision int64) *canvasruntime.CanvasReadLedger {
	var doc map[string]any
	if json.Unmarshal(document, &doc) != nil {
		return ledger
	}
	nodes, err := deliveryIndex(doc["nodes"])
	if err != nil {
		return ledger
	}
	if ledger == nil || ledger.Version != canvasruntime.CloudAgentReadFreshnessVersion {
		ledger = &canvasruntime.CanvasReadLedger{Version: canvasruntime.CloudAgentReadFreshnessVersion, Revision: revision, Partial: true}
	}
	if ledger.Globals == nil {
		ledger.Globals = map[string]string{}
	}
	ledger.Globals[canvasruntime.CloudAgentReadSetGlobalIDUniqueness], _ = canvasruntime.CloudAgentReadSetGlobalHash(doc, canvasruntime.CloudAgentReadSetGlobalIDUniqueness, nodes)
	return ledger
}
func deliveryMaps(value any) []map[string]any {
	rows := []map[string]any{}
	if values, ok := value.([]any); ok {
		for _, item := range values {
			if row, ok := item.(map[string]any); ok {
				rows = append(rows, row)
			}
		}
	}
	return rows
}
func deliveryIndex(value any) (map[string]map[string]any, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	// Validation of duplicate IDs and malformed entries is owned by the existing
	// canvas document codec rather than relaxed by the delivery projection.
	encoded, err := canvasapp.DomainObjects(raw)
	if err != nil {
		return nil, err
	}
	var nodes map[string]map[string]any
	err = json.Unmarshal(encoded, &nodes)
	return nodes, err
}
