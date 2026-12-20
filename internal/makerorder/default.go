// Package makerorder shares the console's maker slugs and default ranking with Go.
package makerorder

import (
	_ "embed"
	"encoding/json"
	"strings"
)

//go:embed default.json
var data []byte

// Default returns a fresh copy of the shipped order for each consumer.
func Default() []string {
	var keys []string
	if err := json.Unmarshal(data, &keys); err != nil {
		panic("makerorder/default.json: " + err.Error())
	}
	return keys
}

// Slug is the URL segment for a maker ("anthropic").
func Slug(maker string) string {
	slug := strings.ToLower(strings.TrimSpace(maker))
	if slug == "" {
		return "other"
	}
	var b strings.Builder
	for _, r := range slug {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}
