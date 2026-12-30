package httpapi

// Patterns are the addresses of the API.
func Patterns() []string {
	var out []string
	for _, r := range new(server).routes() {
		out = append(out, r.pattern)
	}
	return out
}
