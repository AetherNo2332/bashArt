package preset

// FilterTools retains the source catalog order and explicit mandatory tools.
func FilterTools(tools, declared, mandatory []string) []string {
	allowed := make(map[string]bool, len(declared)+len(mandatory))
	for _, name := range declared {
		allowed[name] = true
	}
	for _, name := range mandatory {
		allowed[name] = true
	}
	kept := make([]string, 0, len(tools))
	for _, name := range tools {
		if allowed[name] {
			kept = append(kept, name)
		}
	}
	return kept
}
