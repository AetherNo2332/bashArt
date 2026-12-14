package workbench_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkbenchHasNoForbiddenCommerceVocabulary(t *testing.T) {
	forbidden := "ecom" + "merce"
	err := filepath.WalkDir(".", func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(strings.ToLower(string(body)), forbidden) {
			t.Errorf("%s contains forbidden commerce vocabulary", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
