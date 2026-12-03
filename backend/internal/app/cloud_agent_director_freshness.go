package app

import "encoding/json"

// Director scene facts are scoped by scene ID. A directory read or a read of
// another scene cannot authorize a mutation of this scene.
func cloudAgentRecordDirectorRead(state *cloudAgentRuntime, fields map[string]any) {
	if state == nil || fields["error"] != nil {
		return
	}
	sceneID, hash := stringValue(fields["sceneId"]), stringValue(fields["sceneHash"])
	if scene, ok := fields["scene"].(map[string]any); ok {
		sceneID, hash = stringValue(scene["id"]), stringValue(fields["snapshotHash"])
	}
	if sceneID == "" || hash == "" {
		return
	}
	if state.ServerSnapshotHashes == nil {
		state.ServerSnapshotHashes = map[string]string{}
	}
	state.ServerSnapshotHashes["director:"+sceneID] = hash
	if nodeID := stringValue(fields["nodeId"]); nodeID != "" {
		state.ServerSnapshotHashes["director-node:"+nodeID] = sceneID
	}
}

func cloudAgentDirectorCallWithRead(state *cloudAgentRuntime, call cloudAgentCall) (cloudAgentCall, error) {
	var args map[string]any
	if json.Unmarshal([]byte(call.Function.Arguments), &args) != nil {
		return call, nil
	}
	action := stringValue(args["action"])
	if action != "apply_patch" && action != "preview" {
		return call, nil
	}
	sceneID := stringValue(args["sceneId"])
	if sceneID == "" {
		sceneID = state.ServerSnapshotHashes["director-node:"+stringValue(args["nodeId"])]
	}
	hash := state.ServerSnapshotHashes["director:"+sceneID]
	if hash == "" {
		return call, cloudAgentFieldError("target", "reread_required", cloudAgentRereadTargetMessage)
	}
	args["expectedSceneHash"] = hash
	raw, err := json.Marshal(args)
	if err != nil {
		return call, err
	}
	call.Function.Arguments = string(raw)
	return call, nil
}
