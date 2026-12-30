// axis: identity.api.agreement | root: AgreementLimits

package api

import (
	"fmt"
	"unicode/utf8"
)

// Registration agreement text limits (ruling S4). They are the single source of
// the agreement title / content bounds; policysettings validates against the
// same validator instead of mirroring the numbers.
const (
	AgreementMaxTitleRunes   = 60
	AgreementMaxContentRunes = 20000
)

// AgreementLimits is the stateless agreement-text validator.
type AgreementLimits struct{}

// Validate checks the title and content against the rune bounds. A violation
// is api.ErrInvalid; an empty title or content is accepted (the policy layer
// decides whether either is required).
func (AgreementLimits) Validate(title, content string) error {
	if utf8.RuneCountInString(title) > AgreementMaxTitleRunes {
		return fmt.Errorf("%w: agreement title exceeds %d runes", ErrInvalid, AgreementMaxTitleRunes)
	}
	if utf8.RuneCountInString(content) > AgreementMaxContentRunes {
		return fmt.Errorf("%w: agreement content exceeds %d runes", ErrInvalid, AgreementMaxContentRunes)
	}
	return nil
}
