package model

import (
	"strings"
	"sync"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/publicsite"
)

func normalizeModelName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	start := 0
	digit := func(c byte) bool { return '0' <= c && c <= '9' }
	for i := 1; i+1 < len(name); i++ {
		if name[i] == '.' && digit(name[i-1]) && digit(name[i+1]) {
			b.WriteString(name[start:i])
			b.WriteByte('-')
			start = i + 1
		}
	}
	if start == 0 {
		return name
	}
	b.WriteString(name[start:])
	return b.String()
}

// ResolveRequestedModel keeps exact (including pricing-family) matches cheap.
// A miss scans the current requestable names without retaining aliases.
func ResolveRequestedModel(requested string) (string, bool) {
	if IsModelRequestable(requested) {
		return strings.TrimSpace(requested), true
	}
	name := normalizeModelName(requested)
	if name == "" || IsRetiredModelName(requested) {
		return requested, false
	}
	match, ambiguous := matchModelName(name)
	if ambiguous {
		return requested, false
	}
	if match != "" {
		return match, true
	}
	vendor, suffix, ok := strings.Cut(requested, "/")
	if !ok || strings.TrimSpace(vendor) == "" || IsRetiredModelName(suffix) {
		return requested, false
	}
	match, ambiguous = matchModelName(normalizeModelName(suffix))
	if ambiguous || match == "" {
		return requested, false
	}
	_, owner := GetModelVendorMeta(match)
	slug := publicsite.MakerSlug(owner)
	if strings.TrimSpace(owner) == "" || slug == "" || slug != publicsite.MakerSlug(vendor) {
		return requested, false
	}
	return match, true
}

func matchModelName(normalized string) (match string, ambiguous bool) {
	modelEnableGroupsLock.RLock()
	defer modelEnableGroupsLock.RUnlock()
	for name := range modelEnableGroups {
		if normalizeModelName(name) == normalized && !IsRetiredModelName(name) {
			if match != "" {
				return "", true
			}
			match = name
		}
	}
	return match, false
}

// ModelInCatalog reports whether a listed model still has a configured route.
func ModelInCatalog(name string) bool {
	modelEnableGroupsLock.RLock()
	defer modelEnableGroupsLock.RUnlock()
	_, configured := configuredModels[strings.TrimSpace(name)]
	return configured && !IsRetiredModelName(name)
}

// SuggestModelName is only for a final 404. Require a unique single edit
// on a reasonably long ID, never a completion of an unspecified version.
func SuggestModelName(requested string) string {
	name := normalizeModelName(requested)
	if len(name) < 5 || IsRetiredModelName(requested) {
		return ""
	}
	modelEnableGroupsLock.RLock()
	defer modelEnableGroupsLock.RUnlock()
	var suggestion string
	for candidate := range modelEnableGroups {
		if !oneModelEdit(name, normalizeModelName(candidate)) || IsRetiredModelName(candidate) {
			continue
		}
		if suggestion != "" {
			return ""
		}
		suggestion = candidate
	}
	return suggestion
}

func oneModelEdit(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) > 1 {
		return false
	}
	for i := 0; i < len(a); i++ {
		if a[i] != b[i] {
			if len(a) == len(b) {
				return a[i+1:] == b[i+1:]
			}
			return a[i:] == b[i+1:]
		}
	}
	return len(a) != len(b)
}

var modelNameCollisionWarning sync.Once

func warnModelNameCollision(rows []Pricing) {
	// This validation runs at catalog refresh, never during lookup.
	seen := make(map[string]struct{}, len(rows))
	for i := range rows {
		key := normalizeModelName(rows[i].ModelName)
		if _, ok := seen[key]; ok {
			modelNameCollisionWarning.Do(func() {
				common.SysLog("ambiguous catalog model spelling: " + key)
			})
			return
		}
		seen[key] = struct{}{}
	}
}
