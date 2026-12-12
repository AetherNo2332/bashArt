package payment

import (
	"encoding/csv"
	"strings"
	"testing"
	"time"
)

func TestPaymentCSVEncodingAndPrecision(t *testing.T) {
	id := "000123456789012345678901234567890"
	rows := [][]string{{"名称", "订单号", "金额", "积分", "备注"}, {"中文,\"名称\"", CSVIdentifier(id), Decimal(1001, 2, false), Decimal(999999999999999, 6, true), "换行\n说明"}, {" \t=HYPERLINK(\"evil\")", CSVIdentifier("12E20"), "", "", "@SUM(1)"}}
	data, err := EncodeCSV(rows)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), "\xEF\xBB\xBF") || !strings.Contains(string(data), "\r\n") {
		t.Fatalf("missing BOM/CRLF: %q", data)
	}
	parsed, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\xEF\xBB\xBF"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if parsed[1][0] != "中文,\"名称\"" || parsed[1][1] != "'"+id || parsed[1][2] != "10.01" || parsed[1][3] != "999999999.999999" {
		t.Fatalf("lost precision or escaping: %#v", parsed[1])
	}
	if !strings.HasPrefix(parsed[2][0], "'") || parsed[2][1] != "'12E20" || parsed[2][4] != "'@SUM(1)" {
		t.Fatalf("unsafe cell: %#v", parsed[2])
	}
	for _, dangerous := range []string{"=1", "+1", "-1", "@SUM(1)", " \r=1", "\uFEFF=1", "\x00=1"} {
		if !strings.HasPrefix(CSVText(dangerous), "'") {
			t.Fatalf("unsafe: %q", dangerous)
		}
	}
	if Decimal(1, 6, true) != "0.000001" || Decimal(1000000, 6, true) != "1" || Decimal(0, 2, false) != "0.00" {
		t.Fatal("invalid decimal formatting")
	}
	if CSVTime(nil) != "" {
		t.Fatal("nil date should be empty")
	}
}

func TestPaymentExportDateValidation(t *testing.T) {
	f, err := BuildOrderFilter("", "", "", "paid", "2026-09-01", "2026-09-01")
	if err != nil {
		t.Fatal(err)
	}
	if f.From.UTC().Format(time.RFC3339) != "2026-08-31T16:00:00Z" || f.Until.Sub(f.From) != 24*time.Hour {
		t.Fatalf("wrong date bounds: %#v", f)
	}
	for _, query := range []PaymentOrderQuery{{From: "2026-02-30"}, {To: "2026-9-1"}, {From: "2026-09-02", To: "2026-09-01"}, {TimeField: "created_at; DELETE"}, {Status: "unknown"}} {
		if _, err := BuildOrderFilter(query.Status, query.Keyword, query.ProviderID, query.TimeField, query.From, query.To); err == nil {
			t.Fatalf("accepted invalid query: %#v", query)
		}
	}
	if _, err := BuildReconciliationFilter("", "unknown", "", ""); err == nil {
		t.Fatal("accepted invalid run status")
	}
	if ValidateResult("abnormal") != nil || ValidateResult("unknown") == nil {
		t.Fatal("invalid result validation")
	}
	if CheckExportSize(10000) != nil || CheckExportSize(10001) == nil {
		t.Fatal("export limit is not enforced")
	}
}
