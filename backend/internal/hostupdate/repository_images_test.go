package hostupdate

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

type docsIdentityRunner struct{ labels map[string]string }

func (r *docsIdentityRunner) Run(_ context.Context, _ string, _, _ []string, out, _ io.Writer) error {
	return json.NewEncoder(out).Encode(r.labels)
}

func TestDocsImageSourceIdentity(t *testing.T) {
	commit := strings.Repeat("b", 40)
	build, err := json.Marshal(DocsBuild{BuildID: "docs-" + commit, Commit: commit, BuiltAt: "2026-12-05T00:00:00Z", DeploymentContract: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, source, revision string
		valid                  bool
	}{
		{"bashart", "https://github.com/AetherNo2332/bashArt", commit, true},
		{"same-owner-legacy", "https://github.com/AetherNo2332/open-ai-canvas4AI", commit, false},
		{"missing-source", "", commit, false},
		{"wrong-revision", "https://github.com/AetherNo2332/bashArt", strings.Repeat("a", 40), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manager := &Manager{config: Config{Repository: "AetherNo2332/bashArt"}, runner: &docsIdentityRunner{labels: map[string]string{
				"tv.yingce.docs.build": string(build), "org.opencontainers.image.source": tc.source, "org.opencontainers.image.revision": tc.revision,
			}}}
			_, err := manager.inspectDocs(context.Background(), manager.docsRepository()+"@sha256:"+strings.Repeat("a", 64))
			if (err == nil) != tc.valid {
				t.Fatalf("source validity=%v, error=%v", tc.valid, err)
			}
		})
	}
}

func TestRepositoryImageNamespaces(t *testing.T) {
	for _, tc := range []struct{ repository, prefix string }{
		{"AetherNo2332/bashArt", "ghcr.io/aetherno2332/bashart"},
		{"AetherNo2332/open-ai-canvas4AI", "ghcr.io/aetherno2332/open-ai-canvas"},
		{"ddcat-ai/open-ai-canvas", "ghcr.io/ddcat-ai/open-ai-canvas"},
	} {
		t.Run(tc.repository, func(t *testing.T) {
			images := immutableImageRefs(tc.repository, "v1.8.3")
			if images.backend != tc.prefix+"-backend:1.8.3" || images.web != tc.prefix+"-web:1.8.3" || images.agent != tc.prefix+"-agent:1.8.3" {
				t.Fatalf("incorrect application namespace: %#v", images)
			}
			manager := &Manager{config: Config{Repository: tc.repository}}
			if manager.docsRepository() != tc.prefix+"-docs" {
				t.Fatalf("incorrect docs namespace: %s", manager.docsRepository())
			}
			valid := tc.prefix + "-docs@sha256:" + strings.Repeat("a", 64)
			if err := manager.validDocsDigest(valid); err != nil {
				t.Fatal(err)
			}
		})
	}
	manager := &Manager{config: Config{Repository: "AetherNo2332/bashArt"}}
	if manager.validDocsDigest("ghcr.io/aetherno2332/open-ai-canvas-docs@sha256:"+strings.Repeat("a", 64)) == nil {
		t.Fatal("new repository accepted same-owner legacy docs image")
	}
}
