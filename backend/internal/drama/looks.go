package drama

import (
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

// Character looks (妆造): one character (kind=character, ParentID="") may own
// several look rows (kind=character, ParentID=character, LookName=look). A look
// carries only that outfit's appearance and reference image; name, aliases and
// voice stay on the character. The script picks the default look per episode
// chapter, a shot may pick another, and segment videos use the shot's look.

// LooksForCharacter returns one character's look rows, without the character
// itself, in position order.
func LooksForCharacter(casts []model.DramaCast, characterID string) []model.DramaCast {
	looks := []model.DramaCast{}
	for _, cast := range casts {
		if cast.Kind == "character" && cast.ParentID == characterID {
			looks = append(looks, cast)
		}
	}
	return looks
}

// ResolveShotLook picks the look row a shot's character actually uses: an
// explicit look name wins, otherwise the episode's default look, otherwise the
// character itself (empty string). chapters are 1-based chapter numbers of the
// episode and feed the default-look range.
func ResolveShotLook(character model.DramaCast, looks []model.DramaCast, chosenLookName string, chapters []int) string {
	if name := strings.TrimSpace(chosenLookName); name != "" && production.IsBaseLookName(name) {
		return ""
	}
	if len(looks) == 0 {
		return ""
	}
	if name := strings.TrimSpace(chosenLookName); name != "" && !production.IsBaseLookName(name) {
		for _, look := range looks {
			if production.NormalizeName(look.LookName) == production.NormalizeName(name) {
				return look.ID
			}
		}
	}
	return production.DefaultLook(lookRanges(looks), chapters)
}

// lookRanges converts look rows to chapter ranges for the default-look picker.
func lookRanges(looks []model.DramaCast) []production.LookRange {
	ranges := make([]production.LookRange, 0, len(looks))
	for _, look := range looks {
		ranges = append(ranges, production.LookRange{ID: look.ID, From: look.LookFromChapter, To: look.LookToChapter})
	}
	return ranges
}
