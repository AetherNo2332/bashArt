package previs

// DefaultPosition keeps actors and character primitives at the scene origin so
// a newly created performer never lands on a manually supplied offset.
func DefaultPosition(kind, primitive string, position []float64) []float64 {
	if kind == "actor" || primitive == "character" {
		return []float64{0, 0, 0}
	}
	return position
}

// ActorColors is the stable actor palette; each new actor takes the next color
// from the current actor count.
var ActorColors = []string{"#2f7de1", "#d84949", "#dfae3f", "#34a276", "#8b5cf6", "#e879f9"}

// ObjectColor returns the default accent color of a new scene object. Non-actor
// kinds share the neutral scene color.
func ObjectColor(items []map[string]any, kind string) string {
	defaultColor := "#8795a5"
	if kind == "actor" {
		actorCount := 0
		for _, object := range items {
			if textValue(object["kind"]) == "actor" {
				actorCount++
			}
		}
		defaultColor = ActorColors[actorCount%len(ActorColors)]
	}
	return defaultColor
}

// textValue mirrors the document string projection without importing app.
func textValue(value any) string {
	result, _ := value.(string)
	return result
}
