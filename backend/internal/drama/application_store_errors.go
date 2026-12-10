package drama

import "errors"

var (
	ErrDramaJobChanged             = errors.New("drama job changed")
	ErrRecordNotFound              = errors.New("drama record not found")
	ErrProjectNameConflict         = errors.New("drama project name conflict")
	ErrDramaDraftStarted           = errors.New("drama draft started")
	ErrDramaPlanPending            = errors.New("drama plan pending")
	ErrDramaLastEpisode            = errors.New("drama last episode")
	ErrDramaEpisodeBusy            = errors.New("drama episode busy")
	ErrDramaEpisodeConfirmRequired = errors.New("drama episode confirmation required")
	ErrDramaChaptersChanged        = errors.New("drama chapters changed")
)

// A patch increment is a value operation, never executable SQL. The cmd store
// adapter accepts it only on the original image_version column.
type patchIncrement struct {
	Increment int64 `json:"$increment"`
}

func incrementValue(value int64) patchIncrement { return patchIncrement{Increment: value} }
