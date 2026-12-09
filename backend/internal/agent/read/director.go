package read

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var ErrDirectorRereadRequired = errors.New("director target must be read before mutation")

// RecordDirectorRead records scene-scoped facts. Other scenes and directory
// listings cannot authorize writes to a scene.
func RecordDirectorRead[V any](snapshots map[string]string, fields map[string]V) map[string]string {
	if any(fields["error"]) != nil {
		return snapshots
	}
	sceneID, hash := directorString(fields["sceneId"]), directorString(fields["sceneHash"])
	if scene, ok := any(fields["scene"]).(map[string]any); ok {
		sceneID, hash = directorString(scene["id"]), directorString(fields["snapshotHash"])
	}
	if sceneID == "" || hash == "" {
		return snapshots
	}
	if snapshots == nil {
		snapshots = map[string]string{}
	}
	snapshots["director:"+sceneID] = hash
	if nodeID := directorString(fields["nodeId"]); nodeID != "" {
		snapshots["director-node:"+nodeID] = sceneID
	}
	return snapshots
}

// DirectorCallWithRead injects only the target scene's recorded fact.
func DirectorCallWithRead(snapshots map[string]string, arguments string) (string, error) {
	var args map[string]any
	if json.Unmarshal([]byte(arguments), &args) != nil {
		return arguments, nil
	}
	action := directorString(args["action"])
	if action != "apply_patch" && action != "preview" {
		return arguments, nil
	}
	sceneID := directorString(args["sceneId"])
	if sceneID == "" {
		sceneID = snapshots["director-node:"+directorString(args["nodeId"])]
	}
	hash := snapshots["director:"+sceneID]
	if hash == "" {
		return arguments, ErrDirectorRereadRequired
	}
	args["expectedSceneHash"] = hash
	raw, err := json.Marshal(args)
	if err != nil {
		return arguments, err
	}
	return string(raw), nil
}

func directorString(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}
