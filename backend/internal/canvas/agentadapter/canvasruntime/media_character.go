package canvasruntime

import (
	projectagent "yingce/backend/internal/project/agentadapter"
	"yingce/backend/internal/repository"
)

func cloudAgentCharacterSourceCandidates(view, doc map[string]any) {
	add := func(representation map[string]any) {
		if representation == nil || representation["sourceStatus"] != "unrecorded" {
			return
		}
		candidates := []string{}
		for _, node := range creationMaps(doc["nodes"]) {
			if stringValue(cloudAgentNodeMetadata(node)["storageKey"]) == "resource:"+stringValue(representation["resourceId"]) {
				candidates = append(candidates, stringValue(node["id"]))
			}
		}
		representation["sourceCandidates"] = candidates
	}
	for _, representation := range creationMaps(view["representations"]) {
		add(representation)
	}
	selected, _ := view["resolvedImage"].(map[string]any)
	add(selected)
}
func cloudAgentMediaReference(repo *repository.Repository, userID, projectID string, node map[string]any, host MediaCharacterHost) (map[string]any, string, error) {
	if !cloudAgentCharacterNode(node) {
		return cloudAgentReference(repo, userID, node)
	}
	character, err := projectagent.Resolve(repo, userID, mediaRaw(cloudAgentNodeMetadata(node)), host)
	if err != nil {
		return nil, "", err
	}
	ref, err := projectagent.ImageReference(repo, userID, stringValue(node["id"]), character)
	if err != nil {
		return nil, "", err
	}
	return mediaObject(ref), "referenceImages", nil
}
func cloudAgentMediaCharacters(repo *repository.Repository, userID, projectID string, doc map[string]any, args MediaDependencyInput, host MediaCharacterHost) (map[string]*projectagent.Character, error) {
	nodes, err := creationObjects(doc["nodes"])
	if err != nil {
		return nil, err
	}
	characters := map[string]*projectagent.Character{}
	for _, id := range append(append([]string{}, args.ReferenceNodeIDs...), args.SourceNodeID) {
		node := nodes[id]
		if node == nil || !cloudAgentCharacterNode(node) {
			continue
		}
		character, err := projectagent.Resolve(repo, userID, mediaRaw(cloudAgentNodeMetadata(node)), host)
		if err != nil {
			return nil, err
		}
		if id == args.SourceNodeID && character.Prompt() == "" {
			return nil, BadAuthRequest("角色卡还没有可用的文字设定，不能作为文本来源")
		}
		characters[id] = character
	}
	return characters, nil
}
