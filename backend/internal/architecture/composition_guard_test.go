package architecture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeArchFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module yingce/backend\n\ngo 1.25.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for rel, body := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func assertHasFinding(t *testing.T, findings []Finding, wantIDSubstr, wantRule string) {
	t.Helper()
	for _, f := range findings {
		if strings.Contains(f.ID, wantIDSubstr) && f.Rule == wantRule {
			return
		}
	}
	t.Fatalf("missing finding containing %q rule=%s in %+v", wantIDSubstr, wantRule, findings)
}

func assertNoFindingRule(t *testing.T, findings []Finding, forbiddenSubstr string) {
	t.Helper()
	for _, f := range findings {
		if strings.Contains(f.ID, forbiddenSubstr) {
			t.Fatalf("unexpected finding %+v matching %q", f, forbiddenSubstr)
		}
	}
}

func TestCompositionGuardG1HandlerSubpackages(t *testing.T) {
	root := writeArchFixture(t, map[string]string{
		"internal/handler/bad.go": `package handler
import (
	_ "yingce/backend/internal/shortplay/persistence"
	_ "yingce/backend/internal/task/canvasbinding"
	_ "yingce/backend/internal/agent/runtime"
)
`,
		"internal/handler/good.go": `package handler
import (
	_ "yingce/backend/internal/access/modelaccess"
	_ "yingce/backend/internal/eventbus/frame"
)
`,
	})
	findings, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	assertHasFinding(t, findings, "internal/handler/bad.go:import:yingce/backend/internal/shortplay/persistence", "dependency")
	assertHasFinding(t, findings, "internal/handler/bad.go:import:yingce/backend/internal/task/canvasbinding", "dependency")
	assertHasFinding(t, findings, "internal/handler/bad.go:import:yingce/backend/internal/agent/runtime", "dependency")
	assertNoFindingRule(t, findings, "internal/handler/good.go")
}

func TestCompositionGuardG2HandlerConcreteServicesAndConstructors(t *testing.T) {
	root := writeArchFixture(t, map[string]string{
		"internal/handler/bad.go": `package handler
import (
	"yingce/backend/internal/poselibrary"
	"yingce/backend/internal/drama"
)
func BadRoute(svc *poselibrary.Service) {
	_ = drama.NewService()
	_ = svc
}
`,
		"internal/handler/good.go": `package handler
import (
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/service"
)
type GoodPort interface { List() error }
func GoodRoute(p GoodPort, s *service.Service) error {
	_ = cp.NewError(cp.CodeInvalidRequest, "bad")
	_ = s
	return p.List()
}
`,
	})
	findings, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	assertHasFinding(t, findings, "internal/handler/bad.go:concrete_dep:internal/poselibrary.Service", "dependency")
	assertHasFinding(t, findings, "internal/handler/bad.go:construct:internal/drama.NewService", "dependency")
	assertNoFindingRule(t, findings, "internal/handler/good.go")
}

func TestCompositionGuardG3CmdServerPurity(t *testing.T) {
	root := writeArchFixture(t, map[string]string{
		"cmd/server/bad.go": `package main
import (
	"gorm.io/gorm"
	_ "yingce/backend/internal/app"
)
func badWrite(db *gorm.DB) {
	db.Exec("DELETE FROM tasks")
}
`,
		"cmd/server/good.go": `package main
import (
	"gorm.io/gorm"
	_ "yingce/backend/internal/ark"
)
func goodStatus(db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Ping()
}
`,
	})
	findings, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	assertHasFinding(t, findings, "cmd/server/bad.go:import:yingce/backend/internal/app", "dependency")
	assertHasFinding(t, findings, "cmd/server/bad.go:7:model_gorm_write", "model_gorm_write")
	assertNoFindingRule(t, findings, "cmd/server/good.go")
}

func TestCompositionGuardG4HandlerServiceRatchet(t *testing.T) {
	root := writeArchFixture(t, map[string]string{
		"internal/handler/routes.go": `package handler
import "yingce/backend/internal/service"
func OldRoute(svc *service.Service) {}
func NewRoute(svc *service.Service) {}
`,
	})
	ratchet := HandlerServiceRatchet{
		Version: 1,
		Allowances: []CapabilityDependencyAllowance{
			{ID: "internal/handler/routes.go:OldRoute", Reason: "existing"},
			{ID: "internal/handler/routes.go:RemovedRoute", Reason: "stale"},
		},
	}
	findings, err := CheckHandlerServiceRatchet(root, ratchet)
	if err != nil {
		t.Fatal(err)
	}
	assertHasFinding(t, findings, "internal/handler/routes.go:NewRoute", "handler_monolith_service")
	assertHasFinding(t, findings, "internal/handler/routes.go:RemovedRoute", "handler_service_ratchet_stale")

	next := HandlerServiceRatchet{
		Version:    1,
		Allowances: append(ratchet.Allowances, CapabilityDependencyAllowance{ID: "internal/handler/routes.go:NewRoute", Reason: "added"}),
	}
	cmp := CompareHandlerServiceRatchet(ratchet, next)
	assertHasFinding(t, cmp, "internal/handler/routes.go:NewRoute", "handler_service_ratchet_new")
}

func TestLiveHandlerServiceRatchetClean(t *testing.T) {
	body, err := os.ReadFile("handler_service_ratchet.json")
	if err != nil {
		t.Fatal(err)
	}
	ratchet, err := DecodeHandlerServiceRatchet(body)
	if err != nil {
		t.Fatal(err)
	}
	findings, err := CheckHandlerServiceRatchet(filepath.Join("..", ".."), ratchet)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("live handler_service_ratchet findings: %+v", findings)
	}
}
