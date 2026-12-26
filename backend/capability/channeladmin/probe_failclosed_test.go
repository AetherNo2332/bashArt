package channeladmin

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/channeladmin/api/contracttest"
)

// The probe port is deliberately unwired in the current composition root. The
// module must report the classified unavailable error instead of inventing a
// successful probe result.
func TestTestChannelModelFailsClosedWithoutProbe(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	channel, err := module.CreateChannel(ctx, "admin", api.ChannelWrite{
		Name: "Primary", BaseURL: "https://api.example.com", APIKey: "k", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	model, err := module.SaveChannelModel(ctx, "admin", api.ChannelModelWrite{
		ChannelID: channel.ID, ModelKey: "video-1", Capability: "video", Protocol: "video.ark", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.TestChannelModel(ctx, "admin", model.ID); !errors.Is(err, api.ErrOutboundUnavailable) {
		t.Fatalf("probe without an injected UpstreamProbe = %v, want ErrOutboundUnavailable", err)
	}
}
