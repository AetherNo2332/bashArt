package workspace

import (
	"errors"
	"math"
	"regexp"
	"strings"

	"golang.org/x/text/language"
)

// languageTagPattern mirrors the BCP-47 subset accepted by the preferences API.
var languageTagPattern = regexp.MustCompile(`^[a-zA-Z]{2,3}(-[a-zA-Z]{4})?(-[a-zA-Z]{2}|-[0-9]{3})?$`)

var (
	// ErrInvalidPreferences rejects unknown tone/verbosity/format values or revisions.
	ErrInvalidPreferences = errors.New("invalid agent shared preferences")
	// ErrPreferencesConflict marks a stale revision write.
	ErrPreferencesConflict = errors.New("agent shared preferences conflict")
)

// Preferences is the account-scoped output preference snapshot.
type Preferences struct {
	Language  string
	Tone      string
	Verbosity string
	Format    string
	Revision  int64
}

// NormalizePreferences validates and canonicalizes the preference payload. An
// empty language stays empty; a present language must be a valid tag and is
// normalized to its canonical form.
func NormalizePreferences(prefs Preferences) (Preferences, error) {
	if prefs.Revision < 0 || prefs.Revision == math.MaxInt64 {
		return Preferences{}, ErrInvalidPreferences
	}
	if prefs.Language != "" {
		tag, err := language.Parse(prefs.Language)
		if !languageTagPattern.MatchString(prefs.Language) || err != nil {
			return Preferences{}, ErrInvalidPreferences
		}
		prefs.Language = tag.String()
	}
	if !validPreference(prefs.Tone, "neutral", "professional", "casual") ||
		!validPreference(prefs.Verbosity, "concise", "balanced", "detailed") ||
		!validPreference(prefs.Format, "auto", "prose", "bullets") {
		return Preferences{}, ErrInvalidPreferences
	}
	return prefs, nil
}

func validPreference(value string, options ...string) bool {
	if value == "" {
		return true
	}
	for _, option := range options {
		if value == option {
			return true
		}
	}
	return false
}

// ValidateOwner rejects writes without an authenticated account.
func ValidateOwner(userID string) error {
	if strings.TrimSpace(userID) == "" {
		return ErrIncompleteScope
	}
	return nil
}
