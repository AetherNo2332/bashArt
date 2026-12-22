package internal

import (
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

func key() []byte {
	out := make([]byte, 32)
	for i := range out {
		out[i] = byte(i * 7)
	}
	return out
}

func TestSeal_IsDeterministicAndAuthenticated(t *testing.T) {
	plain := Encode(Descriptor{ResourceID: "r", UserID: "u", ObjectKey: "o", Mode: "file", ExpiresAt: time.Unix(1_700_000_000, 0)})
	first, err := Seal(key(), plain)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	second, err := Seal(key(), plain)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if first != second {
		t.Fatal("seal is not deterministic")
	}
	if _, err := Open(key(), first); err != nil {
		t.Fatalf("open: %v", err)
	}
	other := key()
	other[0] ^= 0xff
	if _, err := Open(other, first); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("foreign key accepted: %v", err)
	}
	if _, err := Seal([]byte("short"), plain); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("short key accepted: %v", err)
	}
}

func TestEncodeDecode_TableDriven(t *testing.T) {
	at := time.Unix(1_700_000_000, 0).UTC()
	cases := []struct {
		name string
		in   Descriptor
		bad  bool
	}{
		{name: "round_trip", in: Descriptor{ResourceID: "r1", UserID: "u1", ObjectKey: "objects/u1/k", Mode: "playback", ExpiresAt: at}},
		{name: "empty_fields", in: Descriptor{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Decode(Encode(tc.in))
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			if got.ResourceID != tc.in.ResourceID || got.UserID != tc.in.UserID || got.ObjectKey != tc.in.ObjectKey {
				t.Fatalf("got = %+v", got)
			}
			if !got.ExpiresAt.Equal(tc.in.ExpiresAt) {
				t.Fatalf("expiry = %v, want %v", got.ExpiresAt, tc.in.ExpiresAt)
			}
		})
	}
	if _, err := Decode([]byte("only\x00three\x00fields")); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("short descriptor accepted: %v", err)
	}
	if _, err := Decode([]byte("a\x00b\x00c\x00d\x00notanumber")); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("bad expiry accepted: %v", err)
	}
}

func TestWindow_IsQuarterOfTheTTL(t *testing.T) {
	ttl := time.Hour
	now := time.Date(2026, 12, 14, 9, 7, 30, 0, time.UTC)
	start, expires := Window(now, ttl, 4)
	if !start.Equal(time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("start = %v", start)
	}
	if !expires.Equal(start.Add(ttl)) {
		t.Fatalf("expires = %v", expires)
	}
	// Every instant of one window maps to the same expiry.
	for _, offset := range []time.Duration{0, time.Second, 7*time.Minute + 29*time.Second} {
		_, other := Window(now.Add(offset), ttl, 4)
		if !other.Equal(expires) {
			t.Fatalf("window changed at +%v", offset)
		}
	}
	_, next := Window(now.Add(15*time.Minute), ttl, 4)
	if next.Equal(expires) {
		t.Fatal("next window shares the previous expiry")
	}
	if _, def := Window(now, 0, 0); def.IsZero() {
		t.Fatal("zero ttl/divisor did not fall back to defaults")
	}
}

func TestResolve_ThreeLevelFallback(t *testing.T) {
	cases := []struct {
		name    string
		storage Setting
		history Setting
		system  Setting
		want    Setting
		wantErr error
	}{
		{
			name:    "storage_setting_wins",
			storage: Setting{Bucket: "b1", Endpoint: "e1", CDNBaseURL: "c1"},
			system:  Setting{Bucket: "b1", Endpoint: "e1", CDNBaseURL: "c1"},
			want:    Setting{Bucket: "b1", Endpoint: "e1", CDNBaseURL: "c1"},
		},
		{
			name:    "history_is_second",
			history: Setting{Bucket: "b2", Endpoint: "e2", CDNBaseURL: "c2"},
			system:  Setting{Bucket: "b2", Endpoint: "e2", CDNBaseURL: "c2"},
			want:    Setting{Bucket: "b2", Endpoint: "e2", CDNBaseURL: "c2"},
		},
		{
			name:   "system_is_last",
			system: Setting{Bucket: "b3", Endpoint: "e3", CDNBaseURL: "c3"},
			want:   Setting{Bucket: "b3", Endpoint: "e3", CDNBaseURL: "c3"},
		},
		{
			name:    "location_mismatch_clears_cdn",
			storage: Setting{Bucket: "b1", Endpoint: "e1", CDNBaseURL: "c1"},
			system:  Setting{Bucket: "b3", Endpoint: "e3", CDNBaseURL: "c3"},
			want:    Setting{Bucket: "b1", Endpoint: "e1"},
		},
		{
			name:    "incomplete_setting_is_invalid",
			storage: Setting{Bucket: "b1"},
			wantErr: api.ErrInvalidInput,
		},
		{
			name:    "no_level_is_not_found",
			wantErr: api.ErrNotFound,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Resolve(tc.storage, tc.history, tc.system)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("want %v, got %v", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestURL_PrefersCDNAndRejectsIncomplete(t *testing.T) {
	got, err := URL(Setting{Bucket: "b", Endpoint: "https://oss/", CDNBaseURL: "https://cdn/", CDNAuthMode: "public"}, "/objects/k", "tok")
	if err != nil {
		t.Fatalf("url: %v", err)
	}
	if got != "https://cdn/objects/k?d=tok" {
		t.Fatalf("cdn url = %q", got)
	}
	got, err = URL(Setting{Bucket: "b", Endpoint: "https://oss"}, "objects/k", "tok")
	if err != nil {
		t.Fatalf("url: %v", err)
	}
	if got != "https://oss/b/objects/k?d=tok" {
		t.Fatalf("endpoint url = %q", got)
	}
	if _, err := URL(Setting{Bucket: "b"}, "objects/k", "tok"); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("missing endpoint accepted: %v", err)
	}
	if _, err := URL(Setting{Endpoint: "https://oss"}, "", "tok"); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("missing object key accepted: %v", err)
	}
}

func TestStoreError_WrapsOnce(t *testing.T) {
	if StoreError(nil) != nil {
		t.Fatal("nil wrapped")
	}
	wrapped := StoreError(errors.New("boom"))
	if !errors.Is(wrapped, api.ErrStoreUnavailable) {
		t.Fatalf("wrapped = %v", wrapped)
	}
}
