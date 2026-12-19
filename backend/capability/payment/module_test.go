package payment_test

import (
	"errors"
	"testing"

	"bashart/backend/capability/payment"
	paymentapi "bashart/backend/capability/payment/api"
	paymentcontract "bashart/backend/capability/payment/api/contracttest"
)

// TestNew_RequiresTheAuditSink proves the aggregate refuses to be built without
// a governance sink: an administrator write must never run unaudited, so a
// missing Audit fails at wiring time instead of being skipped at write time.
func TestNew_RequiresTheAuditSink(t *testing.T) {
	deps, _ := paymentcontract.NewDeps()
	deps.Audit = nil
	if _, err := payment.New(deps); err == nil {
		t.Fatal("New accepted a nil Deps.Audit")
	} else if !errors.Is(err, paymentapi.ErrInvalidRequest) {
		t.Fatalf("err = %v, want ErrInvalidRequest", err)
	}
}

// TestModuleImplementsTheAdministratorWriteAxis pins the contract the HTTP
// surface and assembly rely on: the module root is the single implementation of
// api.AdminWrite, with no adapter in between.
func TestModuleImplementsTheAdministratorWriteAxis(t *testing.T) {
	deps, _ := paymentcontract.NewDeps()
	module, err := payment.New(deps)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	var _ paymentapi.AdminWrite = module
}
