package bootstrap

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider/videoprocessing"
	"yingce/backend/internal/repository"
)

// step15MediaTestRegistry adapts a fixed registry to the late-bound port.
type step15MediaTestRegistry struct{ registry *protocol.Registry }

func (r step15MediaTestRegistry) ProtocolRegistry() *protocol.Registry { return r.registry }

// prepare assigns ResourceService after newStep15MediaRuntime, so the probe
// must keep resolving it per call instead of capturing a nil instance.
func TestStep15MediaProbeResolvesResourcesPerCall(t *testing.T) {
	calls := 0
	probe := step15MediaProbe{resources: func() *resource.Service {
		calls++
		return nil
	}}
	if calls != 0 {
		t.Fatalf("resolver calls after construction = %d, want 0", calls)
	}
	if _, err := probe.ProbeStoredResourceMedia(context.Background(), &model.Resource{}); !errors.Is(err, billing.ErrMediaEstimatorUnavailable) {
		t.Fatalf("probe error = %v, want %v", err, billing.ErrMediaEstimatorUnavailable)
	}
	if calls != 1 {
		t.Fatalf("resolver calls after probe = %d, want 1", calls)
	}
}

func TestStep15MediaProbeWithoutResolverFailsClosed(t *testing.T) {
	if _, err := (step15MediaProbe{}).ProbeStoredResourceMedia(context.Background(), &model.Resource{}); !errors.Is(err, billing.ErrMediaEstimatorUnavailable) {
		t.Fatalf("probe error = %v, want %v", err, billing.ErrMediaEstimatorUnavailable)
	}
}

// prepare assigns ModelRuntime after newStep15MediaRuntime, so processing
// models must resolve it for every lookup and stay fail-closed when absent.
func TestStep15ProcessingModelsResolvesModelRuntimePerCall(t *testing.T) {
	adapter, err := protocol.LoadManifest([]byte(`{
		"apiVersion":"yingce.plugin/v2",
		"id":"step15-media-runtime","version":"1.0.0","name":"Step15 Media Runtime","author":"Test","documentation":"# Step15 Media Runtime",
		"contributes":{"providers":[{"id":"step15-processing","label":"Step15 Processing","kind":"processing","capabilities":["video"],"scopes":["canvas"],"create":{"method":"POST","path":"/tasks"},"response":{"taskIdPaths":["task_id"]}}]}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	registry, err := protocol.NewRegistry(adapter)
	if err != nil {
		t.Fatal(err)
	}

	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "step15-media-runtime.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.ChannelModel{}, &model.ChannelModelPriceTier{}); err != nil {
		t.Fatal(err)
	}
	repo := repository.New(db)
	row := model.ChannelModel{
		ID: "step15-processing-model", ChannelID: "step15-channel", ModelKey: "step15-processing",
		Protocol: model.ChannelInterfaceType(adapter.Metadata().ID), Enabled: true, PriceVersion: 1,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}

	calls := 0
	models := step15ProcessingModels{
		repo:         repo,
		registry:     step15MediaTestRegistry{registry: registry},
		modelRuntime: func() *logicalmodel.Runtime { calls++; return nil },
	}
	if calls != 0 {
		t.Fatalf("resolver calls after construction = %d, want 0", calls)
	}
	selected, err := models.ProcessingModel("step15-channel", "step15-processing")
	if calls != 1 {
		t.Fatalf("resolver calls after lookup = %d, want 1", calls)
	}
	if !errors.Is(err, videoprocessing.ErrRuntimeUnavailable) {
		t.Fatalf("lookup error = %v, want %v", err, videoprocessing.ErrRuntimeUnavailable)
	}
	if !selected.Processing || selected.ProtocolID != adapter.Metadata().ID {
		t.Fatalf("selected = %+v, want processing model %q", selected, adapter.Metadata().ID)
	}
}
