package taskprincipal

import (
	"errors"
	"reflect"
	"testing"

	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
)

func TestResolveKeepsTaskPrincipalErrors(t *testing.T) {
	if _, err := Resolve(nil, "u"); err != identity.ErrTaskPrincipalUnavailable {
		t.Fatalf("missing reader = %v", err)
	}
	lookupErr := errors.New("lookup failed")
	for _, user := range []*model.User{nil, {ID: "u", Role: model.UserRoleUser, Status: model.UserStatusActive}} {
		_, err := Resolve(func(string) (*model.User, error) { return user, lookupErr }, "u")
		if err != identity.ErrTaskPrincipalAccount || errors.Is(err, lookupErr) {
			t.Fatalf("lookup error identity changed: %v", err)
		}
	}
	if _, err := Resolve(func(string) (*model.User, error) { return nil, nil }, "u"); err != identity.ErrTaskPrincipalAccount {
		t.Fatalf("nil account = %v", err)
	}
}

func TestResolveKeepsAccountValidationAndCapabilities(t *testing.T) {
	for _, user := range []model.User{
		{ID: "u", Role: model.UserRoleUser, Status: model.UserStatusActive},
		{ID: "a", Role: model.UserRoleAdmin, Status: model.UserStatusActive},
		{ID: "d", Role: model.UserRoleUser, Status: "disabled"},
		{ID: "r", Role: "unsupported", Status: model.UserStatusActive},
		{ID: "", Role: model.UserRoleUser, Status: model.UserStatusActive},
	} {
		t.Run(user.ID+":"+string(user.Role), func(t *testing.T) {
			facts, wantErr := modelaccess.AccountFacts(&user, modelaccess.DefaultCapabilities())
			var want identity.Principal
			if wantErr == nil {
				want, wantErr = authz.NewFactory().User(facts)
			}
			got, err := Resolve(func(id string) (*model.User, error) {
				if id != "lookup-key" {
					t.Fatalf("lookup id = %q", id)
				}
				return &user, nil
			}, "lookup-key")
			if err != wantErr || !reflect.DeepEqual(got, want) {
				t.Fatalf("principal/error = %+v, %v; want %+v, %v", got, err, want, wantErr)
			}
			if err == nil && (!got.HasCapability(identity.CapabilityRead) || !got.HasCapability(identity.CapabilityWrite) || got.HasCapability(identity.CapabilityAdmin)) {
				t.Fatalf("task capability defaults changed: %+v", got)
			}
		})
	}
}
