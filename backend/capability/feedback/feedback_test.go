package feedback

import (
	"testing"

	"bashart/backend/capability/feedback/api/contracttest"
)

func TestFeedbackContract(t *testing.T) {
	contracttest.Run(t, func(deps contracttest.Deps) (contracttest.Contract, error) {
		return New(deps)
	})
}

func TestNew_ValidatesRequiredPorts(t *testing.T) {
	if _, err := New(contracttest.Deps{}); err == nil {
		t.Fatal("empty deps accepted")
	}
	if _, err := New(contracttest.Deps{Store: contracttest.NewMemoryStore()}); err == nil {
		t.Fatal("incomplete deps accepted")
	}
}
