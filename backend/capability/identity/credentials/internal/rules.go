package internal

import "unicode/utf8"

// UsernamePattern documents the one accepted username shape.
const UsernamePattern = "^[a-zA-Z0-9_-]{3,32}$"

// Password bounds. The rune floor stops trivial passwords; the byte ceiling is
// bcrypt's input limit and must be checked explicitly because bcrypt truncates
// instead of failing in some versions.
const (
	MinPasswordRunes = 8
	MaxPasswordBytes = 72

	minUsernameLen = 3
	maxUsernameLen = 32
)

// ValidUsername validates the shape manually: a package-level compiled regexp
// would be mutable global state, and the character set is tiny.
func ValidUsername(username string) bool {
	if len(username) < minUsernameLen || len(username) > maxUsernameLen {
		return false
	}
	for i := 0; i < len(username); i++ {
		c := username[i]
		switch {
		case c >= 'a' && c <= 'z':
		case c >= 'A' && c <= 'Z':
		case c >= '0' && c <= '9':
		case c == '_' || c == '-':
		default:
			return false
		}
	}
	return true
}

// ValidPassword enforces ">= 8 runes" and "<= 72 UTF-8 bytes" in that order of
// reasoning; the byte check is what rejects a passphrase of 25 CJK characters.
func ValidPassword(password string) bool {
	if utf8.RuneCountInString(password) < MinPasswordRunes {
		return false
	}
	return len(password) <= MaxPasswordBytes
}
