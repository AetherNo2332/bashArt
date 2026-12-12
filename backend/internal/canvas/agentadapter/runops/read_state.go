package runops

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
)

type CanvasPageRequest struct {
	Snapshot          CanvasReadSnapshot
	Args              CanvasStateReadArgs
	Depth             int
	Related           bool
	View, Connections string
}
type CanvasStatePort interface {
	ReadSnapshot(userID, canvasID string) (CanvasReadSnapshot, error)
	ReadPage(CanvasPageRequest, func(json.RawMessage, []string, bool)) (json.RawMessage, error)
	DeliveryRevisionRecorder
}
type CanvasStateResult struct{ Body, Ledger json.RawMessage }

func ReadCanvasState(port CanvasStatePort, userID, canvasID string, args CanvasStateReadArgs, ledger json.RawMessage) (CanvasStateResult, error) {
	var empty CanvasStateResult
	depth, related, err := CanvasStateDepth(args)
	if err != nil {
		return empty, err
	}
	read, err := canvasruntime.CloudAgentCanvasReadView(args.View, args.Connections, len(args.NodeIDs) > 0 || len(args.FocusNodeIDs) > 0, len(args.FocusNodeIDs) > 0)
	if err != nil {
		return empty, err
	}
	if missing(port) {
		return empty, ErrUnavailable
	}
	snapshot, err := port.ReadSnapshot(userID, canvasID)
	if err != nil {
		return empty, err
	}
	nodes := []DeliveredCanvasNode{}
	if related {
		depth = 0
	}
	if snapshot.OwnerID != userID || snapshot.CanvasID != canvasID || len(snapshot.Document) == 0 {
		return empty, ErrUnavailable
	}
	body, err := port.ReadPage(CanvasPageRequest{Snapshot: snapshot, Args: args, Depth: depth, Related: related, View: read.View, Connections: read.Connections}, func(node json.RawMessage, keys []string, whole bool) {
		nodes = append(nodes, DeliveredCanvasNode{Node: node, Keys: keys, Whole: whole})
	})
	if err != nil {
		return empty, err
	}
	ledger, err = RecordCanvasDelivery(ledger, CanvasDelivery{Document: snapshot.Document, Result: body, Revision: snapshot.Revision, Args: args, View: read.View, Connections: read.Connections, Nodes: nodes}, port)
	return CanvasStateResult{Body: body, Ledger: ledger}, err
}
func ValidateMediaVersionRead(args CanvasStateReadArgs) error {
	if len(args.NodeIDs) != 1 || len(args.FocusNodeIDs) != 0 || args.Depth != nil || args.Offset != 0 || args.ConnectionOffset != 0 || args.StoryboardOffset != 0 || args.IncludeRelated != nil || args.Connections != "" {
		return kernel.BadAuthRequest("media_versions 需要一个 nodeIds，不接收画布分页或连线参数")
	}
	return nil
}
