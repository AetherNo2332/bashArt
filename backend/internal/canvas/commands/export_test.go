package commands

import (
	"testing"

	"gorm.io/gorm"
)

func CommandTestFixture(t *testing.T) (*Service, *gorm.DB, string, Snapshot) {
	return commandFixture(t)
}

func ParityCommandTestFixture(t *testing.T) (*Service, *gorm.DB, string, Snapshot) {
	return parityCommandFixture(t)
}

func OwnerTestContext() ValidationContext {
	return ownerContext()
}

func EditTestCommand(s Snapshot, id, title, opID string) Command {
	return edit(s, id, title, opID)
}

func EntityTestMap(doc Document, key string) map[string]any {
	return entity(doc, key)
}

func NumTestPtr(v float64) *float64 {
	return num(v)
}

func CloneTestDocument(doc Document) (Document, error) {
	return cloneDocument(doc)
}

func TextTestValue(v any) string {
	return text(v)
}

func MapsTestValue(v any) []map[string]any {
	return maps(v)
}
