package adapters

import (
	"testing"
)

func TestCreativeModelsRequiresSource(t *testing.T) {
	if _, err := NewCreativeModels(nil).CreativeModelCatalog(nil); err == nil {
		t.Fatal("nil source accepted catalog request")
	}
	if _, err := NewCreativeModels(nil).CreativeDefaultVisionModels(); err == nil {
		t.Fatal("nil source accepted vision request")
	}
	if _, err := NewCreativeModels(nil).CreativeChannelMatches("cm", true); err == nil {
		t.Fatal("nil source accepted channel match")
	}
}
