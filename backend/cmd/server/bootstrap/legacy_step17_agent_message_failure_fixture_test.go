package bootstrap

import (
	"context"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/agent/message"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Observe the real owner's recovery write. No public-message policy is copied
// into app fixtures; unused persistence methods remain outside this probe.
func ownerFailureText(t *testing.T, cause error) string {
	t.Helper()
	if errors.Is(cause, repository.ErrInsufficientCredits) {
		cause = agentMessageFailureTestError{cause: cause}
	}
	fixture := &agentMessageFailureTestFixture{row: model.AgentQueuedMessage{
		ID: "failure-message", UserID: "failure-user", ConversationID: "failure-conversation",
		Status: "dispatching", DispatchToken: "failure-token", Revision: 1,
	}}
	runtime := message.New(fixture, fixture, fixture, fixture, func() (message.Policy, error) {
		return message.Policy{}, nil
	})
	if err := runtime.RecoverClaim(fixture.row, cause); err != nil {
		t.Fatal(err)
	}
	if !fixture.released {
		t.Fatal("message owner did not write a recovery receipt")
	}
	return fixture.text
}

// Match cmd classification while retaining the original cause and public text.
type agentMessageFailureTestError struct{ cause error }

func (e agentMessageFailureTestError) Error() string { return e.cause.Error() }
func (e agentMessageFailureTestError) Unwrap() error { return e.cause }
func (e agentMessageFailureTestError) Is(target error) bool {
	return target == message.ErrInsufficientCredits
}

type agentMessageFailureTestFixture struct {
	message.Store
	row      model.AgentQueuedMessage
	text     string
	released bool
}

func (f *agentMessageFailureTestFixture) WithAgentConversation(userID, conversationID string, fn func(message.Store, *model.AgentConversationQueue, *model.CloudAgentExecution) error) error {
	return fn(f, &model.AgentConversationQueue{}, &model.CloudAgentExecution{})
}
func (f *agentMessageFailureTestFixture) AgentQueuedMessage(userID, conversationID, id string) (*model.AgentQueuedMessage, error) {
	return &f.row, nil
}
func (f *agentMessageFailureTestFixture) SaveAgentConversationQueue(*model.AgentConversationQueue) error {
	return nil
}
func (f *agentMessageFailureTestFixture) InvalidateAgentMessageClaims(string, string) error {
	return nil
}
func (f *agentMessageFailureTestFixture) PrepareMessageRun(context.Context, string, message.Request, string, string) (message.Admission, error) {
	return message.Admission{}, message.ErrUnavailable
}
func (f *agentMessageFailureTestFixture) FrozenRunRequest(*model.CloudAgentExecution) (message.Request, error) {
	return message.Request{}, message.ErrUnavailable
}
func (f *agentMessageFailureTestFixture) NormalizeAgentRequestScope(string, *message.Request) error {
	return message.ErrUnavailable
}
func (f *agentMessageFailureTestFixture) AuthorizeMessage(string, message.Request) (string, error) {
	return "", message.ErrUnavailable
}
func (f *agentMessageFailureTestFixture) ValidateRequest(*message.Request, bool) error {
	return message.ErrUnavailable
}
func (f *agentMessageFailureTestFixture) GoLoop(func(context.Context)) bool { return false }
func (f *agentMessageFailureTestFixture) IsDraining() bool                  { return false }

func (f *agentMessageFailureTestFixture) ReleaseAgentMessageClaim(row *model.AgentQueuedMessage, text string, next *time.Time) error {
	f.text, f.released = text, true
	return nil
}

var _ message.Store = (*agentMessageFailureTestFixture)(nil)
var _ message.AdmissionPort = (*agentMessageFailureTestFixture)(nil)
var _ message.ScopePort = (*agentMessageFailureTestFixture)(nil)
var _ message.RuntimePort = (*agentMessageFailureTestFixture)(nil)
