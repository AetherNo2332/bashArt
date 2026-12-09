package read

import "errors"

// ErrInvalidPage 是负偏移/非法分页参数。
var ErrInvalidPage = errors.New("read page range is invalid")

// Page is one rune-based read page.
type Page struct {
	Offset     int
	Limit      int
	Content    string
	HasMore    bool
	TotalRunes int
}

// Paginate pages text by runes. offset/limit are shared by content and skill
// reads; a zero limit takes defaultLimit and any limit above maxLimit fails.
func Paginate(content string, offset, limit, defaultLimit, maxLimit int) (Page, error) {
	if offset < 0 || limit < 0 || (maxLimit > 0 && limit > maxLimit) {
		return Page{}, ErrInvalidPage
	}
	if limit == 0 {
		limit = defaultLimit
	}
	runes := []rune(content)
	if offset > len(runes) {
		offset = len(runes)
	}
	end := offset + limit
	if end > len(runes) {
		end = len(runes)
	}
	return Page{Offset: offset, Limit: limit, Content: string(runes[offset:end]), HasMore: end < len(runes), TotalRunes: len(runes)}, nil
}

// ValidateOffsets rejects negative canvas pagination offsets.
func ValidateOffsets(values ...int) error {
	for _, value := range values {
		if value < 0 {
			return ErrInvalidPage
		}
	}
	return nil
}
