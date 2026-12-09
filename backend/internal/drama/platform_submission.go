package drama

import (
	"fmt"
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func PlatformJobIdentity(projectID string, job *model.DramaJob, settled int64) (cp.BusinessRef, string) {
	business := cp.BusinessRef{Application: "drama", ProjectID: projectID}
	if job == nil {
		return business, ""
	}
	operation := fmt.Sprintf("%s:%d", job.ID, settled)
	business.ObjectType, business.ObjectID, business.OperationID = job.Kind, kernel.FirstNonEmpty(job.ShotID, job.CastID, job.EpisodeID), operation
	return business, "drama:" + operation
}
