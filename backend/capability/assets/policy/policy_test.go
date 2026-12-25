package policy

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/policy/internal"
)

func intPtr(v int) *int { return &v }

// TestDefaultPolicyMatchesLegacyCaliber pins the built-in defaults to the legacy
// runtime_policy storage/resource figures so an unpinned deployment behaves as
// before.
func TestDefaultPolicyMatchesLegacyCaliber(t *testing.T) {
	doc := DefaultPolicy()
	cases := []struct {
		name string
		got  int
		want int
	}{
		{"transfer timeout", doc.TransferTimeoutSeconds, 120},
		{"access url ttl", doc.AccessURLTTLSeconds, 14_400},
		{"provider access url ttl", doc.ProviderAccessURLTTLSeconds, 14_400},
		{"non-seekable buffer", doc.NonSeekableBufferMB, 64},
		{"error body", doc.ErrorBodyKB, 1},
	}
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Fatalf("%s = %d, want %d", tc.name, tc.got, tc.want)
		}
	}
	if doc.TransferTimeoutSeconds != api.DefaultTransferTimeoutSeconds ||
		doc.AccessURLTTLSeconds != api.DefaultAccessURLTTLSeconds ||
		doc.ProviderAccessURLTTLSeconds != api.DefaultProviderAccessURLTTLSeconds ||
		doc.NonSeekableBufferMB != api.DefaultNonSeekableBufferMB ||
		doc.ErrorBodyKB != api.DefaultErrorBodyKB {
		t.Fatalf("default doc drifts from api constants: %+v", doc)
	}
	if doc.RecycleBinRetentionDays == nil {
		t.Fatal("default recycle retention is nil")
	}
	if *doc.RecycleBinRetentionDays != 30 {
		t.Fatalf("recycle retention = %d, want 30", *doc.RecycleBinRetentionDays)
	}
	if *doc.RecycleBinRetentionDays != api.DefaultRecycleBinRetentionDays {
		t.Fatalf("recycle retention = %d, want api constant %d", *doc.RecycleBinRetentionDays, api.DefaultRecycleBinRetentionDays)
	}
}

