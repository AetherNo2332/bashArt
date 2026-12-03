package app

import (
	"yingce/backend/internal/repository"
)

type cloudAgentRunScope struct {
	Workspace             *WorkspaceSnapshot
	Skills                []cloudAgentSkill
	ConversationID        string
	ParentID              string
	Prepared              *repository.CloudAgentAdmission
	PresetLookupSnapshots []cloudAgentSkill
	SkillMountParentID    string
	ConversationFacts     *cloudAgentConversationFacts
}
