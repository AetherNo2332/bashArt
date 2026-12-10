package runtime

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"yingce/backend/internal/kernel"
)

func ValidateIdentifier(value, label string, maxRunes int) error {
	if value == "" || strings.TrimSpace(value) != value || !utf8.ValidString(value) {
		return kernel.BadAuthRequest(label + "不能为空、不能包含首尾空白或无效字符")
	}
	if utf8.RuneCountInString(value) > maxRunes {
		return kernel.BadAuthRequest(fmt.Sprintf("%s不能超过 %d 个字符", label, maxRunes))
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return kernel.BadAuthRequest(label + "不能包含控制字符")
		}
	}
	return nil
}
