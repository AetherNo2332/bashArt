package tool

// ModelRouteSupport is one fallback route's declared tool capability. A nil
// flag means the route did not constrain tool calling.
type ModelRouteSupport struct {
	ToolCallingSupported *bool
}

// ModelToolSupportFacts is the declared capability surface of the selected
// channel and every fallback route. ModelStep requires all of them to accept
// tools because a fallback route may serve the step.
type ModelToolSupportFacts struct {
	ChannelDeclared *bool
	Routes          []ModelRouteSupport
}

// ModelSupportsTools reports whether the selected model and every declared
// fallback route accept tool calls. Missing declarations are treated as
// supported, preserving the original fail-open capability read.
func ModelSupportsTools(facts ModelToolSupportFacts) bool {
	if facts.ChannelDeclared != nil && !*facts.ChannelDeclared {
		return false
	}
	for _, route := range facts.Routes {
		if route.ToolCallingSupported != nil && !*route.ToolCallingSupported {
			return false
		}
	}
	return true
}
