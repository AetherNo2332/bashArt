package repository

import (
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// Deferred messages cannot start their own turn. Another admission activates
// the target; its normal checkpoint releases them into the durable queue.
func (r *Repository) releaseActivatedAgentMessages(userID, conversationID, latestID string) (bool, error) {
	result := r.db.Model(&model.AgentQueuedMessage{}).
		Where("user_id = ? AND conversation_id = ? AND status = ? AND mode = ? AND dispatch_parent_id <> ?", userID, conversationID, "queued", "deferred", latestID).
		Updates(map[string]any{"mode": "interject", "revision": gorm.Expr("revision + 1"), "updated_at": time.Now().UTC()})
	return result.RowsAffected > 0, result.Error
}
