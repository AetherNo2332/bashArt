package payment

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const (
	// SettingsKey is the system setting key holding default top-up currency and
	// the admin-configured USD/CNY exchange rate.
	SettingsKey = "payment_settings"
	// RateScale is the fixed-point scale of the exchange rate: 1 USD equals
	// RateMicros/1e6 CNY.
	RateScale           = int64(1_000_000)
	maxRateMicros       = 10_000 * RateScale
	defaultCurrency     = model.PriceCurrencyUSD
	rateFractionMax     = 6
	rateInvalidError    = "USD/CNY 汇率必须是 0.000001 至 10000 之间、最多 6 位小数的数字"
	settingsInvalidText = "充值设置格式无效"
)

// Settings is the admin-configured top-up pricing default. UsdCnyRate is the
// decimal CNY amount for 1 USD; an empty value blocks cross-currency orders.
type Settings struct {
	DefaultCurrency string `json:"defaultCurrency"`
	UsdCnyRate      string `json:"usdCnyRate"`
}

// NormalizeCurrency maps empty input to the configured default currency and
// rejects currencies the wallet cannot price.
func NormalizeCurrency(value string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "":
		return defaultCurrency, nil
	case model.PriceCurrencyCNY:
		return model.PriceCurrencyCNY, nil
	case model.PriceCurrencyUSD:
		return model.PriceCurrencyUSD, nil
	default:
		return "", validation(ErrProductUnavailable, kernel.BadAuthRequest("充值货币只支持 CNY 或 USD"))
	}
}

// ParseRate converts a decimal exchange rate into fixed-point micros. It
// rejects scientific notation, negative values and more than six decimals so
// float rounding never reaches an amount calculation.
func ParseRate(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}
	whole, fraction, hasFraction := strings.Cut(value, ".")
	if whole == "" || len(whole) > 5 || (hasFraction && (fraction == "" || len(fraction) > rateFractionMax)) {
		return 0, kernel.BadAuthRequest(rateInvalidError)
	}
	for _, char := range whole + fraction {
		if char < '0' || char > '9' {
			return 0, kernel.BadAuthRequest(rateInvalidError)
		}
	}
	wholeValue, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, kernel.BadAuthRequest(rateInvalidError)
	}
	fractionValue := int64(0)
	if fraction != "" {
		padded := fraction + strings.Repeat("0", rateFractionMax-len(fraction))
		fractionValue, err = strconv.ParseInt(padded, 10, 64)
		if err != nil {
			return 0, kernel.BadAuthRequest(rateInvalidError)
		}
	}
	micros := wholeValue*RateScale + fractionValue
	if micros <= 0 || micros > maxRateMicros {
		return 0, kernel.BadAuthRequest(rateInvalidError)
	}
	return micros, nil
}

// FormatRate renders fixed-point micros without trailing zeros so persisted
// and echoed settings stay identical.
func FormatRate(micros int64) string {
	if micros <= 0 {
		return ""
	}
	text := fmt.Sprintf("%d.%06d", micros/RateScale, micros%RateScale)
	return strings.TrimSuffix(strings.TrimRight(text, "0"), ".")
}

// NormalizeSettings validates and canonicalizes a settings document.
func NormalizeSettings(value Settings) (Settings, error) {
	currency, err := NormalizeCurrency(value.DefaultCurrency)
	if err != nil {
		return Settings{}, err
	}
	rate, err := ParseRate(value.UsdCnyRate)
	if err != nil {
		return Settings{}, err
	}
	return Settings{DefaultCurrency: currency, UsdCnyRate: FormatRate(rate)}, nil
}

// ConvertAmount converts a product amount in minor units into the provider
// settlement currency, rounding half up. It returns the charge amount and the
// rate snapshot used; same-currency conversions return rate 0.
func ConvertAmount(amountFen int64, from, to string, rateMicros int64) (int64, int64, error) {
	if from == to {
		return amountFen, 0, nil
	}
	if rateMicros <= 0 {
		return 0, 0, kernel.BadAuthRequest(fmt.Sprintf("该支付渠道以 %s 结算，管理员尚未配置 USD/CNY 汇率，暂不能购买 %s 商品", to, from))
	}
	amount := big.NewInt(amountFen)
	rate := big.NewInt(rateMicros)
	scale := big.NewInt(RateScale)
	numerator, denominator := new(big.Int), new(big.Int)
	switch {
	case from == model.PriceCurrencyUSD && to == model.PriceCurrencyCNY:
		numerator.Mul(amount, rate)
		denominator.Set(scale)
	case from == model.PriceCurrencyCNY && to == model.PriceCurrencyUSD:
		numerator.Mul(amount, scale)
		denominator.Set(rate)
	default:
		return 0, 0, kernel.BadAuthRequest(fmt.Sprintf("不支持从 %s 换算为 %s", from, to))
	}
	// Round half up: (n + d/2) / d.
	numerator.Add(numerator, new(big.Int).Quo(denominator, big.NewInt(2)))
	charge := new(big.Int).Quo(numerator, denominator)
	if !charge.IsInt64() || charge.Int64() <= 0 {
		return 0, 0, kernel.BadAuthRequest("换算后的支付金额无效，请检查汇率或商品价格")
	}
	return charge.Int64(), rateMicros, nil
}

// SettlementCurrency reads the host-defined settlementCurrency field; the
// empty value keeps the CNY default used by every official provider.
func SettlementCurrency(values Config) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(values["settlementCurrency"])) {
	case "", model.PriceCurrencyCNY:
		return model.PriceCurrencyCNY, nil
	case model.PriceCurrencyUSD:
		return model.PriceCurrencyUSD, nil
	default:
		return "", kernel.BadAuthRequest("渠道结算货币只支持 CNY 或 USD")
	}
}

// LoadSettings reads and normalizes the persisted settings singleton.
func LoadSettings(store SettingsStore) (Settings, error) {
	setting, err := store.SystemSetting(SettingsKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Settings{DefaultCurrency: defaultCurrency}, nil
	}
	if err != nil {
		return Settings{}, err
	}
	var value Settings
	if json.Unmarshal([]byte(setting.ValueJSON), &value) != nil {
		return Settings{}, errors.New(settingsInvalidText)
	}
	return NormalizeSettings(value)
}

// SaveSettings validates and replaces the settings singleton, preserving the
// original creation timestamp when the row already exists.
func SaveSettings(store SettingsStore, request Settings, actorID string) (Settings, error) {
	next, err := NormalizeSettings(request)
	if err != nil {
		return Settings{}, err
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return Settings{}, err
	}
	setting := model.SystemSetting{Key: SettingsKey, ValueJSON: string(encoded), UpdatedBy: actorID}
	current, err := store.SystemSetting(SettingsKey)
	if err == nil {
		setting.CreatedAt = current.CreatedAt
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return Settings{}, err
	}
	if err := store.SaveSystemSetting(&setting); err != nil {
		return Settings{}, err
	}
	return next, nil
}
