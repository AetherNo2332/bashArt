// Package api_test holds the identity capability contract declaration stale
// check. The generated web/src/capabilities/identity/generated/contracts.ts is a
// pure artifact of the backend api/ declarations; this test rebuilds it and
// compares it byte-for-byte. Changing a closed vocabulary or wire shape without
// regenerating the artifact is red.
package api_test

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"bashart/backend/scripts/tsdeclgen"
)

// identityContractsEnv switches the test from byte comparison to write-back:
// UPDATE_IDENTITY_CONTRACTS=1 go test ./capability/identity/api -run ^TestIdentityContractsArtifactCurrent$
const identityContractsEnv = "UPDATE_IDENTITY_CONTRACTS"

// identityConfig resolves the identity capability layout for the generator.
func identityConfig(t *testing.T) tsdeclgen.Config {
	t.Helper()
	return tsdeclgen.Config{
		ModuleRoot: moduleRootOfThisTest(t),
		APIPkg:     "capability/identity/api",
		SurfaceDir: "capability/identity/surface/http",
		OutputFile: "../web/src/capabilities/identity/generated/contracts.ts",
	}
}

// TestIdentityContractsArtifactCurrent rebuilds the identity TS contracts
// artifact from the api declarations and compares it with the committed artifact.
// The shared core keeps the generation rules; this test only resolves the module
// layout, reads the environment, writes the artifact or reports the first
// differing line.
func TestIdentityContractsArtifactCurrent(t *testing.T) {
	cfg := identityConfig(t)

	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate identity contracts: %v", err)
	}
	path := tsdeclgen.ArtifactPath(cfg)

	if os.Getenv(identityContractsEnv) == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("create generated artifact directory: %v", err)
		}
		if err := os.WriteFile(path, want, 0o644); err != nil {
			t.Fatalf("write contracts artifact: %v", err)
		}
		t.Logf("regenerated %s", path)
		return
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read contracts artifact (run %s=1 go test ./capability/identity/api -run ^TestIdentityContractsArtifactCurrent$): %v", identityContractsEnv, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	t.Fatalf("identity contracts artifact stale: %s; run %s=1 go test ./capability/identity/api -run ^TestIdentityContractsArtifactCurrent$",
		tsdeclgen.DiffSummary(got, want), identityContractsEnv)
}

// TestIdentityContractsMappingShapes pins the generated surface: only the tagged
// HTTP wire DTOs reach the artifact. The untagged internal command, port seam
// and persisted-row structs stay seam projections and must not be materialized.
func TestIdentityContractsMappingShapes(t *testing.T) {
	cfg := identityConfig(t)
	artifact, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate identity contracts: %v", err)
	}
	got := string(artifact)

	for _, present := range []string{
		"export interface PublicAuthSettings {",
		"export interface OidcProviderView {",
		"export interface Profile {",
		"export interface Challenge {",
		"export interface AuthURL {",
		"export interface PublicAuthUser {",
		"export interface AdminUserSummary {",
		"export interface Identity {",
		"export interface IdentityPolicy {",
		"export interface UserActivityMetricsResult {",
		"export interface ActivityMetricPeriod {",
		"export interface ActivityTrendDay {",
		"export interface UserOverviewTotals {",
		"export interface Principal {",
	} {
		if !strings.Contains(got, present) {
			t.Fatalf("artifact is missing %s:\n%s", present, got)
		}
	}
	for _, forbidden := range []string{
		"export interface Session {",
		"export interface Cookie {",
		"export interface User {",
		"export interface AdminUserQuery {",
		"export interface AdminUserPage {",
		"export interface AdminUserDetail {",
		"export interface AdminUserCreateRequest {",
		"export interface AdminUserUpdateRequest {",
		"export interface BulkDisableResult {",
		"export interface OAuthBegin {",
		"export interface OAuthComplete {",
		"export interface RequestFingerprint {",
		"export interface UserActivityQuery {",
		"export interface GrantRequest {",
		"export interface Grant {",
		"export interface Claims {",
		"export interface OAuthProvider {",
		"export interface Code {",
		"export interface OAuthState {",
		"export interface Deps {",
		"export interface NameProjection {",
		"export interface RegistrationPolicy {",
		"export interface OutboundRequest {",
	} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("artifact must not expose %s:\n%s", forbidden, got)
		}
	}
}

// moduleRootOfThisTest walks up from this test file until it finds go.mod, so
// the test does not depend on the working directory.
func moduleRootOfThisTest(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve this test file path")
	}
	dir := filepath.Dir(file)
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	t.Fatalf("no go.mod found above %s", file)
	return ""
}
