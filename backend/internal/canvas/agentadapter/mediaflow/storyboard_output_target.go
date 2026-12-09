package mediaflow

import (
	"encoding/json"
	"fmt"
	agentruntime "yingce/backend/internal/agent/runtime"
	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	"yingce/backend/internal/kernel"
)

func StoryboardOutputTarget(document json.RawMessage, a Args, userID, seed string) (Args, error) {
	doc, err := object(document)
	if err != nil {
		return a, err
	}
	if a.StoryboardNodeID == "" {
		return a, nil
	}
	_, _, rows, err := storyboardagent.NodeFromDocument(doc, a.StoryboardNodeID)
	if err != nil {
		return a, err
	}
	index := -1
	for i, row := range rows {
		if text(row["id"]) == a.StoryboardRowID {
			index = i
			break
		}
	}
	if index < 0 {
		return a, kernel.BadAuthRequest("分镜行不存在")
	}
	row := rows[index]
	if a.NodeID == "" {
		a.NodeID = text(row[a.Mode+"NodeId"])
		if a.NodeID == "" {
			a.NodeID = agentruntime.ExecutionID(userID, "storyboard-output:"+a.StoryboardNodeID+":"+a.StoryboardRowID+":"+a.Mode+":"+seed)
		}
	}
	if a.Title == "" {
		a.Title = fmt.Sprintf("镜头 %v · %s", row["shotNumber"], map[string]string{"image": "关键帧", "video": "视频"}[a.Mode])
	}
	return a, nil
}
