package studiomigration

import (
	"strings"
	"testing"

	"gorm.io/gorm"
)

// billingFixtures 在导入夹具基础上补一张财务表（两侧列一致），用于金额比对。
func billingFixtures(t *testing.T, tag string) (source, target *gorm.DB) {
	t.Helper()
	source = importSourceFixture(t, "verify-source-"+tag)
	target = importTargetFixture(t, "verify-target-"+tag)
	for _, db := range []*gorm.DB{source, target} {
		if err := db.Exec(
			"CREATE TABLE billing_orders (id text primary key, user_id text, reserved_microcredits integer)",
		).Error; err != nil {
			t.Fatalf("create billing_orders: %v", err)
		}
	}
	for index, amount := range []int64{100, 250, 375} {
		if err := source.Exec(
			"INSERT INTO billing_orders (id, user_id, reserved_microcredits) VALUES (?, ?, ?)",
			"bill-"+string(rune('a'+index)), "u-1", amount,
		).Error; err != nil {
			t.Fatalf("seed billing_orders: %v", err)
		}
	}
	return source, target
}

func TestVerifyPassesAfterSuccessfulImport(t *testing.T) {
	source, target := billingFixtures(t, "ok")
	if _, err := Import(source, target, ImportOptions{ImportID: "run-1", ExpectedTargetSchema: 117}); err != nil {
		t.Fatalf("Import() error = %v", err)
	}

	report, err := Verify(source, target)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if report.Phase != PhaseVerify {
		t.Fatalf("phase = %q, want verify", report.Phase)
	}
	if report.Status != StatusPassed {
		t.Fatalf("status = %q, want passed (count=%v financial=%v)", report.Status, report.CountErrors, report.FinancialErrors)
	}
	if len(report.CountErrors) != 0 || len(report.FinancialErrors) != 0 {
		t.Fatalf("unexpected errors: %v / %v", report.CountErrors, report.FinancialErrors)
	}
	entry, ok := planEntry(report, "users")
	if !ok {
		t.Fatal("users missing from verify report")
	}
	if entry.TargetRows != entry.Rows {
		t.Fatalf("users targetRows = %d, want %d", entry.TargetRows, entry.Rows)
	}
	if entry.Rows == 0 {
		t.Fatal("users rows must not be zero in this fixture")
	}
}

// TestVerifyDetectsMissingRows 验证行数变少会被发现。
func TestVerifyDetectsMissingRows(t *testing.T) {
	source, target := billingFixtures(t, "missing")
	if _, err := Import(source, target, ImportOptions{ImportID: "run-1", ExpectedTargetSchema: 117}); err != nil {
		t.Fatalf("Import() error = %v", err)
	}
	if err := target.Exec("DELETE FROM users WHERE id = ?", "u-0").Error; err != nil {
		t.Fatalf("delete target user: %v", err)
	}

	report, err := Verify(source, target)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if report.Status != StatusFailed {
		t.Fatalf("status = %q, want failed", report.Status)
	}
	if len(report.CountErrors) == 0 {
		t.Fatal("expected a count error for the deleted row")
	}
}

// TestVerifyDetectsIdentityDrift 验证行数相同但主键集合不同也会被发现：
// 只比行数会漏掉这种「换了内容」的情况。
func TestVerifyDetectsIdentityDrift(t *testing.T) {
	source, target := billingFixtures(t, "drift")
	if _, err := Import(source, target, ImportOptions{ImportID: "run-1", ExpectedTargetSchema: 117}); err != nil {
		t.Fatalf("Import() error = %v", err)
	}
	if err := target.Exec("DELETE FROM canvas_projects WHERE id = ?", "c-0").Error; err != nil {
		t.Fatalf("delete target project: %v", err)
	}
	if err := target.Exec("INSERT INTO canvas_projects (id, name) VALUES (?, ?)", "c-extra", "extra").Error; err != nil {
		t.Fatalf("insert extra project: %v", err)
	}

	report, err := Verify(source, target)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if report.Status != StatusFailed {
		t.Fatalf("status = %q, want failed", report.Status)
	}
	var identity bool
	for _, message := range report.CountErrors {
		if strings.Contains(message, "canvas_projects") && strings.Contains(message, "primary key set differs") {
			identity = true
		}
	}
	if !identity {
		t.Fatalf("count errors = %v, want a primary key set mismatch for canvas_projects", report.CountErrors)
	}
}

// TestVerifyDetectsFinancialDrift 验证金额被改动会被发现。
func TestVerifyDetectsFinancialDrift(t *testing.T) {
	source, target := billingFixtures(t, "money")
	if _, err := Import(source, target, ImportOptions{ImportID: "run-1", ExpectedTargetSchema: 117}); err != nil {
		t.Fatalf("Import() error = %v", err)
	}
	if err := target.Exec("UPDATE billing_orders SET reserved_microcredits = reserved_microcredits + 1 WHERE id = ?", "bill-a").Error; err != nil {
		t.Fatalf("tamper amount: %v", err)
	}

	report, err := Verify(source, target)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if report.Status != StatusFailed {
		t.Fatalf("status = %q, want failed", report.Status)
	}
	if len(report.FinancialErrors) == 0 {
		t.Fatal("expected a financial error after tampering an amount")
	}
	if !strings.Contains(report.FinancialErrors[0], "billing_orders.reserved_microcredits") {
		t.Fatalf("financial error = %q", report.FinancialErrors[0])
	}
}

// TestVerifyDoesNotWrite 验证 verify 不改两个库。
func TestVerifyDoesNotWrite(t *testing.T) {
	source, target := billingFixtures(t, "readonly")
	if _, err := Import(source, target, ImportOptions{ImportID: "run-1", ExpectedTargetSchema: 117}); err != nil {
		t.Fatalf("Import() error = %v", err)
	}
	beforeSource, err := tableRows(source)
	if err != nil {
		t.Fatalf("tableRows(source) error = %v", err)
	}
	beforeTarget, err := tableRows(target)
	if err != nil {
		t.Fatalf("tableRows(target) error = %v", err)
	}
	if _, err := Verify(source, target); err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	afterSource, err := tableRows(source)
	if err != nil {
		t.Fatalf("tableRows(source) after error = %v", err)
	}
	afterTarget, err := tableRows(target)
	if err != nil {
		t.Fatalf("tableRows(target) after error = %v", err)
	}
	for table, rows := range beforeSource {
		if afterSource[table] != rows {
			t.Fatalf("source %s rows changed: %d -> %d", table, rows, afterSource[table])
		}
	}
	for table, rows := range beforeTarget {
		if afterTarget[table] != rows {
			t.Fatalf("target %s rows changed: %d -> %d", table, rows, afterTarget[table])
		}
	}
}
