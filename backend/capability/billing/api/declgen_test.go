// Package api_test holds the billing capability contract declaration stale
// check. The generated web/src/capabilities/billing/generated/contracts.ts is a
// pure artifact of the backend api/ declarations; this test rebuilds it and
// compares byte-for-byte. Changing a closed vocabulary without regenerating
// the artifact is red.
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

// billingContractsEnv switches the test from byte comparison to write-back:
// UPDATE_BILLING_CONTRACTS=1 go test ./capability/billing/api -run ^TestBillingContractsArtifactCurrent$
const billingContractsEnv = "UPDATE_BILLING_CONTRACTS"

// billingConfig resolves the billing capability layout for the generator.
func billingConfig(t *testing.T) tsdeclgen.Config {
	t.Helper()
	return tsdeclgen.Config{
		ModuleRoot: moduleRootOfThisTest(t),
		APIPkg:     "capability/billing/api",
		SurfaceDir: "capability/billing/surface/http",
		OutputFile: "../web/src/capabilities/billing/generated/contracts.ts",
	}
}

// TestBillingContractsArtifactCurrent rebuilds the billing TS contracts artifact
// from the api declarations and compares it with the committed artifact. The
// shared core keeps the generation rules; this test only resolves the module
// layout, reads the environment, writes the artifact or reports the first
// differing line.
func TestBillingContractsArtifactCurrent(t *testing.T) {
	cfg := billingConfig(t)

	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate billing contracts: %v", err)
	}
	path := tsdeclgen.ArtifactPath(cfg)

	if os.Getenv(billingContractsEnv) == "1" {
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
		t.Fatalf("read contracts artifact (run %s=1 go test ./capability/billing/api -run ^TestBillingContractsArtifactCurrent$): %v", billingContractsEnv, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	t.Fatalf("billing contracts artifact stale: %s; run %s=1 go test ./capability/billing/api -run ^TestBillingContractsArtifactCurrent$",
		tsdeclgen.DiffSummary(got, want), billingContractsEnv)
}

// TestBillingContractsMappingShapes pins the generated surface: only the tagged
// HTTP wire DTOs reach the artifact. The untagged request/port seams
// (ReserveRequest, SettleRequest, the persistence filters, the quote and
// cost snapshots, the wallet command, the incident/topup/Thresholds shapes and
// AdminUserTotals) are internal projections and must not be materialized.
func TestBillingContractsMappingShapes(t *testing.T) {
	cfg := billingConfig(t)
	artifact, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate billing contracts: %v", err)
	}
	got := string(artifact)

	for _, present := range []string{
		"export interface Account {",
		"export interface LedgerEntry {",
		"export interface LedgerPage {",
		"export interface LedgerQuery {",
		"export interface Order {",
		"export interface BillingOrderPage {",
		"export interface BillingOrderQuery {",
		"export interface OrderMetricsQuery {",
		"export interface OrderMetricsBucket {",
		"export interface OrderMetricsGroup {",
		"export interface OrderMetricsModelGroup {",
		"export interface OrderMetricsResult {",
		"export interface RedeemBatch {",
		"export interface RedeemBatchPage {",
		"export interface RedeemBatchQuery {",
		"export interface RedeemCode {",
		"export interface RedeemCodePage {",
		"export interface RedeemCodeQuery {",
		"export interface ResolveItem {",
		"export interface ResolveOutcome {",
		"export interface ResolveBatchResult {",
	} {
		if !strings.Contains(got, present) {
			t.Fatalf("artifact is missing %s:\n%s", present, got)
		}
	}
	for _, forbidden := range []string{
		"export interface ReserveRequest {",
		"export interface SettleRequest {",
		"export interface AdminUserTotals {",
		"export interface OrderFilter {",
		"export interface LedgerFilter {",
		"export interface BillingQuote {",
		"export interface QuoteLine {",
		"export interface CostSnapshot {",
		"export interface CostSnapshotRequest {",
		"export interface ModelNameProjection {",
		"export interface WalletCommand {",
		"export interface Incident {",
		"export interface TopupEntry {",
		"export interface TopupResult {",
		"export interface ReversalEntry {",
		"export interface ReversalResult {",
		"export interface Thresholds {",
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
