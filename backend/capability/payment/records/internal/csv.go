package internal

import (
	"bytes"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/foundation/httpx"
)

// This file is the single CSV builder of capability/payment: the column sets
// of the three administrator exports and of the daily reconciliation report.
// Formula-injection sanitization is not reimplemented here: every document is
// rendered through foundation/httpx.RenderCSV, the one sanitizer shared by the
// backend surfaces, and then framed as a UTF-8 BOM + CRLF document so a
// spreadsheet opens the raw enum and snake_case columns without an encoding
// guess. No other payment file builds CSV rows or writes a sanitizer.

const utf8BOM = "\ufeff"

// encodeCSV is the one encoder: sanitize through foundation/httpx, convert the
// document's line endings to CRLF and prepend the UTF-8 BOM. httpx.RenderCSV
// only fails above a row limit, and no limit is passed here because the caller
// already enforced MaxExportRows before rendering.
func encodeCSV(rows [][]string) []byte {
	body, err := httpx.RenderCSV(rows, 0)
	if err != nil || len(body) == 0 {
		return nil
	}
	body = bytes.ReplaceAll(body, []byte("\n"), []byte("\r\n"))
	framed := make([]byte, 0, len(utf8BOM)+len(body))
	framed = append(framed, utf8BOM...)
	framed = append(framed, body...)
	return framed
}

// OrdersCSV renders the administrator order export. Headers are snake_case and
// enum values are written raw; the row set carries only PaymentOrder fields.
func OrdersCSV(orders []api.PaymentOrder) []byte {
	rows := make([][]string, 0, len(orders)+1)
	rows = append(rows, []string{
		"id", "user_id", "product_id", "product_name", "provider", "provider_order_id", "trade_no",
		"amount_cents", "paid_cents", "currency", "status", "credited_microcredits",
		"created_at", "paid_at", "credited_at",
	})
	for _, order := range orders {
		rows = append(rows, []string{
			order.ID, order.UserID, order.ProductID, order.ProductName, order.Provider, order.ProviderOrderID, order.TradeNo,
			strconv.FormatInt(order.AmountCents, 10), strconv.FormatInt(order.PaidCents, 10), order.Currency,
			order.Status, order.CreditedMicrocredits.String(),
			formatCSVTime(order.CreatedAt), formatCSVTime(order.PaidAt), formatCSVTime(order.CreditedAt),
		})
	}
	return encodeCSV(rows)
}

// ReconciliationsCSV renders the administrator reconciliation run export.
func ReconciliationsCSV(runs []api.ReconciliationRun) []byte {
	rows := make([][]string, 0, len(runs)+1)
	rows = append(rows, []string{"id", "day", "provider", "status", "checked", "mismatched", "created_at"})
	for _, run := range runs {
		rows = append(rows, []string{
			run.ID, run.Day, run.Provider, run.Status,
			strconv.FormatInt(run.Checked, 10), strconv.FormatInt(run.Mismatched, 10),
			formatCSVTime(run.CreatedAt),
		})
	}
	return encodeCSV(rows)
}

// ReconciliationItemsCSV renders the administrator reconciliation item export.
func ReconciliationItemsCSV(items []api.ReconciliationItem) []byte {
	rows := make([][]string, 0, len(items)+1)
	rows = append(rows, []string{"id", "run_id", "payment_order_id", "kind", "detail", "created_at"})
	for _, item := range items {
		rows = append(rows, []string{
			item.ID, item.RunID, item.PaymentOrderID, item.Kind, item.Detail, formatCSVTime(item.CreatedAt),
		})
	}
	return encodeCSV(rows)
}

// ReportCSV renders the rows of one daily reconciliation report: each stored
// item is "kind|payment_order_id|detail".
func ReportCSV(report api.ReconcileReport) []byte {
	rows := make([][]string, 0, len(report.Items)+1)
	rows = append(rows, []string{"day", "kind", "payment_order_id", "detail"})
	for _, item := range report.Items {
		parts := strings.SplitN(item, "|", 3)
		row := []string{report.Day, "", "", ""}
		for i := 0; i < len(parts) && i < 3; i++ {
			row[i+1] = parts[i]
		}
		rows = append(rows, row)
	}
	return encodeCSV(rows)
}

// formatCSVTime renders a stored timestamp as UTC RFC3339; a zero time renders
// empty so an unset paid/credited column is not mistaken for a real instant.
func formatCSVTime(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339Nano)
}