// TestResolveTranslations pins the unit conversions of every resolver,
// including the boundary values and absent/zero fallbacks.
func TestResolveTranslations(t *testing.T) {
	facade, err := New(Deps{})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	cases := []struct {
		name       string
		doc        api.AssetsPolicy
		wantTTL    time.Duration
		wantProv   time.Duration
		wantBuffer int64
		wantErr    int64
		wantDays   int
		wantKeep   time.Duration
	}{
		{
			name:       "defaults",
			doc:        DefaultPolicy(),
			wantTTL:    14_400 * time.Second,
			wantProv:   14_400 * time.Second,
			wantBuffer: 64 << 20,
			wantErr:    1 << 10,
			wantDays:   30,
			wantKeep:   30 * 24 * time.Hour,
		},
		{
			name: "minimums",
			doc: api.AssetsPolicy{
				TransferTimeoutSeconds:      10,
				AccessURLTTLSeconds:         60,
				ProviderAccessURLTTLSeconds: 300,
				NonSeekableBufferMB:         1,
				ErrorBodyKB:                 1,
				RecycleBinRetentionDays:     intPtr(0),
			},
			wantTTL:    60 * time.Second,
			wantProv:   300 * time.Second,
			wantBuffer: 1 << 20,
			wantErr:    1 << 10,
			wantDays:   0,
			wantKeep:   0,
		},
		{
			name: "maximums",
			doc: api.AssetsPolicy{
				TransferTimeoutSeconds:      3600,
				AccessURLTTLSeconds:         86_400,
				ProviderAccessURLTTLSeconds: 86_400,
				NonSeekableBufferMB:         999,
				ErrorBodyKB:                 1024,
				RecycleBinRetentionDays:     intPtr(365),
			},
			wantTTL:    86_400 * time.Second,
			wantProv:   86_400 * time.Second,
			wantBuffer: 999 << 20,
			wantErr:    1024 << 10,
			wantDays:   365,
			wantKeep:   365 * 24 * time.Hour,
		},
		{
			name:       "zero_tree_falls_back",
			doc:        api.AssetsPolicy{},
			wantTTL:    14_400 * time.Second,
			wantProv:   14_400 * time.Second,
			wantBuffer: 64 << 20,
			wantErr:    1 << 10,
			wantDays:   30,
			wantKeep:   30 * 24 * time.Hour,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := facade.AccessURLTTL(tc.doc); got != tc.wantTTL {
				t.Fatalf("access ttl = %v, want %v", got, tc.wantTTL)
			}
			if got := facade.ProviderAccessURLTTL(tc.doc); got != tc.wantProv {
				t.Fatalf("provider ttl = %v, want %v", got, tc.wantProv)
			}
			if got := facade.NonSeekableBufferBytes(tc.doc); got != tc.wantBuffer {
				t.Fatalf("buffer bytes = %d, want %d", got, tc.wantBuffer)
			}
			if got := facade.ErrorBodyBytes(tc.doc); got != tc.wantErr {
				t.Fatalf("error body bytes = %d, want %d", got, tc.wantErr)
			}
			if got := facade.RecycleBinRetentionDays(tc.doc); got != tc.wantDays {
				t.Fatalf("retention days = %d, want %d", got, tc.wantDays)
			}
			if got := facade.RecycleBinRetention(tc.doc); got != tc.wantKeep {
				t.Fatalf("retention = %v, want %v", got, tc.wantKeep)
			}
			if tc.name == "minimums" || tc.name == "maximums" {
				wantTimeout := time.Duration(tc.doc.TransferTimeoutSeconds) * time.Second
				if got := facade.TransferTimeout(tc.doc); got != wantTimeout {
					t.Fatalf("transfer timeout = %v, want %v", got, wantTimeout)
				}
			}
		})
	}
	if got := facade.TransferTimeout(api.AssetsPolicy{}); got != 120*time.Second {
		t.Fatalf("zero transfer timeout = %v, want 120s", got)
	}
}

