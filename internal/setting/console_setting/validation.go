package console_setting

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/lazu-ai/lazu/internal/types"
)

const announcementRetentionDays = 60

// Option keys the console settings are stored under. Validation failures name
// them in details.field so the console can point at the field it came from.
const (
	FieldAnnouncements = "console_setting.announcements"
	FieldFAQ           = "console_setting.faq"
)

// Rules a setting value can break, sent as details.rule with setting_invalid.
const (
	RuleFormat     = "format"
	RuleRequired   = "required"
	RuleTooLong    = "too_long"
	RuleNotAllowed = "not_allowed"
)

// invalidItem reports one list item's attribute. index is 1-based.
func invalidItem(field string, index int, item string, rule string, limit ...int) error {
	details := types.D{"field": field, "rule": rule, "index": index, "item": item}
	if len(limit) > 0 {
		details["limit"] = limit[0]
	}
	return types.Err(types.ErrorCodeSettingInvalid, details)
}

func tooMany(field string, limit int) error {
	return types.Err(types.ErrorCodeContentLimitExceeded, types.D{"field": field, "limit": limit})
}

func parseJSONArray(jsonStr string, field string) ([]map[string]interface{}, error) {
	var list []map[string]interface{}
	if err := json.Unmarshal([]byte(jsonStr), &list); err != nil {
		return nil, types.WrapErr(err, types.ErrorCodeSettingInvalid, types.D{"field": field, "rule": RuleFormat})
	}
	return list, nil
}

func getJSONList(jsonStr string) []map[string]interface{} {
	if jsonStr == "" {
		return []map[string]interface{}{}
	}
	var list []map[string]interface{}
	json.Unmarshal([]byte(jsonStr), &list)
	return list
}

func ValidateConsoleSettings(settingsStr string, settingType string) error {
	if settingsStr == "" {
		return nil
	}

	switch settingType {
	case "Announcements":
		return validateAnnouncements(settingsStr)
	case "FAQ":
		return validateFAQ(settingsStr)
	default:
		return fmt.Errorf("unknown console setting type %q", settingType)
	}
}

func validateAnnouncements(announcementsStr string) error {
	const field = FieldAnnouncements
	list, err := parseJSONArray(announcementsStr, field)
	if err != nil {
		return err
	}
	if len(list) > 100 {
		return tooMany(field, 100)
	}
	validTypes := map[string]bool{
		"default": true, "ongoing": true, "success": true, "warning": true, "error": true,
	}
	for i, ann := range list {
		content, ok := ann["content"].(string)
		if !ok || content == "" {
			return invalidItem(field, i+1, "content", RuleRequired)
		}
		publishDateAny, exists := ann["publishDate"]
		if !exists {
			return invalidItem(field, i+1, "publishDate", RuleRequired)
		}
		publishDateStr, ok := publishDateAny.(string)
		if !ok || publishDateStr == "" {
			return invalidItem(field, i+1, "publishDate", RuleRequired)
		}
		if _, err := time.Parse(time.RFC3339, publishDateStr); err != nil {
			return invalidItem(field, i+1, "publishDate", RuleFormat)
		}
		if t, exists := ann["type"]; exists {
			if typeStr, ok := t.(string); ok {
				if !validTypes[typeStr] {
					return invalidItem(field, i+1, "type", RuleNotAllowed)
				}
			}
		}
		if len(content) > 500 {
			return invalidItem(field, i+1, "content", RuleTooLong, 500)
		}
		if title, exists := ann["title"]; exists {
			if titleStr, ok := title.(string); ok && len(titleStr) > 80 {
				return invalidItem(field, i+1, "title", RuleTooLong, 80)
			}
		}
		if extra, exists := ann["extra"]; exists {
			if extraStr, ok := extra.(string); ok && len(extraStr) > 200 {
				return invalidItem(field, i+1, "extra", RuleTooLong, 200)
			}
		}
	}
	return nil
}

func validateFAQ(faqStr string) error {
	const field = FieldFAQ
	list, err := parseJSONArray(faqStr, field)
	if err != nil {
		return err
	}
	if len(list) > 100 {
		return tooMany(field, 100)
	}
	for i, faq := range list {
		question, ok := faq["question"].(string)
		if !ok || question == "" {
			return invalidItem(field, i+1, "question", RuleRequired)
		}
		answer, ok := faq["answer"].(string)
		if !ok || answer == "" {
			return invalidItem(field, i+1, "answer", RuleRequired)
		}
		if len(question) > 200 {
			return invalidItem(field, i+1, "question", RuleTooLong, 200)
		}
		if len(answer) > 1000 {
			return invalidItem(field, i+1, "answer", RuleTooLong, 1000)
		}
	}
	return nil
}

func getPublishTime(item map[string]interface{}) time.Time {
	if v, ok := item["publishDate"]; ok {
		if s, ok2 := v.(string); ok2 {
			if t, err := time.Parse(time.RFC3339, s); err == nil {
				return t
			}
		}
	}
	return time.Time{}
}

func normalizeAnnouncementsList(list []map[string]interface{}) []map[string]interface{} {
	cutoff := time.Now().AddDate(0, 0, -announcementRetentionDays)
	normalized := make([]map[string]interface{}, 0, len(list))

	for _, item := range list {
		publishTime := getPublishTime(item)
		if !publishTime.IsZero() && publishTime.Before(cutoff) {
			continue
		}
		normalized = append(normalized, item)
	}

	sort.SliceStable(normalized, func(i, j int) bool {
		return getPublishTime(normalized[i]).After(getPublishTime(normalized[j]))
	})

	return normalized
}

func NormalizeAnnouncementsJSONString(announcementsStr string) (string, []map[string]interface{}, bool, error) {
	if announcementsStr == "" {
		return "", []map[string]interface{}{}, false, nil
	}

	list, err := parseJSONArray(announcementsStr, FieldAnnouncements)
	if err != nil {
		return "", nil, false, err
	}

	normalized := normalizeAnnouncementsList(list)
	bytes, err := json.Marshal(normalized)
	if err != nil {
		return "", nil, false, err
	}

	normalizedJSON := string(bytes)
	if len(normalized) == 0 {
		normalizedJSON = ""
	}

	return normalizedJSON, normalized, normalizedJSON != announcementsStr, nil
}

func GetFAQ() []map[string]interface{} {
	return getJSONList(GetConsoleSetting().FAQ)
}
