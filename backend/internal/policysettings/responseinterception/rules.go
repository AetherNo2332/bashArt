package responseinterception

import (
	"fmt"
	"strings"
)

func interceptResponseMessage(setting Setting, raw string) string {
	lower := strings.ToLower(raw)
	for _, rule := range setting.Rules {
		if strings.Contains(lower, strings.ToLower(rule.Contains)) {
			return rule.Replace
		}
	}
	return raw
}

func normalizeResponseInterceptionSetting(value Setting) Setting {
	if value.Rules == nil {
		value.Rules = []Rule{}
	}
	for index := range value.Rules {
		value.Rules[index].Contains = strings.TrimSpace(value.Rules[index].Contains)
		value.Rules[index].Replace = strings.TrimSpace(value.Rules[index].Replace)
	}
	return value
}

func validateResponseInterceptionSetting(value Setting) error {
	if len(value.Rules) > maxResponseInterceptionRules {
		return fmt.Errorf("模型响应拦截规则不能超过 %d 条", maxResponseInterceptionRules)
	}
	for index, rule := range value.Rules {
		if rule.Contains == "" {
			return fmt.Errorf("第 %d 条拦截规则的匹配文案不能为空", index+1)
		}
		if len([]rune(rule.Contains)) > maxResponseInterceptionTextRunes {
			return fmt.Errorf("第 %d 条拦截规则的匹配文案不能超过 %d 个字符", index+1, maxResponseInterceptionTextRunes)
		}
		if rule.Replace == "" {
			return fmt.Errorf("第 %d 条拦截规则的替换文案不能为空", index+1)
		}
		if len([]rune(rule.Replace)) > maxResponseInterceptionReplaceRunes {
			return fmt.Errorf("第 %d 条拦截规则的替换文案不能超过 %d 个字符", index+1, maxResponseInterceptionReplaceRunes)
		}
	}
	return nil
}
