package internal

import (
	"errors"
	"testing"

	"bashart/backend/capability/channeladmin/api"
)

func TestBounds(t *testing.T) {
	g, _ := New(Deps{})
	base := api.ChannelTransferFile{Format: api.FormatBashart, Version: api.TransferVersion}

	// too many channels
	base.Channels = make([]api.ChannelTransferChannel, api.MaxTransferChannels+1)
	for i := range base.Channels {
		base.Channels[i] = api.ChannelTransferChannel{Name: "c", BaseURL: "https://x", Models: []api.ChannelTransferModel{{ModelKey: "m", Capability: "text", Protocol: "p"}}}
	}
	base.Channels[0].Name = "a"
	base.Channels[1].Name = "b"
	// duplicate names would also fail; make all unique to isolate the count bound
	for i := range base.Channels {
		base.Channels[i].Name = string(rune('a'+i%26)) + "-" + string(rune('0'+i/26))
	}
	if err := g.ValidateEnvelope(base); !errors.Is(err, api.ErrInvalidTransfer) {
		t.Fatalf("channel count bound = %v", err)
	}

	// too many models
	one := api.ChannelTransferFile{
		Format: api.FormatBashart, Version: api.TransferVersion,
		Channels: []api.ChannelTransferChannel{{
			Name: "c", BaseURL: "https://x",
			Models: make([]api.ChannelTransferModel, api.MaxTransferModelsPerChannel+1),
		}},
	}
	for i := range one.Channels[0].Models {
		one.Channels[0].Models[i] = api.ChannelTransferModel{ModelKey: "m", Capability: "text", Protocol: "p"}
	}
	if err := g.ValidateEnvelope(one); !errors.Is(err, api.ErrInvalidTransfer) {
		t.Fatalf("model count bound = %v", err)
	}
}
