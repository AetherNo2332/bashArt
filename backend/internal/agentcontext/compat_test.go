package agentcontext

import (
	"testing"

	agentctx "yingce/backend/internal/agent/context"
)

func TestCompatConstantsMatchOwningPackage(t *testing.T) {
	if Version != agentctx.Version || ThresholdBytes != agentctx.ThresholdBytes ||
		ThresholdHistoryMessages != agentctx.ThresholdHistoryMessages ||
		MaxCheckpointBytes != agentctx.MaxCheckpointBytes || Acknowledgement != agentctx.Acknowledgement {
		t.Fatal("compat constants drifted from internal/agent/context")
	}
}

func TestCompatForwardsCheckpointContract(t *testing.T) {
	checkpoint := Checkpoint{Version: Version, HistorySummary: "兼容检查点", CompactedTurnCount: 2}
	framed, err := Frame(checkpoint)
	if err != nil {
		t.Fatalf("Frame() failed: %v", err)
	}
	parsed, err := ParseFrame(framed)
	if err != nil {
		t.Fatalf("ParseFrame() failed: %v", err)
	}
	if parsed.HistorySummary != "兼容检查点" || parsed.CompactedTurnCount != 2 {
		t.Fatalf("compat checkpoint round trip = %+v", parsed)
	}
	if !ShouldCompact(ThresholdHistoryMessages, 1, ThresholdHistoryMessages, ThresholdBytes) {
		t.Fatal("compat ShouldCompact() no longer triggers on the default threshold")
	}
	if err := ValidateMessageCount(2, 2); err != nil {
		t.Fatalf("compat ValidateMessageCount() failed: %v", err)
	}
}
