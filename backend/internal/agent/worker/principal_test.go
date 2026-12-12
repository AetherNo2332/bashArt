package worker

import (
	"errors"
	"testing"
)

func TestWorkerPrincipalFailsClosed(t *testing.T) {
	valid := Principal{WorkerID: "worker-one", UserID: "user", Owner: "worker-one:slot", RunID: "run", Epoch: 3}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid principal rejected: %v", err)
	}
	for name, principal := range map[string]Principal{
		"zero":                  {},
		"missing owner":         {WorkerID: "worker-one", UserID: "user", RunID: "run", Epoch: 3},
		"missing user":          {WorkerID: "worker-one", Owner: "worker-one:slot", RunID: "run", Epoch: 3},
		"missing run":           {WorkerID: "worker-one", UserID: "user", Owner: "worker-one:slot", Epoch: 3},
		"zero epoch":            {WorkerID: "worker-one", UserID: "user", Owner: "worker-one:slot", RunID: "run"},
		"owner of other worker": {WorkerID: "worker-one", UserID: "user", Owner: "worker-two:slot", RunID: "run", Epoch: 3},
	} {
		t.Run(name, func(t *testing.T) {
			if err := principal.Validate(); !errors.Is(err, ErrIncompletePrincipal) {
				t.Fatalf("principal error = %v", err)
			}
			if principal.Matches("user", "run", principal.Owner, principal.Epoch) {
				t.Fatal("invalid principal matched a lease")
			}
		})
	}
}

func TestWorkerPrincipalMatchesLease(t *testing.T) {
	principal := Principal{WorkerID: "worker-one", UserID: "user", Owner: "worker-one:slot", RunID: "run", Epoch: 3}
	if !principal.Matches("user", "run", "worker-one:slot", 3) {
		t.Fatal("matching lease rejected")
	}
	for _, test := range []struct {
		user, run, owner string
		epoch            int64
	}{
		{"other", "run", "worker-one:slot", 3},
		{"user", "other", "worker-one:slot", 3},
		{"user", "run", "worker-one:other", 3},
		{"user", "run", "worker-one:slot", 4},
	} {
		if principal.Matches(test.user, test.run, test.owner, test.epoch) {
			t.Fatalf("mismatched lease accepted: %+v", test)
		}
	}
}

func TestWorkerSigningKeyRejectsShort(t *testing.T) {
	if _, err := SigningKey("short"); !errors.Is(err, ErrInvalidSigningKey) {
		t.Fatalf("short key error = %v", err)
	}
	key := "k1234567890123456789012345678901"
	first, err := SigningKey(key)
	if err != nil || len(first) != len(key) {
		t.Fatalf("signing key = %q, %v", first, err)
	}
	first[0] = 'x'
	second, _ := SigningKey(key)
	if second[0] == 'x' {
		t.Fatal("SigningKey returned backing storage")
	}
}

func TestWorkerOwnerAndIDRules(t *testing.T) {
	if !ValidID("worker-one") || ValidID("") || ValidID("bad id") {
		t.Fatal("worker ID rules changed")
	}
	if !OwnsOwner("worker-one", "worker-one:slot") || OwnsOwner("worker-one", "worker-two:slot") {
		t.Fatal("owner binding rules changed")
	}
}
