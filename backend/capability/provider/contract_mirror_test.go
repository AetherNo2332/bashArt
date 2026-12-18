package provider

import (
	"reflect"
	"testing"

	protocolapi "bashart/backend/capability/protocol/api"
	providerapi "bashart/backend/capability/provider/api"
)

// TestProviderContractMirrorsProtocolAPI locks the duplicated contract surface.
// capability/provider/api cannot alias capability/protocol/api (G2 forbids a
// capability api/ package from importing another capability's api/), so the
// provider root test keeps every mirrored type structurally identical.
func TestProviderContractMirrorsProtocolAPI(t *testing.T) {
	mirrored := []struct {
		name     string
		provider any
		protocol any
	}{
		{"Capability", providerapi.Capability(""), protocolapi.Capability("")},
		{"Surface", providerapi.Surface(""), protocolapi.Surface("")},
		{"Status", providerapi.Status(""), protocolapi.Status("")},
		{"MediaReference", providerapi.MediaReference{}, protocolapi.MediaReference{}},
		{"OutputOptions", providerapi.OutputOptions{}, protocolapi.OutputOptions{}},
		{"Message", providerapi.Message{}, protocolapi.Message{}},
		{"GenerationRequest", providerapi.GenerationRequest{}, protocolapi.GenerationRequest{}},
		{"RequestContext", providerapi.RequestContext{}, protocolapi.RequestContext{}},
		{"PollContext", providerapi.PollContext{}, protocolapi.PollContext{}},
		{"RequestFilePart", providerapi.RequestFilePart{}, protocolapi.RequestFilePart{}},
		{"RequestSpec", providerapi.RequestSpec{}, protocolapi.RequestSpec{}},
		{"Result", providerapi.Result{}, protocolapi.Result{}},
		{"CreateResult", providerapi.CreateResult{}, protocolapi.CreateResult{}},
		{"PollResult", providerapi.PollResult{}, protocolapi.PollResult{}},
		{"Metadata", providerapi.Metadata{}, protocolapi.Metadata{}},
		{"AgentRequestContext", providerapi.AgentRequestContext{}, protocolapi.AgentRequestContext{}},
		{"AgentResult", providerapi.AgentResult{}, protocolapi.AgentResult{}},
	}
	if len(mirrored) != 17 {
		t.Fatalf("mirrored type table has %d entries, want the full 17-type protocol contract", len(mirrored))
	}
	for _, entry := range mirrored {
		got := reflect.TypeOf(entry.provider)
		want := reflect.TypeOf(entry.protocol)
		if got != want {
			t.Fatalf("%s no longer mirrors protocol/api:\n provider: %v\n protocol: %v", entry.name, got, want)
		}
	}
}

func TestProviderContractConstantsMatchProtocolAPI(t *testing.T) {
	constants := []struct {
		name     string
		provider string
		protocol string
	}{
		{"CapabilityText", providerapi.CapabilityText, protocolapi.CapabilityText},
		{"CapabilityImage", providerapi.CapabilityImage, protocolapi.CapabilityImage},
		{"CapabilityVideo", providerapi.CapabilityVideo, protocolapi.CapabilityVideo},
		{"CapabilityAudio", providerapi.CapabilityAudio, protocolapi.CapabilityAudio},
		{"SurfaceAdminSystemChannel", providerapi.SurfaceAdminSystemChannel, protocolapi.SurfaceAdminSystemChannel},
		{"StatusPending", providerapi.StatusPending, protocolapi.StatusPending},
		{"StatusProcessing", providerapi.StatusProcessing, protocolapi.StatusProcessing},
		{"StatusSucceeded", providerapi.StatusSucceeded, protocolapi.StatusSucceeded},
		{"StatusFailed", providerapi.StatusFailed, protocolapi.StatusFailed},
		{"StatusCancelled", providerapi.StatusCancelled, protocolapi.StatusCancelled},
	}
	for _, entry := range constants {
		if entry.provider != entry.protocol {
			t.Errorf("%s: provider=%q protocol=%q", entry.name, entry.provider, entry.protocol)
		}
	}
}
