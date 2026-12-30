// Package api_test holds the affiliate capability contract declaration stale
// check. The generated web/src/capabilities/affiliate/generated/contracts.ts is a
// pure artifact of the backend api/ struct declarations; this test rebuilds it
// and compares it byte-for-byte. Changing a wire DTO without regenerating the
// artifact is red.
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

// affiliateContractsEnv switches the test from byte comparison to write-back:
// UPDATE_AFFILIATE_CONTRACTS=1 go test ./capability/affiliate/api -run ^TestAffiliateContractsArtifactCurrent$
const affiliateContractsEnv = "UPDATE_AFFILIATE_CONTRACTS"

// affiliateConfig resolves the affiliate capability layout for the generator.
func affiliateConfig(t *testing.T) tsdeclgen.Config {
	t.Helper()
	return tsdeclgen.Config{
		ModuleRoot: moduleRootOfThisTest(t),
		APIPkg:     "capability/affiliate/api",
		SurfaceDir: "capability/affiliate/surface/http",
		OutputFile: "../web/src/capabilities/affiliate/generated/contracts.ts",
	}
}

// TestAffiliateContractsArtifactCurrent rebuilds the affiliate TS contracts
// artifact from the api/ structs and compares it with the committed artifact.
// The shared core keeps the generation rules; this test only resolves the
// module layout, reads the environment, writes the artifact or reports the first
// differing line.
func TestAffiliateContractsArtifactCurrent(t *testing.T) {
	cfg := affiliateConfig(t)

	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate affiliate contracts: %v", err)
	}
	path := tsdeclgen.ArtifactPath(cfg)

	if os.Getenv(affiliateContractsEnv) == "1" {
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
		t.Fatalf("read contracts artifact (run %s=1 go test ./capability/affiliate/api -run ^TestAffiliateContractsArtifactCurrent$): %v", affiliateContractsEnv, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	t.Fatalf("affiliate contracts artifact stale: %s; run %s=1 go test ./capability/affiliate/api -run ^TestAffiliateContractsArtifactCurrent$",
		tsdeclgen.DiffSummary(got, want), affiliateContractsEnv)
}

// TestAffiliateContractsMappingShapes pins the generated wire shapes for the
// affiliate contract: the settings snapshot, the admin promoter summary and
// its reused referral stats, the commission record/page and the two query
// DTOs, the overview/invitee projections, the eligibility verdict, and the
// bonus status / check-in grant. The request seams, ledger port records and
// persistence projections never reach the artifact.
func TestAffiliateContractsMappingShapes(t *testing.T) {
	cfg := affiliateConfig(t)
	artifact, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate affiliate contracts: %v", err)
	}
	got := string(artifact)

	for _, present := range []string{
		// Policy snapshot and eligibility verdict.
		"export interface Settings {",
		"  enabled: boolean",
		"  mode: string",
		"  rate_bps: number",
		"export interface EligibilityView {",
		"  available: boolean",
		// Admin promoter summary reuses the referral stats aggregate.
		"export interface AdminPromoterSummary {",
		"  user_id: string",
		"  code: string",
		"  stats: ReferralStats",
		"export interface ReferralStats {",
		"  referred_count: number",
		"  paid_invitee_count: number",
		"  commission_count: number",
		"  total_commission_microcredits: number",
		"  recharge_amount_cents: number",
		// Overview and invitee projections.
		"export interface ReferralOverview {",
		"  code: string",
		"  bound_promoter: string",
		"  stats: ReferralStats",
		"export interface ReferralInvitee {",
		"  referred_user_id: string",
		"  referred_name: string",
		"  created_at: string",
		"  commission_count: number",
		"  commission_microcredits: number",
		"export interface ReferralInviteePage {",
		"  invitees: ReferralInvitee[]",
		"  total: number",
		"  page: number",
		"  page_size: number",
		// Commission record and its page; both query DTOs are all optional.
		"export interface CommissionRecord {",
		"  id: string",
		"  referrer_user_id: string",
		"  referred_user_id: string",
		"  referrer_name: string",
		"  referred_name: string",
		"  order_id: string",
		"  order_credits_microcredits: number",
		"  rate_bps: number",
		"  amount_microcredits: number",
		"  recharge_cents: number",
		"  reference_key: string",
		"  created_at: string",
		"export interface CommissionPage {",
		"  commissions: CommissionRecord[]",
		"export interface CommissionQuery {",
		"  page?: number",
		"  page_size?: number",
		"export interface ReferralInviteeQuery {",
		// Bonus policy snapshot, status and check-in grant.
		"export interface BonusPolicy {",
		"  signup_bonus_microcredits: number",
		"  checkin_bonus_microcredits: number",
		"  revision: number",
		"export interface BonusStatus {",
		"  signup_granted: boolean",
		"  checkin_claimed: boolean",
		"  checkin_today: boolean",
		"export interface CheckinGrant {",
		"  granted: boolean",
		"  already_claimed: boolean",
		"  amount_microcredits: number",
		"  checkin_date: string",
	} {
		if !strings.Contains(got, present) {
			t.Fatalf("artifact is missing %s:\n%s", present, got)
		}
	}
	for _, forbidden := range []string{
		"export interface BindRequest {",
		"export interface NameProjection {",
		"export interface Deps {",
		"export interface BonusGrantRecord {",
		"export interface BonusCreditRequest {",
		"export interface CommissionRequest {",
		"export interface CommissionForOrderRequest {",
		"export interface CommissionAmount {",
		"export interface CreditRequest {",
		"export interface CreditResult {",
		"any",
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
