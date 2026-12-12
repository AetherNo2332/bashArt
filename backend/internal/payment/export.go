package payment

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"
	"time"
	"unicode"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// ExportLimit is the maximum number of rows one CSV export may contain.
const ExportLimit = 10_000

// ParseDateRange validates the optional admin from/to bounds. Bounds use the
// bill timezone and the end date is exclusive.
func ParseDateRange(from, to string) (time.Time, time.Time, error) {
	var start, end time.Time
	var err error
	if from != "" {
		start, err = time.ParseInLocation("2006-01-02", from, billLocation)
		if err != nil {
			return start, end, kernel.BadAuthRequest("开始日期格式必须为 YYYY-MM-DD")
		}
	}
	if to != "" {
		end, err = time.ParseInLocation("2006-01-02", to, billLocation)
		if err != nil {
			return start, end, kernel.BadAuthRequest("结束日期格式必须为 YYYY-MM-DD")
		}
		if !start.IsZero() && end.Before(start) {
			return start, end, kernel.BadAuthRequest("结束日期不能早于开始日期")
		}
		end = end.AddDate(0, 0, 1)
	}
	return start, end, nil
}

// BuildOrderFilter validates the admin order query fields and normalizes them
// into a repository-neutral filter.
func BuildOrderFilter(status, keyword, providerID, timeField, from, to string) (OrderFilter, error) {
	filter := OrderFilter{Status: strings.TrimSpace(status), Keyword: strings.TrimSpace(keyword), ProviderID: strings.TrimSpace(providerID), TimeField: timeField}
	switch filter.Status {
	case "", "all", "created", "pending", "closing", "closed", "credited", "create_failed":
	default:
		return filter, kernel.BadAuthRequest("无效的订单状态")
	}
	switch filter.TimeField {
	case "", "created", "paid", "credited":
	default:
		return filter, kernel.BadAuthRequest("无效的订单时间口径")
	}
	var err error
	filter.From, filter.Until, err = ParseDateRange(from, to)
	return filter, err
}

// BuildReconciliationFilter validates the admin reconciliation query fields.
func BuildReconciliationFilter(providerID, status, from, to string) (ReconciliationFilter, error) {
	filter := ReconciliationFilter{ProviderID: strings.TrimSpace(providerID), Status: strings.TrimSpace(status), From: from, To: to}
	switch filter.Status {
	case "", "all", "running", "completed", "failed":
	default:
		return filter, kernel.BadAuthRequest("无效的对账状态")
	}
	_, _, err := ParseDateRange(from, to)
	return filter, err
}

// ValidateResult accepts the reconciliation item result filters.
func ValidateResult(result string) error {
	switch result {
	case "", "all", "abnormal", "matched", "recovered", "local_order_not_found", "provider_record_missing", "amount_mismatch", "trade_no_mismatch", "credit_failed":
		return nil
	default:
		return kernel.BadAuthRequest("无效的对账结果")
	}
}

// CheckExportSize enforces the row cap on the limit+1 probe.
func CheckExportSize(size int) error {
	if size > ExportLimit {
		return kernel.BadAuthRequest("单次最多导出 10000 行，请缩小筛选范围后重试")
	}
	return nil
}

// OrderCSVRows builds the order export rows, including the header.
func OrderCSVRows(orders []model.PaymentOrder, users map[string]model.User, providerName func(string) string) [][]string {
	rows := [][]string{{"订单ID", "商户订单号", "渠道交易号", "用户ID", "用户名", "显示名称", "邮箱", "商品名称", "支付渠道", "金额（元）", "币种", "积分", "订单状态", "渠道状态", "创建时间（北京时间）", "支付时间（北京时间）", "入账时间（北京时间）", "关闭时间（北京时间）", "支付方式", "实收金额", "实收币种", "汇率（1 USD 兑 CNY）"}}
	for _, order := range orders {
		user := users[order.UserID]
		trade := ""
		if order.ProviderTradeNo != nil {
			trade = *order.ProviderTradeNo
		}
		rows = append(rows, []string{
			CSVIdentifier(order.ID), CSVIdentifier(order.MerchantOrderNo), CSVIdentifier(trade), CSVIdentifier(order.UserID),
			user.Username, user.DisplayName, user.Email, order.ProductName, providerName(order.ProviderID),
			Decimal(order.AmountFen, 2, false), order.Currency, Decimal(order.CreditsMicrocredits, 6, true),
			ExportLabel(string(order.Status)), order.ProviderStatus, CSVTime(&order.CreatedAt), CSVTime(order.ProviderPaidAt),
			CSVTime(order.CreditedAt), CSVTime(order.ClosedAt), order.PaymentMethod,
			Decimal(order.ChargeAmountFen, 2, false), order.ChargeCurrency, FormatRate(order.ExchangeRateMicros),
		})
	}
	return rows
}

