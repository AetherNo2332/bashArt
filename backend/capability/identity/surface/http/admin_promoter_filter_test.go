package http

// HTTP parsing coverage for the optional promoter filter. The spy proves the
// parsed value reaches the capability unchanged and that an absent or unknown
// query value leaves the existing list behaviour intact.

import (
	"net/http"
	"testing"

	"bashart/backend/capability/identity/api"
)

func samePromoter(got, want *bool) bool {
	if got == nil || want == nil {
		return got == nil && want == nil
	}
	return *got == *want
}

func TestAdminUsersRoutes_PromoterQueryFilter(t *testing.T) {
	cases := []struct {
		name  string
		query string
		want  *bool
	}{
		{"true", "promoter=true", boolPointer(true)},
		{"false", "promoter=false", boolPointer(false)},
		{"missing", "", nil},
		{"illegal", "promoter=maybe", nil},
		{"empty", "promoter=", nil},
		{"numeric", "promoter=1", nil},
		{"wrong case", "promoter=TRUE", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spy := &adminDirectorySpy{page: api.AdminUserPage{Items: []api.AdminUserSummary{}}}
			handler := newAdminTestHandler(t, spy, allowAdmin)
			target := "/admin/users"
			if tc.query != "" {
				target += "?" + tc.query
			}
			rec := request(t, handler, http.MethodGet, target, "", "")
			if rec.Code != http.StatusOK || spy.listCalls != 1 {
				t.Fatalf("status=%d calls=%d body=%s", rec.Code, spy.listCalls, rec.Body)
			}
			if got := spy.lastQuery.Promoter; !samePromoter(got, tc.want) {
				t.Fatalf("promoter = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAdminUsersRoutes_PromoterQueryComposesWithExistingFilters(t *testing.T) {
	spy := &adminDirectorySpy{page: api.AdminUserPage{Items: []api.AdminUserSummary{}}}
	handler := newAdminTestHandler(t, spy, allowAdmin)
	rec := request(t, handler, http.MethodGet,
		"/admin/users?search=alice&role=user&status=active&group=g1&promoter=false&page=2&page_size=5", "", "")
	if rec.Code != http.StatusOK || spy.listCalls != 1 {
		t.Fatalf("status=%d calls=%d body=%s", rec.Code, spy.listCalls, rec.Body)
	}
	got := spy.lastQuery
	if got.Search != "alice" || got.Role != "user" || got.Status != "active" || got.Group != "g1" ||
		got.Page != 2 || got.PageSize != 5 || !samePromoter(got.Promoter, boolPointer(false)) {
		t.Fatalf("composed query = %+v", got)
	}
}
