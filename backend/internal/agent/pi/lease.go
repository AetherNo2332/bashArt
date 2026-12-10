package pi

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

// LeaseDuration is the worker renewal period used by claim and recovery.
const LeaseDuration = 45 * time.Second

// ParseLeaseOwner accepts a legacy worker ID or a worker ID fenced by @epoch.
// Legacy IDs retain their original bytes, including surrounding whitespace.
func ParseLeaseOwner(owner string) (string, int64, bool, error) {
	separator := strings.LastIndex(owner, "@")
	if separator < 0 {
		if strings.TrimSpace(owner) == "" {
			return "", 0, false, errors.New("empty Pi worker owner")
		}
		return owner, 0, false, nil
	}
	workerID := strings.TrimSpace(owner[:separator])
	epochText := strings.TrimSpace(owner[separator+1:])
	epoch, err := strconv.ParseInt(epochText, 10, 64)
	if workerID == "" || err != nil || epoch < 1 {
		return "", 0, true, errors.New("invalid Pi session lease epoch")
	}
	return workerID, epoch, true, nil
}
