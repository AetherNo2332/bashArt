package bootstrap

import (
	"testing"
	"yingce/backend/internal/repository"
)

func TestPrepareRejectsDifferentAuthorityAfterPreparation(t *testing.T) {
	repo := &repository.Repository{}
	host := &Host{repo: repo, dataDir: "configured"}
	host.processRuntime().MarkPrepared()
	if err := Prepare(host, repo, "configured"); err != nil {
		t.Fatalf("same prepared graph: %v", err)
	}
	if err := Prepare(host, &repository.Repository{}, "configured"); err == nil {
		t.Fatal("prepared host accepted a different repository")
	}
	if err := Prepare(host, repo, "other"); err == nil {
		t.Fatal("prepared host accepted a different data directory")
	}
	if err := Prepare(nil, repo, "configured"); err == nil {
		t.Fatal("nil host accepted")
	}
	if err := New(nil, "configured").ValidateRuntime(); err == nil {
		t.Fatal("host without a repository accepted")
	}
}
