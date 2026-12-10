package bootstrap

import (
	"net/http"
	"testing"
)

func TestProviderRequestIsBillable(t *testing.T) {
	for _, tc := range []struct {
		method string
		kind   string
		want   bool
	}{
		{method: http.MethodPost, kind: "create", want: true},
		{method: http.MethodPost, kind: "cache-create", want: false},
		{method: http.MethodDelete, kind: "cache-delete", want: false},
		{method: http.MethodPost, kind: "cancel", want: false},
		{method: http.MethodGet, kind: "poll", want: false},
	} {
		t.Run(tc.method+"/"+tc.kind, func(t *testing.T) {
			if got := providerRequestIsBillable(tc.method, tc.kind); got != tc.want {
				t.Fatalf("providerRequestIsBillable(%q, %q) = %v, want %v", tc.method, tc.kind, got, tc.want)
			}
		})
	}
}
