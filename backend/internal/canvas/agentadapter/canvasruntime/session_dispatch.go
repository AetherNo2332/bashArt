package canvasruntime

import (
	"encoding/json"
	"yingce/backend/internal/agent/receipt"
	"yingce/backend/internal/kernel"
)

// ServerTokenArgKeys excludes the command facade, whose server-side read ledger
// and revision CAS own freshness. Approval hashes never see injected tokens.
var ServerTokenArgKeys = map[string]string{
	"canvas_build_board": "snapshotHash", "canvas_bind_asset": "snapshotHash",
	"canvas_edit_batch_table": "snapshotHash", "canvas_undo": "snapshotHash",
	"canvas_redo": "snapshotHash", "canvas_arrange_nodes": "snapshotHash",
	"storyboard": "snapshotHash", "generate_media": "snapshotHash",
}

func CallWithServerToken(call Call, snapshots map[string]string) (Call, error) {
	key, needed := ServerTokenArgKeys[call.Function.Name]
	if !needed {
		return call, nil
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil || args == nil {
		return call, nil
	}
	if _, supplied := args[key]; supplied {
		return call, nil
	}
	tokenKey := receipt.TokenKeyName(key)
	if call.Function.Name == "generate_media" {
		tokenKey = "mediasnapshothash"
	}
	value := snapshots[tokenKey]
	if value == "" {
		return call, NewFieldArgumentError(NewArgumentError(kernel.BadAuthRequest(CloudAgentRereadTargetMessage)), "target", "reread_required")
	}
	args[key] = value
	raw, err := json.Marshal(args)
	if err != nil {
		return call, nil
	}
	call.Function.Arguments = string(raw)
	return call, nil
}

type SessionWriteTool uint8

const (
	NotWriteTool SessionWriteTool = iota
	WriteBuildBoard
	WriteOps
	WriteBind
	WriteHistory
	WriteDirector
	WriteArrange
	WriteTable
	WriteCharacter
	WriteShortplayAsset
	WriteFacade
)

func ClassifyWriteTool(name string, write bool) SessionWriteTool {
	switch name {
	case "canvas_build_board":
		return WriteBuildBoard
	case "canvas_apply_ops":
		return WriteOps
	case "canvas_bind_asset":
		return WriteBind
	case "canvas_undo", "canvas_redo":
		return WriteHistory
	case "director":
		if write {
			return WriteDirector
		}
	case "canvas_arrange_nodes":
		return WriteArrange
	case "canvas_edit_batch_table":
		return WriteTable
	case "canvas_create_character":
		return WriteCharacter
	case "shortplay_asset":
		return WriteShortplayAsset
	case "canvas":
		return WriteFacade
	}
	return NotWriteTool
}
