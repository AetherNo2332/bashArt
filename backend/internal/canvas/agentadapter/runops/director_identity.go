package runops

import (
	"fmt"
	agentruntime "yingce/backend/internal/agent/runtime"
)

func DirectorRequestID(userID, runID, batchTaskID string, step int, callID string) string {
	return "dpv_" + agentruntime.ExecutionID(userID, runID+":director-preview:"+batchTaskID+fmt.Sprintf(":%d:", step)+callID)[2:]
}