// ReconciliationCSVRows builds the reconciliation-run export rows.
func ReconciliationCSVRows(runs []model.PaymentReconciliationRun, providerName func(string) string) [][]string {
	rows := [][]string{{"对账记录ID", "账单日期", "支付渠道", "执行状态", "总笔数", "一致笔数", "自动补发笔数", "异常笔数", "失败原因", "发起人ID／系统", "开始时间（北京时间）", "完成时间（北京时间）"}}
	for _, run := range runs {
		startedBy := run.StartedBy
		if startedBy == "system" {
			startedBy = "系统"
		}
		rows = append(rows, []string{
			CSVIdentifier(run.ID), run.BillDate, providerName(run.ProviderID), ExportLabel(string(run.Status)),
			strconv.Itoa(run.TotalItems), strconv.Itoa(run.MatchItems), strconv.Itoa(run.RecoveredItems), strconv.Itoa(run.ErrorItems),
			run.Error, CSVIdentifier(startedBy), CSVTime(&run.StartedAt), CSVTime(run.CompletedAt),
		})
	}
	return rows
}

// ReconciliationItemCSVRows builds the per-item reconciliation export rows.
func ReconciliationItemCSVRows(run model.PaymentReconciliationRun, items []model.PaymentReconciliationItem, providerName func(string) string) [][]string {
	rows := [][]string{{"对账记录ID", "账单日期", "支付渠道", "本地订单ID", "商户订单号", "渠道交易号", "记录金额（元）", "金额来源", "币种", "对账结果", "是否已解决", "异常说明", "对账开始时间（北京时间）", "对账完成时间（北京时间）"}}
	for _, item := range items {
		source, resolved := "渠道账单", "否"
		if item.Result == model.PaymentReconciliationProviderRecordMissing {
			source = "本地订单"
		}
		if item.Resolved {
			resolved = "是"
		}
		rows = append(rows, []string{
			CSVIdentifier(run.ID), run.BillDate, providerName(run.ProviderID), CSVIdentifier(item.PaymentOrderID),
			CSVIdentifier(item.MerchantOrderNo), CSVIdentifier(item.ProviderTradeNo), Decimal(item.AmountFen, 2, false),
			source, item.Currency, ExportLabel(string(item.Result)), resolved, item.Detail,
			CSVTime(&run.StartedAt), CSVTime(run.CompletedAt),
		})
	}
	return rows
}

// EncodeCSV writes the rows as UTF-8 with BOM and CRLF, neutralizing cells that
// spreadsheets would interpret as formulas.
func EncodeCSV(rows [][]string) ([]byte, error) {
	var buffer bytes.Buffer
	buffer.WriteString("\xEF\xBB\xBF")
	writer := csv.NewWriter(&buffer)
	writer.UseCRLF = true
	for _, row := range rows {
		for i, value := range row {
			row[i] = CSVText(value)
		}
		if err := writer.Write(row); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	return buffer.Bytes(), writer.Error()
}

// CSVText prefixes cells that start with a formula character after leading
// whitespace/control characters are ignored.
func CSVText(value string) string {
	trimmed := strings.TrimLeftFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\uFEFF' })
	if strings.ContainsAny(value, "\t\r\n") || (trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0]))) {
		return "'" + value
	}
	return value
}

// CSVIdentifier forces numeric/scientific identifiers to stay text. CSV cannot
// declare cell types; a literal apostrophe is safe for generic consumers.
func CSVIdentifier(value string) string {
	if value != "" {
		if _, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
			return "'" + value
		}
	}
	return value
}

// Decimal formats fixed-point integers without going through float64.
func Decimal(value int64, places int, trim bool) string {
	digits := strconv.FormatInt(value, 10)
	sign := ""
	if strings.HasPrefix(digits, "-") {
		sign, digits = "-", digits[1:]
	}
	if len(digits) <= places {
		digits = strings.Repeat("0", places+1-len(digits)) + digits
	}
	result := sign + digits[:len(digits)-places] + "." + digits[len(digits)-places:]
	if trim {
		result = strings.TrimRight(strings.TrimRight(result, "0"), ".")
	}
	return result
}

// CSVTime formats an optional timestamp in the bill timezone.
func CSVTime(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.In(billLocation).Format("2006-01-02 15:04:05")
}

// ProviderName resolves the display name of a provider, falling back to its id.
func ProviderName(registry *Registry, id string) string {
	if registry != nil {
		if provider, ok := registry.Get(id); ok {
			return provider.Descriptor().Name
		}
	}
	return id
}

// ExportLabel maps status and result codes to their admin display labels.
func ExportLabel(value string) string {
	labels := map[string]string{"created": "创建中", "pending": "待支付", "closing": "关单中", "closed": "已关闭", "credited": "已入账", "create_failed": "下单失败", "running": "执行中", "completed": "已完成", "failed": "失败", "matched": "一致", "recovered": "已自动补发", "local_order_not_found": "本地订单缺失", "provider_record_missing": "渠道记录缺失", "amount_mismatch": "金额不一致", "trade_no_mismatch": "交易号不一致", "credit_failed": "补发失败"}
	if label, ok := labels[value]; ok {
		return label
	}
	return value
}
