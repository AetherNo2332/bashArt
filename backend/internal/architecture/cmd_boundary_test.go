package architecture

import "testing"

func TestBootstrapStepFilesExposeProtocolMaps(t *testing.T) {
	root := writeArchFixture(t, map[string]string{
		"cmd/server/bootstrap/step99_protocol.go": `package bootstrap
type Payload = map[string]any
func Export() Payload { return nil }
`,
		"cmd/server/bootstrap/adapter/nested.go": `package adapter
type Reply struct { Value map[string]interface{} }
`,
	})
	findings, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	assertHasFinding(t, findings, "step99_protocol.go:signature:Export", "untyped_protocol_map")
	assertHasFinding(t, findings, "adapter/nested.go:signature:Reply.Value", "untyped_protocol_map")
}

func TestBootstrapPersistenceBoundary(t *testing.T) {
	root := writeArchFixture(t, map[string]string{
		"cmd/server/bootstrap/step99_store.go": `package bootstrap
import db "gorm.io/gorm"
type Handle = *db.DB
type Port interface { Save(Handle) error }
type PrivatePort interface { save(Handle) error }
func Forward(handle Handle) {}
func Local() { var handle *db.DB; _ = handle }
`,
		"cmd/server/bootstrap/compose.go": `package bootstrap
import "gorm.io/gorm"
func Compose() { var db *gorm.DB; _ = db }
`,
	})
	findings, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	assertHasFinding(t, findings, "step99_store.go:boundary:Port", "cmd_persistence_boundary")
	assertHasFinding(t, findings, "step99_store.go:boundary:PrivatePort", "cmd_persistence_boundary")
	assertHasFinding(t, findings, "step99_store.go:boundary:Forward", "cmd_persistence_boundary")
	assertNoFindingRule(t, findings, "compose.go")
}

func TestBootstrapMixedDomainRepository(t *testing.T) {
	root := writeArchFixture(t, map[string]string{
		"cmd/server/bootstrap/step99_mixed.go": `package bootstrap
import (
 _ "yingce/backend/internal/repository"
 _ "yingce/backend/internal/canvas"
 _ "yingce/backend/internal/drama"
)
`,
		"cmd/server/bootstrap/store.go": `package bootstrap
import (
 _ "yingce/backend/internal/repository"
 _ "yingce/backend/internal/canvas/commands"
 _ "yingce/backend/internal/canvas/tasks"
)
`,
	})
	findings, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	assertHasFinding(t, findings, "step99_mixed.go:cmd_mixed_domains", "cmd_mixed_domains")
	assertNoFindingRule(t, findings, "store.go")
}
