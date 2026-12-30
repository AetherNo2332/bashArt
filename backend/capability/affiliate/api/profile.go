// axis: affiliate.api.profile | root: CodeCharset

package api

// Profile code vocabulary. The promoter code is the short, lowercase,
// unambiguous token a referred user binds; its character set deliberately
// excludes visually confusable digits and letters.
const (
	// CodeCharset is the alphabet of a promoter code.
	CodeCharset = "abcdefghjkmnpqrstuvwxyz23456789"
	// CodeLength is the code length in characters.
	CodeLength = 8
	// MaxCodeRetries bounds code-generation retries on a unique-index conflict.
	MaxCodeRetries = 5
)
