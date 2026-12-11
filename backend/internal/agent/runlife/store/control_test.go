package store

import (
	"errors"
	"testing"

	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/model"
)

type typedControlCodecStub struct {
	decodeErr   error
	state       string
	encodeErr   error
	decodeCalls int
	encodeCalls int
	encoded     string
}

func (c *typedControlCodecStub) Decode(*model.CloudAgentExecution) (string, error) {
	c.decodeCalls++
	if c.decodeErr != nil {
		return "", c.decodeErr
	}
	return c.state, nil
}

func (c *typedControlCodecStub) Encode(_ *model.CloudAgentExecution, state *string) error {
	c.encodeCalls++
	c.encoded = *state
	return c.encodeErr
}

var _ runtime.CheckpointCodec[string] = (*typedControlCodecStub)(nil)
var _ ControlCodec = TypedControlCodec[string]{}

func TestTypedControlCodecDecodableProbesWithoutEncoding(t *testing.T) {
	failure := errors.New("damaged legacy checkpoint")
	broken := &typedControlCodecStub{decodeErr: failure}
	brokenAdapter := TypedControlCodec[string]{Codec: broken}
	if brokenAdapter.Decodable(&model.CloudAgentExecution{}) {
		t.Fatal("damaged legacy checkpoint was reported decodable")
	}
	if broken.decodeCalls != 1 || broken.encodeCalls != 0 {
		t.Fatalf("probe calls = decode %d, encode %d", broken.decodeCalls, broken.encodeCalls)
	}
	healthy := &typedControlCodecStub{state: "legacy"}
	healthyAdapter := TypedControlCodec[string]{Codec: healthy}
	if !healthyAdapter.Decodable(&model.CloudAgentExecution{}) {
		t.Fatal("healthy legacy checkpoint was reported undecodable")
	}
	if healthy.decodeCalls != 1 || healthy.encodeCalls != 0 {
		t.Fatalf("probe calls = decode %d, encode %d", healthy.decodeCalls, healthy.encodeCalls)
	}
}

func TestTypedControlCodecUpgradeReDecodesAndEncodes(t *testing.T) {
	codec := &typedControlCodecStub{state: "legacy"}
	adapter := TypedControlCodec[string]{Codec: codec}
	if !adapter.Decodable(&model.CloudAgentExecution{}) {
		t.Fatal("healthy legacy checkpoint was reported undecodable")
	}
	if err := adapter.Upgrade(&model.CloudAgentExecution{}); err != nil {
		t.Fatal(err)
	}
	if codec.decodeCalls != 2 {
		t.Fatalf("upgrade reused %d decode calls", codec.decodeCalls)
	}
	if codec.encodeCalls != 1 || codec.encoded != "legacy" {
		t.Fatalf("upgrade calls = %d, state = %q", codec.encodeCalls, codec.encoded)
	}
}

func TestTypedControlCodecUpgradeSkipsEncodeOnDecodeFailure(t *testing.T) {
	failure := errors.New("damaged legacy checkpoint")
	codec := &typedControlCodecStub{decodeErr: failure}
	adapter := TypedControlCodec[string]{Codec: codec}
	if err := adapter.Upgrade(&model.CloudAgentExecution{}); !errors.Is(err, failure) {
		t.Fatalf("upgrade error = %v", err)
	}
	if codec.encodeCalls != 0 {
		t.Fatalf("failed upgrade encoded %d times", codec.encodeCalls)
	}
}
