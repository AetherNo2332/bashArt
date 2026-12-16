package protocol

import (
	"testing"

	"bashart/backend/capability/protocol/api"
	"bashart/backend/capability/protocol/api/contracttest"
)

func TestProtocolContractThroughModule(t *testing.T) {
	contracttest.Run(t, New)
}

func TestModuleLoadsManifestThroughDeps(t *testing.T) {
	raw := []byte(`{"apiVersion":"bashart.protocol/v1","id":"manifest.text","version":"1","name":"Manifest Text","categories":["text"],"create":{"method":"POST","path":"/v1/chat"},"poll":{"method":"GET","path":"/v1/tasks/{{task_id}}"}}`)
	module, err := New(contracttest.DepsWithManifests([][]byte{raw}))
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if !module.IsCapability("manifest.text", api.CapabilityText) {
		t.Fatal("manifest adapter was not registered")
	}
	if _, err := New(contracttest.DepsWithManifests([][]byte{[]byte(`{`)})); err == nil {
		t.Fatal("malformed manifest accepted")
	}
}
