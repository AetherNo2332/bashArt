package mediaflow

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/provider"
)

type visionBudget struct {
	MaxImages int `json:"maxImages"`
	MaxCost   int `json:"maxCost"`
}
type imageObservation struct {
	Text      string `json:"text"`
	Signature string `json:"signature,omitempty"`
}
type imageInspection struct {
	Receipt     map[string]any `json:"receipt"`
	ImageURL    string         `json:"imageUrl"`
	ResourceSHA string         `json:"resourceSha"`
	Summary     map[string]any `json:"summary"`
	CacheKey    string         `json:"cacheKey"`
}
type Inspection struct {
	Receipt     json.RawMessage
	ImageURL    string
	ResourceSHA string
	Summary     json.RawMessage
	CacheKey    string
}

func (s *mediaState) cloudAgentImageInspectionCalls() int {
	if s == nil {
		return 0
	}
	if s.ImageInspectCalls > 0 {
		return s.ImageInspectCalls
	}
	total := 0
	for _, count := range s.ImageInspectCounts {
		if count > 0 {
			total += count
		}
	}
	return total
}
func (s *mediaState) cloudAgentImageInspectionCount(nodeID string) int {
	if s == nil {
		return 0
	}
	return s.ImageInspectCounts[nodeID]
}
func (s *mediaState) cloudAgentImageObservationFor(nodeID, signature string) string {
	if s == nil {
		return ""
	}
	observation, ok := s.ImageObservations[nodeID]
	if !ok {
		return ""
	}
	if signature != "" && observation.Signature != "" && observation.Signature != signature {
		delete(s.ImageObservations, nodeID)
		return ""
	}
	return strings.TrimSpace(observation.Text)
}
func (s *mediaState) noteImage(nodeID, signature string, attached bool) {
	if s.ImageInspectCalls <= 0 {
		s.ImageInspectCalls = s.cloudAgentImageInspectionCalls()
	}
	s.ImageInspectCalls++
	if !attached {
		return
	}
	if s.ImageInspectCounts == nil {
		s.ImageInspectCounts = map[string]int{}
	}
	s.ImageInspectCounts[nodeID]++
	s.cloudAgentImageObservationFor(nodeID, signature)
	if signature != "" {
		if s.ImageObservationSignatures == nil {
			s.ImageObservationSignatures = map[string]string{}
		}
		s.ImageObservationSignatures[nodeID] = signature
	}
	if _, exists := s.ImageObservations[nodeID]; !exists && !contains(s.PendingImageObservations, nodeID) {
		s.PendingImageObservations = append(s.PendingImageObservations, nodeID)
	}
}
func (s *mediaState) recordObservations(text string, hasToolCalls bool) int {
	delivered := s.PendingImageObservations
	s.PendingImageObservations = nil
	if !hasToolCalls || strings.TrimSpace(text) == "" {
		return 0
	}
	if s.ImageObservations == nil {
		s.ImageObservations = map[string]imageObservation{}
	}
	recorded := 0
	single := len(delivered) == 1 && s.AgentImagesInContext <= 1
	for _, nodeID := range delivered {
		if _, exists := s.ImageObservations[nodeID]; exists {
			continue
		}
		observation := cloudAgentObservationForNode(text, nodeID, single)
		if observation == "" {
			continue
		}
		s.ImageObservations[nodeID] = imageObservation{Text: observation, Signature: s.ImageObservationSignatures[nodeID]}
		recorded++
	}
	return recorded
}

type DeliveredImage struct {
	NodeID       string
	SHA256       string
	ComparisonID string
	Forced       bool
}

// RecordVisionDelivery accepts facts projected from the request actually sent.
// Tool success or a queued attachment cannot count as model delivery.
func RecordVisionDelivery(checkpoint json.RawMessage, images []DeliveredImage, imagesInContext int) (Commit, error) {
	s, err := decodeState(checkpoint)
	if err != nil {
		return Commit{}, err
	}
	delivered := map[string]bool{}
	if s.DeliveredImageSHAs == nil {
		s.DeliveredImageSHAs = map[string]string{}
	}
	if s.DeliveredImageComparisons == nil {
		s.DeliveredImageComparisons = map[string]string{}
	}
	for _, image := range images {
		if image.NodeID == "" || !validSHA(image.SHA256) {
			continue
		}
		delivered[image.NodeID] = true
		s.DeliveredImageSHAs[image.NodeID] = image.SHA256
		if image.Forced && image.ComparisonID != "" {
			s.DeliveredImageComparisons[image.ComparisonID] = image.SHA256
		}
	}
	kept := []string{}
	for _, id := range s.PendingImageObservations {
		if delivered[id] {
			kept = append(kept, id)
		}
	}
	s.PendingImageObservations = kept
	s.AgentImagesInContext = imagesInContext
	return s.commit()
}
func RecordImageObservations(checkpoint json.RawMessage, text string, hasToolCalls bool) (Commit, int, error) {
	s, err := decodeState(checkpoint)
	if err != nil {
		return Commit{}, 0, err
	}
	count := s.recordObservations(text, hasToolCalls)
	commit, err := s.commit()
	return commit, count, err
}
func validSHA(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
			return false
		}
	}
	return true
}

// VisionStats projects one persisted inspection receipt without re-decoding
// the checkpoint. It is the only receipt-to-budget projection.
func VisionStats(receipt map[string]any) provider.VisionImageStats {
	return visionStats(receipt)
}

func visionStats(receipt map[string]any) provider.VisionImageStats {
	number := func(value any) int {
		switch n := value.(type) {
		case int:
			return n
		case int64:
			return int(n)
		case float64:
			return int(n)
		case float32:
			return int(n)
		}
		return 0
	}
	return provider.VisionImageStats{Bytes: int64(number(receipt["bytes"])), Width: float64(number(receipt["width"])), Height: float64(number(receipt["height"]))}
}