// TestNormalizeFillsAndClamps pins the forgiving read-side normalization: zero
// and out-of-range values clamp to the default or ceiling; an explicit zero
// recycle retention is preserved.
func TestNormalizeFillsAndClamps(t *testing.T) {
	cases := []struct {
		name string
		in   api.AssetsPolicy
		want api.AssetsPolicy
	}{
		{
			name: "zero_tree",
			in:   api.AssetsPolicy{},
			want: api.AssetsPolicy{
				TransferTimeoutSeconds:      120,
				AccessURLTTLSeconds:         14_400,
				ProviderAccessURLTTLSeconds: 14_400,
				NonSeekableBufferMB:         64,
				ErrorBodyKB:                 1,
				RecycleBinRetentionDays:     intPtr(30),
			},
		},
		{
			name: "above_ceiling_clamps",
			in: api.AssetsPolicy{
				TransferTimeoutSeconds:      99_999,
				AccessURLTTLSeconds:         99_999,
				ProviderAccessURLTTLSeconds: 99_999,
				NonSeekableBufferMB:         99_999,
				ErrorBodyKB:                 99_999,
				RecycleBinRetentionDays:     intPtr(99_999),
			},
			want: api.AssetsPolicy{
				TransferTimeoutSeconds:      3600,
				AccessURLTTLSeconds:         86_400,
				ProviderAccessURLTTLSeconds: 86_400,
				NonSeekableBufferMB:         999,
				ErrorBodyKB:                 1024,
				RecycleBinRetentionDays:     intPtr(365),
			},
		},
		{
			name: "negative_recycle_falls_back",
			in:   api.AssetsPolicy{RecycleBinRetentionDays: intPtr(-1)},
			want: api.AssetsPolicy{
				TransferTimeoutSeconds:      120,
				AccessURLTTLSeconds:         14_400,
				ProviderAccessURLTTLSeconds: 14_400,
				NonSeekableBufferMB:         64,
				ErrorBodyKB:                 1,
				RecycleBinRetentionDays:     intPtr(30),
			},
		},
		{
			name: "explicit_zero_recycle_kept",
			in: api.AssetsPolicy{
				TransferTimeoutSeconds:      120,
				AccessURLTTLSeconds:         14_400,
				ProviderAccessURLTTLSeconds: 14_400,
				NonSeekableBufferMB:         64,
				ErrorBodyKB:                 1,
				RecycleBinRetentionDays:     intPtr(0),
			},
			want: api.AssetsPolicy{
				TransferTimeoutSeconds:      120,
				AccessURLTTLSeconds:         14_400,
				ProviderAccessURLTTLSeconds: 14_400,
				NonSeekableBufferMB:         64,
				ErrorBodyKB:                 1,
				RecycleBinRetentionDays:     intPtr(0),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizePolicy(tc.in)
			if got.RecycleBinRetentionDays == nil || tc.want.RecycleBinRetentionDays == nil ||
				*got.RecycleBinRetentionDays != *tc.want.RecycleBinRetentionDays {
				t.Fatalf("recycle = %v, want %v", got.RecycleBinRetentionDays, tc.want.RecycleBinRetentionDays)
			}
			got.RecycleBinRetentionDays = nil
			tc.want.RecycleBinRetentionDays = nil
			if got != tc.want {
				t.Fatalf("normalize = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestValidateRanges is table-driven: every field has a too-low and too-high
// case; nil recycle retention is accepted; explicit 0 and 365 are accepted.
func TestValidateRanges(t *testing.T) {
	valid := func() api.AssetsPolicy {
		return api.AssetsPolicy{
			TransferTimeoutSeconds:      120,
			AccessURLTTLSeconds:         14_400,
			ProviderAccessURLTTLSeconds: 14_400,
			NonSeekableBufferMB:         64,
			ErrorBodyKB:                 1,
			RecycleBinRetentionDays:     intPtr(30),
		}
	}
	cases := []struct {
		name   string
		mutate func(*api.AssetsPolicy)
		valid  bool
	}{
		{"baseline", func(*api.AssetsPolicy) {}, true},
		{"nil_recycle_ok", func(p *api.AssetsPolicy) { p.RecycleBinRetentionDays = nil }, true},
		{"recycle_zero_ok", func(p *api.AssetsPolicy) { p.RecycleBinRetentionDays = intPtr(0) }, true},
		{"recycle_max_ok", func(p *api.AssetsPolicy) { p.RecycleBinRetentionDays = intPtr(365) }, true},
		{"transfer_low", func(p *api.AssetsPolicy) { p.TransferTimeoutSeconds = 9 }, false},
		{"transfer_high", func(p *api.AssetsPolicy) { p.TransferTimeoutSeconds = 3601 }, false},
		{"access_low", func(p *api.AssetsPolicy) { p.AccessURLTTLSeconds = 59 }, false},
		{"access_high", func(p *api.AssetsPolicy) { p.AccessURLTTLSeconds = 86_401 }, false},
		{"provider_low", func(p *api.AssetsPolicy) { p.ProviderAccessURLTTLSeconds = 299 }, false},
		{"provider_high", func(p *api.AssetsPolicy) { p.ProviderAccessURLTTLSeconds = 86_401 }, false},
		{"buffer_low", func(p *api.AssetsPolicy) { p.NonSeekableBufferMB = 0 }, false},
		{"buffer_high", func(p *api.AssetsPolicy) { p.NonSeekableBufferMB = 1000 }, false},
		{"error_low", func(p *api.AssetsPolicy) { p.ErrorBodyKB = 0 }, false},
		{"error_high", func(p *api.AssetsPolicy) { p.ErrorBodyKB = 1025 }, false},
		{"recycle_low", func(p *api.AssetsPolicy) { p.RecycleBinRetentionDays = intPtr(-1) }, false},
		{"recycle_high", func(p *api.AssetsPolicy) { p.RecycleBinRetentionDays = intPtr(366) }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := valid()
			tc.mutate(&doc)
			err := validatePolicy(doc)
			if tc.valid {
				if err != nil {
					t.Fatalf("validate = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, api.ErrInvalidPolicy) {
				t.Fatalf("validate = %v, want ErrInvalidPolicy", err)
			}
		})
	}
}

// TestPolicyFallsBackToDefaultWhenStoreAbsentOrFailing proves a nil store and a
// store error both serve the built-in default at revision 0, while a stored row
// is normalized and returned with its revision.
func TestPolicyFallsBackToDefaultWhenStoreAbsentOrFailing(t *testing.T) {
	ctx := context.Background()

	nilFacade, err := New(Deps{})
	if err != nil {
		t.Fatalf("new nil store: %v", err)
	}
	doc, rev, err := nilFacade.Policy(ctx)
	if err != nil || rev != 0 || doc.TransferTimeoutSeconds != 120 || doc.RecycleBinRetentionDays == nil || *doc.RecycleBinRetentionDays != 30 {
		t.Fatalf("nil store policy = (%+v, %d, %v)", doc, rev, err)
	}
	if _, err := nilFacade.SavePolicy(ctx, "admin", DefaultPolicy(), 0); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("save nil store = %v, want ErrStoreUnavailable", err)
	}
	if _, err := nilFacade.ResetPolicy(ctx, "admin", 0); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("reset nil store = %v, want ErrStoreUnavailable", err)
	}

	broken, err := New(Deps{Store: &fakeStore{loadErr: errors.New("db down")}})
	if err != nil {
		t.Fatalf("new broken store: %v", err)
	}
	doc, rev, err = broken.Policy(ctx)
	if err != nil || rev != 0 || doc.ErrorBodyKB != 1 {
		t.Fatalf("broken store policy = (%+v, %d, %v)", doc, rev, err)
	}

	stored := &fakeStore{doc: api.AssetsPolicy{
		TransferTimeoutSeconds:      300,
		AccessURLTTLSeconds:         7200,
		ProviderAccessURLTTLSeconds: 3600,
		NonSeekableBufferMB:         16,
		ErrorBodyKB:                 4,
		RecycleBinRetentionDays:     intPtr(0),
	}, rev: 7}
	facade, err := New(Deps{Store: stored})
	if err != nil {
		t.Fatalf("new stored: %v", err)
	}
	doc, rev, err = facade.Policy(ctx)
	if err != nil || rev != 7 || doc.TransferTimeoutSeconds != 300 || doc.RecycleBinRetentionDays == nil || *doc.RecycleBinRetentionDays != 0 {
		t.Fatalf("stored policy = (%+v, %d, %v)", doc, rev, err)
	}
}

// TestFacadeSaveAndReset exercises CAS persistence and revision propagation
// through the fake store, plus the guarantee that an invalid document never
// reaches the store.
func TestFacadeSaveAndReset(t *testing.T) {
	ctx := context.Background()
	store := &fakeStore{}
	facade, err := New(Deps{Store: store})
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	updated := DefaultPolicy()
	updated.TransferTimeoutSeconds = 600
	updated.RecycleBinRetentionDays = intPtr(0)
	rev, err := facade.SavePolicy(ctx, "admin", updated, 0)
	if err != nil || rev != 1 || store.rev != 1 {
		t.Fatalf("save = (%d, %v), store rev = %d", rev, err, store.rev)
	}
	if store.doc.TransferTimeoutSeconds != 600 || store.doc.RecycleBinRetentionDays == nil || *store.doc.RecycleBinRetentionDays != 0 {
		t.Fatalf("saved doc = %+v", store.doc)
	}

	invalid := DefaultPolicy()
	invalid.AccessURLTTLSeconds = 1
	if _, err := facade.SavePolicy(ctx, "admin", invalid, 1); !errors.Is(err, api.ErrInvalidPolicy) {
		t.Fatalf("invalid save = %v, want ErrInvalidPolicy", err)
	}
	if store.rev != 1 || store.saves != 1 {
		t.Fatalf("invalid save reached the store: rev = %d saves = %d", store.rev, store.saves)
	}

	rev, err = facade.ResetPolicy(ctx, "admin", 1)
	if err != nil || rev != 2 || store.rev != 2 {
		t.Fatalf("reset = (%d, %v), store rev = %d", rev, err, store.rev)
	}
	if store.doc.TransferTimeoutSeconds != 120 || store.doc.RecycleBinRetentionDays == nil || *store.doc.RecycleBinRetentionDays != 30 {
		t.Fatalf("reset doc = %+v", store.doc)
	}
}

// TestAssetsPolicyJSONShape pins the snake_case wire tags and the absent-vs-zero
// distinction of the recycle retention leaf.
func TestAssetsPolicyJSONShape(t *testing.T) {
	raw := `{"transfer_timeout_seconds":90,"access_url_ttl_seconds":120,"provider_access_url_ttl_seconds":300,"non_seekable_buffer_mb":8,"error_body_kb":2}`
	var doc api.AssetsPolicy
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if doc.TransferTimeoutSeconds != 90 || doc.AccessURLTTLSeconds != 120 || doc.ProviderAccessURLTTLSeconds != 300 ||
		doc.NonSeekableBufferMB != 8 || doc.ErrorBodyKB != 2 || doc.RecycleBinRetentionDays != nil {
		t.Fatalf("decoded = %+v", doc)
	}
	facade, err := New(Deps{})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if got := facade.RecycleBinRetentionDays(doc); got != 30 {
		t.Fatalf("absent recycle falls back to %d, want 30", got)
	}

	var keptZero api.AssetsPolicy
	if err := json.Unmarshal([]byte(`{"transfer_timeout_seconds":90,"access_url_ttl_seconds":120,"provider_access_url_ttl_seconds":300,"non_seekable_buffer_mb":8,"error_body_kb":2,"recycle_bin_retention_days":0}`), &keptZero); err != nil {
		t.Fatalf("unmarshal zero: %v", err)
	}
	if got := facade.RecycleBinRetentionDays(keptZero); got != 0 {
		t.Fatalf("explicit zero recycle = %d, want 0", got)
	}

	out, err := json.Marshal(DefaultPolicy())
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want := `{"transfer_timeout_seconds":120,"access_url_ttl_seconds":14400,"provider_access_url_ttl_seconds":14400,"non_seekable_buffer_mb":64,"error_body_kb":1,"recycle_bin_retention_days":30}`
	if string(out) != want {
		t.Fatalf("json = %s, want %s", out, want)
	}
}

func normalizePolicy(doc api.AssetsPolicy) api.AssetsPolicy { return internal.Normalize(doc) }

func validatePolicy(doc api.AssetsPolicy) error { return internal.Validate(doc) }

type fakeStore struct {
	doc     api.AssetsPolicy
	rev     int64
	loadErr error
	saveErr error
	saves   int
}

func (f *fakeStore) Load(context.Context) (api.AssetsPolicy, int64, error) {
	if f.loadErr != nil {
		return api.AssetsPolicy{}, 0, f.loadErr
	}
	return f.doc, f.rev, nil
}

func (f *fakeStore) Save(_ context.Context, _ string, doc api.AssetsPolicy, expected int64) (int64, error) {
	if f.saveErr != nil {
		return 0, f.saveErr
	}
	f.saves++
	f.doc = doc
	f.rev = expected + 1
	return f.rev, nil
}

func (f *fakeStore) Reset(_ context.Context, _ string, expected int64) (int64, error) {
	f.doc = DefaultPolicy()
	f.rev = expected + 1
	return f.rev, nil
}
