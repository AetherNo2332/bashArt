package task

import (
	"testing"

	"bashart/backend/capability/task/api/contracttest"
)

func TestTaskContractThroughModule(t *testing.T) {
	contracttest.Run(t, New)
}

func TestTaskOverviewContractThroughModule(t *testing.T) {
	contracttest.RunOverview(t, New)
}

func TestRootTypeForCapabilityNaming(t *testing.T) {
	if TypeForCapability("image") != "canvas_image" || TypeForCapability(" VIDEO ") != "canvas_video" {
		t.Fatal("task type naming drifted")
	}
	if TypeForCapability("custom") != "" {
		t.Fatal("unknown capability received a fabricated task type")
	}
}
