// Package api_test holds the payment capability contract declaration stale
// check. The generated web/src/capabilities/payment/generated/contracts.ts is a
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

// paymentContractsEnv switches the test from byte comparison to write-back:
// UPDATE_PAYMENT_CONTRACTS=1 go test ./capability/payment/api -run ^TestPaymentContractsArtifactCurrent$
const paymentContractsEnv = "UPDATE_PAYMENT_CONTRACTS"

// paymentConfig resolves the payment capability layout for the generator.
func paymentConfig(t *testing.T) tsdeclgen.Config {
	t.Helper()
	return tsdeclgen.Config{
		ModuleRoot: moduleRootOfThisTest(t),
		APIPkg:     "capability/payment/api",
		SurfaceDir: "capability/payment/surface/http",
		OutputFile: "../web/src/capabilities/payment/generated/contracts.ts",
	}
}

// TestPaymentContractsArtifactCurrent rebuilds the payment TS contracts artifact
// from the api declarations and compares it with the committed artifact. The
// shared core keeps the generation rules; this test only resolves the module
// layout, reads the environment, writes the artifact or reports the first
// differing line.
func TestPaymentContractsArtifactCurrent(t *testing.T) {
	cfg := paymentConfig(t)

	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate payment contracts: %v", err)
	}
	path := tsdeclgen.ArtifactPath(cfg)

	if os.Getenv(paymentContractsEnv) == "1" {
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
		t.Fatalf("read contracts artifact (run %s=1 go test ./capability/payment/api -run ^TestPaymentContractsArtifactCurrent$): %v", paymentContractsEnv, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	t.Fatalf("payment contracts artifact stale: %s; run %s=1 go test ./capability/payment/api -run ^TestPaymentContractsArtifactCurrent$",
		tsdeclgen.DiffSummary(got, want), paymentContractsEnv)
}

// TestPaymentContractsMappingShapes pins the generated surface: only the tagged
// management and wire DTOs reach the artifact. The untagged callback inbox,
// port-seam and persisted-row structs stay seam projections and must not be
// materialized.
func TestPaymentContractsMappingShapes(t *testing.T) {
	cfg := paymentConfig(t)
	artifact, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate payment contracts: %v", err)
	}
	got := string(artifact)

	for _, present := range []string{
		"export interface OrderQuery {",
		"export interface OrderPage {",
		"export interface ReconciliationQuery {",
		"export interface ReconciliationRun {",
		"export interface ReconciliationPage {",
		"export interface ReconciliationItem {",
		"export interface ReconciliationItemQuery {",
		"export interface ReconciliationItemPage {",
		"export interface PaymentOrder {",
		"export interface Product {",
		"export interface ProductQuery {",
		"export interface ProductPage {",
		"export interface ReconcileReport {",
		"export interface ReconciliationRunRequest {",
		"export interface ProductActiveRequest {",
		"export interface RefundOrderRequest {",
		"export interface ChannelCatalogView {",
		"export interface ChannelConfigView {",
		"export interface ChannelConfigWrite {",
		"export interface ChannelProbeResult {",
		"export interface PaymentSettings {",
		"export interface PaymentSettingsWrite {",
		"export interface ChannelConfigField {",
		"export interface ChannelCapabilities {",
		"export interface ChannelExpiryPolicy {",
		"export type ResultKind =",
	} {
		if !strings.Contains(got, present) {
			t.Fatalf("artifact is missing %s:\n%s", present, got)
		}
	}
	for _, forbidden := range []string{
		"export interface Notification {",
		"export interface TopupCredit {",
		"export interface CreditResult {",
		"export interface CommissionRequest {",
		"export interface StorageGrantRequest {",
		"export interface StorageGrantResult {",
		"export interface StorageGrantReclaimRequest {",
		"export interface ChannelConfigRecord {",
		"export interface ReconciliationClaim {",
		"export interface Deps {",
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
