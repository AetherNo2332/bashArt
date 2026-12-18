package delivery

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/mail/api"
)

type fakePorts struct {
	sendErr   error
	sendCalls int
	lastTo    string
	lastSubj  string
	lastBody  string
	logs      []api.EmailLog
	logErr    error
}

func (f *fakePorts) Send(_ context.Context, to, subject, body string) error {
	f.sendCalls++
	f.lastTo, f.lastSubj, f.lastBody = to, subject, body
	return f.sendErr
}

func (f *fakePorts) LogDelivery(_ context.Context, entry api.EmailLog) error {
	f.logs = append(f.logs, entry)
	return f.logErr
}

func fixedNow() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) }

func newDelivery(t *testing.T, ports Ports, idErr error) *T {
	t.Helper()
	d, err := New(Deps{
		Ports: ports,
		Now:   fixedNow,
		NewID: func() (string, error) {
			if idErr != nil {
				return "", idErr
			}
			return "log-1", nil
		},
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return d
}

func message() api.Delivery {
	return api.Delivery{
		UserID: "u1", Channel: "email", To: "alice@example.com",
		Template: "verify_email", Subject: "your code", Body: "code 123456",
	}
}

func TestDeliver_SendsOnceAndLogsSent(t *testing.T) {
	ports := &fakePorts{}
	if err := newDelivery(t, ports, nil).Deliver(context.Background(), message()); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	if ports.sendCalls != 1 || ports.lastTo != "alice@example.com" ||
		ports.lastSubj != "your code" || ports.lastBody != "code 123456" {
		t.Fatalf("send = calls %d to %q subject %q body %q", ports.sendCalls, ports.lastTo, ports.lastSubj, ports.lastBody)
	}
	if len(ports.logs) != 1 {
		t.Fatalf("logs = %d, want 1", len(ports.logs))
	}
	entry := ports.logs[0]
	if entry.ID != "log-1" || entry.UserID != "u1" || entry.ToAddress != "alice@example.com" ||
		entry.Template != "verify_email" || entry.Subject != "your code" ||
		entry.Status != "sent" || entry.Error != "" || !entry.CreatedAt.Equal(fixedNow()) {
		t.Fatalf("log entry = %+v", entry)
	}
}

func TestDeliver_SendFailureIsLoggedThenReportedAsUnavailable(t *testing.T) {
	ports := &fakePorts{sendErr: errors.New("smtp: 451")}
	err := newDelivery(t, ports, nil).Deliver(context.Background(), message())
	if !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("deliver error = %v, want api.ErrUnavailable", err)
	}
	if ports.sendCalls != 1 || len(ports.logs) != 1 {
		t.Fatalf("send calls = %d, logs = %d; want 1 and 1", ports.sendCalls, len(ports.logs))
	}
	if ports.logs[0].Status != "failed" || ports.logs[0].Error != "smtp: 451" {
		t.Fatalf("failed log entry = %+v", ports.logs[0])
	}
}

func TestDeliver_LogFailureAfterSuccessfulSendIsReported(t *testing.T) {
	ports := &fakePorts{logErr: errors.New("db down")}
	err := newDelivery(t, ports, nil).Deliver(context.Background(), message())
	if !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("deliver error = %v, want api.ErrUnavailable", err)
	}
	if ports.sendCalls != 1 || len(ports.logs) != 1 {
		t.Fatalf("send calls = %d, logs = %d; want 1 and 1", ports.sendCalls, len(ports.logs))
	}
}

func TestDeliver_IDFailureSkipsTheLogWrite(t *testing.T) {
	ports := &fakePorts{}
	err := newDelivery(t, ports, errors.New("id source down")).Deliver(context.Background(), message())
	if !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("deliver error = %v, want api.ErrUnavailable", err)
	}
	if ports.sendCalls != 1 || len(ports.logs) != 0 {
		t.Fatalf("send calls = %d, logs = %d; want 1 and 0", ports.sendCalls, len(ports.logs))
	}
}

func TestNew_RequiresEveryPort(t *testing.T) {
	if _, err := New(Deps{}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("empty deps accepted: %v", err)
	}
	if _, err := New(Deps{Ports: &fakePorts{}, Now: fixedNow}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing NewID accepted: %v", err)
	}
	if _, err := New(Deps{Ports: &fakePorts{}, NewID: func() (string, error) { return "id", nil }}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing Now accepted: %v", err)
	}
}