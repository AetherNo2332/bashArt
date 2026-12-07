package ecommerceagent

import (
	"fmt"
	"strings"
)

func SafeRecommendationPrompt(prompt string) bool {
	if !strings.Contains(prompt, "same product as reference image, identical shape/color/logo placement") {
		return false
	}
	lower := strings.ToLower(prompt)
	for _, bad := range []string{"best seller", "no.1", "fda approved", "price", "discount", "certified"} {
		if strings.Contains(lower, bad) {
			return false
		}
	}
	return true
}

func NormalizeRecommendations(proposed []Recommendation) bool {
	if len(proposed) < 4 || len(proposed) > 6 {
		return false
	}
	for i := range proposed {
		recommendation := &proposed[i]
		recommendation.ID = fmt.Sprintf("r%d", i+1)
		if recommendation.Label == "" || recommendation.Style == "" || recommendation.Why == "" || !SafeRecommendationPrompt(recommendation.PreviewPrompt) || recommendation.AspectRatio == "" {
			return false
		}
		if recommendation.Pages < 1 || recommendation.Pages > 15 {
			recommendation.Pages = 1
		}
	}
	return true
}
