package admin

import (
	"context"
	"testing"

	"bashart/backend/capability/affiliate/api"
)

// fakeProfiles is the faked Lookup/Binding subset of the affiliate-owned
// profile seam. The admin projection itself reads the profile through Reader;
// the seam is kept injectable so the wiring is proved by a fake, not a DB.
type fakeProfiles struct {
	lookupPromoter  string
	lookupBPS       int64
	bindingPromoter string
	bindingBPS      int64
	err             error
}

func (f *fakeProfiles) Lookup(_ context.Context, _ string) (string, int64, error) {
	return f.lookupPromoter, f.lookupBPS, f.err
}

func (f *fakeProfiles) Binding(_ context.Context, _ string) (string, int64, error) {
	return f.bindingPromoter, f.bindingBPS, f.err
}

type fakeReader struct {
	code       string
	bps        int64
	stats      api.ReferralStats
	profileErr error
	statsErr   error
}

func (f *fakeReader) ProfileByUserID(_ context.Context, _ string) (string, int64, error) {
	return f.code, f.bps, f.profileErr
}

func (f *fakeReader) Stats(_ context.Context, _ string) (api.ReferralStats, error) {
	return f.stats, f.statsErr
}

type fakePolicy struct {
	settings api.Settings
	err      error
}

func (f *fakePolicy) AffiliateSettings(_ context.Context) (api.Settings, error) {
	return f.settings, f.err
}

func newT(t *testing.T, reader reader, policy policy) *T {
	t.Helper()
	instance, err := New(Deps{
		Profiles: &fakeProfiles{},
		Reader:   reader,
		Policy:   policy,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return instance
}

func TestAdminPromoterNew_RequiresEveryPort(t *testing.T) {
	reader := &fakeReader{}
	policy := &fakePolicy{}
	for _, deps := range []Deps{
		{Reader: reader, Policy: policy},
		{Profiles: &fakeProfiles{}, Policy: policy},
		{Profiles: &fakeProfiles{}, Reader: reader},
	} {
		if _, err := New(deps); err == nil {
			t.Fatalf("New accepted an incomplete Deps: %+v", deps)
		}
	}
}
