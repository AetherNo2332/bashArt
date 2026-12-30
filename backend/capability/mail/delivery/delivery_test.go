package delivery

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/mail/api"
	mailmodel "bashart/backend/foundation/mail"
)

type fakeLog struct {
	logs []api.EmailLog
	err  error
}

func (f *fakeLog) LogDelivery(_ context.Context, entry api.EmailLog) error {
	f.logs = append(f.logs, entry)
	return f.err
}

type fakeSender struct {
	calls    int
	lastTo   string
	lastSubj string
	lastBody string
	err      error
	advance  time.Duration
	now      *time.Time
}

func (f *fakeSender) Send(_ context.Context, to, subject, body string) error {
	f.calls++
	f.lastTo, f.lastSubj, f.lastBody = to, subject, body
	if f.now != nil && f.advance != 0 {
		*f.now = f.now.Add(f.advance)
	}
	return f.err
}

func fixedNow() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) }

func newDelivery(t *testing.T, log Ports, idErr error) *T {
	t.Helper()
	d, err := New(Deps{
		Ports: log,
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
		Template: api.PurposeVerifyEmail, Subject: "your code", Body: "code 123456",
	}
}

func TestDeliver_SendsOnceAndLogsSentWithStageHostAndDuration(t *testing.T) {
	now := fixedNow()
	log := &fakeLog{}
	sender := &fakeSender{advance: 37 * time.Millisecond, now: &now}
	d, err := New(Deps{
		Ports: log,
		Now:   func() time.Time { return now },
		NewID: func() (string, error) { return "log-1", nil },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := d.Deliver(context.Background(), sender, "smtp.example.com", message()); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	if sender.calls != 1 || sender.lastTo != "alice@example.com" ||
		sender.lastSubj != "your code" || sender.lastBody != "code 123456" {
		t.Fatalf("send = calls %d to %q subject %q body %q", sender.calls, sender.lastTo, sender.lastSubj, sender.lastBody)
	}
	if len(log.logs) != 1 {
		t.Fatalf("logs = %d, want 1", len(log.logs))
	}
	entry := log.logs[0]
	if entry.ID != "log-1" || entry.UserID != "u1" || entry.ToAddress != "alice@example.com" ||
		entry.Template != api.PurposeVerifyEmail || entry.Subject != "your code" ||
		entry.Status != api.StatusSent || entry.Error != "" || !entry.CreatedAt.Equal(fixedNow().Add(37*time.Millisecond)) {
		t.Fatalf("log entry = %+v", entry)
	}
	if entry.Stage != mailmodel.StageComplete {
		t.Fatalf("success stage = %q, want %q", entry.Stage, mailmodel.StageComplete)
	}
	if entry.DurationMS != 37 {
		t.Fatalf("duration_ms = %d, want 37", entry.DurationMS)
	}
	if entry.SMTPHost != "smtp.example.com" {
		t.Fatalf("smtp_host = %q, want the targeted host", entry.SMTPHost)
	}
}

func TestDeliver_SendFailureRecordsTheFailedStageAndIsReportedUnavailable(t *testing.T) {
	log := &fakeLog{}
	sender := &fakeSender{err: &mailmodel.SendError{Stage: mailmodel.StageAuth, Err: errors.New("smtp: 451")}}
	if err := newDelivery(t, log, nil).Deliver(context.Background(), sender, "smtp.example.com", message()); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("deliver error = %v, want api.ErrUnavailable", err)
	}
	if sender.calls != 1 || len(log.logs) != 1 {
		t.Fatalf("send calls = %d, logs = %d; want 1 and 1", sender.calls, len(log.logs))
	}
	entry := log.logs[0]
	if entry.Status != api.StatusFailed || entry.Error != "smtp: 451" || entry.Reason != "smtp: 451" {
		t.Fatalf("failed log entry = %+v", entry)
	}
	if entry.Stage != mailmodel.StageAuth {
		t.Fatalf("failed stage = %q, want %q", entry.Stage, mailmodel.StageAuth)
	}
	if entry.SMTPHost != "smtp.example.com" {
		t.Fatalf("smtp_host = %q", entry.SMTPHost)
	}
}

func TestDeliver_UntaggedSendErrorFallsBackToTheSendStage(t *testing.T) {
	log := &fakeLog{}
	sender := &fakeSender{err: errors.New("transport broke")}
	if err := newDelivery(t, log, nil).Deliver(context.Background(), sender, "smtp.example.com", message()); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("deliver error = %v", err)
	}
	if log.logs[0].Stage != mailmodel.StageSend {
		t.Fatalf("fallback stage = %q, want %q", log.logs[0].Stage, mailmodel.StageSend)
	}
}

func TestDeliver_NilSenderFailsClosedWithoutLogging(t *testing.T) {
	log := &fakeLog{}
	if err := newDelivery(t, log, nil).Deliver(context.Background(), nil, "smtp.example.com", message()); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("deliver error = %v, want api.ErrUnavailable", err)
	}
	if len(log.logs) != 0 {
		t.Fatalf("nil sender wrote %d log rows", len(log.logs))
	}
}

func TestDeliver_LogFailureAfterSuccessfulSendIsReported(t *testing.T) {
	log := &fakeLog{err: errors.New("db down")}
	sender := &fakeSender{}
	err := newDelivery(t, log, nil).Deliver(context.Background(), sender, "smtp.example.com", message())
	if !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("deliver error = %v, want api.ErrUnavailable", err)
	}
	if sender.calls != 1 || len(log.logs) != 1 {
		t.Fatalf("send calls = %d, logs = %d; want 1 and 1", sender.calls, len(log.logs))
	}
}

func TestDeliver_IDFailureSkipsTheLogWrite(t *testing.T) {
	log := &fakeLog{}
	sender := &fakeSender{}
	err := newDelivery(t, log, errors.New("id source down")).Deliver(context.Background(), sender, "smtp.example.com", message())
	if !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("deliver error = %v, want api.ErrUnavailable", err)
	}
	if sender.calls != 1 || len(log.logs) != 0 {
		t.Fatalf("send calls = %d, logs = %d; want 1 and 0", sender.calls, len(log.logs))
	}
}

func TestNew_RequiresEveryPort(t *testing.T) {
	if _, err := New(Deps{}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("empty deps accepted: %v", err)
	}
	if _, err := New(Deps{Ports: &fakeLog{}, Now: fixedNow}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing NewID accepted: %v", err)
	}
	if _, err := New(Deps{Ports: &fakeLog{}, NewID: func() (string, error) { return "id", nil }}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing Now accepted: %v", err)
	}
}
