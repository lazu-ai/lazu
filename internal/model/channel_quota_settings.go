package model

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"

	"github.com/lazu-ai/lazu/internal/dto"
)

func channelQuotaFields(raw string) (map[string]json.RawMessage, map[string]json.RawMessage, error) {
	var settings, quota map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return nil, nil, err
	}
	for key, value := range settings {
		if strings.EqualFold(key, "quota_pacing") {
			if err := json.Unmarshal(value, &quota); err != nil {
				return nil, nil, err
			}
			delete(settings, key)
		}
	}
	return settings, quota, nil
}

func quotaToken(quota map[string]json.RawMessage) (token string, clear bool) {
	for key, value := range quota {
		switch strings.ToLower(key) {
		case "status_token":
			_ = json.Unmarshal(value, &token)
		case "clear_status_token":
			_ = json.Unmarshal(value, &clear)
		}
	}
	return token, clear
}

func writeChannelQuotaSettings(settings, quota map[string]json.RawMessage) string {
	raw, _ := json.Marshal(quota)
	settings["quota_pacing"] = raw
	raw, _ = json.Marshal(settings)
	return string(raw)
}

func stripQuotaToken(quota map[string]json.RawMessage) {
	for key := range quota {
		switch strings.ToLower(key) {
		case "status_token", "status_token_configured", "clear_status_token":
			delete(quota, key)
		}
	}
}

func RedactChannelQuotaSettings(raw string) string {
	if raw == "" {
		return raw
	}
	settings, quota, err := channelQuotaFields(raw)
	if err != nil {
		return "{}"
	}
	if quota == nil {
		return raw
	}
	token, _ := quotaToken(quota)
	stripQuotaToken(quota)
	quota["status_token_configured"], _ = json.Marshal(token != "")
	return writeChannelQuotaSettings(settings, quota)
}

func MergeChannelQuotaToken(raw, previous string) string {
	if raw == "" || previous == "" && raw == "{}" {
		return raw
	}
	settings, quota, err := channelQuotaFields(raw)
	if err != nil {
		return raw // The write path validates settings before merging.
	}
	_, priorQuota, _ := channelQuotaFields(previous)
	token, clear := quotaToken(quota)
	if quota == nil {
		priorToken, _ := quotaToken(priorQuota)
		if priorToken == "" {
			return raw
		}
		// An older client can update other settings without erasing the
		// quota configuration or its credential.
		if settings == nil {
			settings = make(map[string]json.RawMessage)
		}
		quota = priorQuota
	}
	if token == "" && !clear {
		token, _ = quotaToken(priorQuota)
	}
	stripQuotaToken(quota)
	if token != "" {
		quota["status_token"], _ = json.Marshal(token)
	}
	return writeChannelQuotaSettings(settings, quota)
}

func (channel *Channel) QuotaPacingView() *dto.QuotaPacingConfig {
	var settings dto.ChannelOtherSettings
	_ = json.Unmarshal([]byte(RedactChannelQuotaSettings(channel.OtherSettings)), &settings)
	return settings.QuotaPacing
}

// VersionPoolEdit runs under the existing channel row lock. Only the server
// can supply history. Retain one predecessor, never a recursive snapshot.
func VersionPoolEdit(raw, previous string) (string, error) {
	if raw == "" {
		return raw, nil
	}
	settings, quota, err := channelQuotaFields(raw)
	if err != nil {
		return "", err
	}
	read := func(q map[string]json.RawMessage) (*dto.PoolPolicy, error) {
		var p *dto.PoolPolicy
		found := false
		for k, v := range q {
			if !strings.EqualFold(k, "pool") {
				continue
			}
			if found {
				return nil, errors.New("duplicate pool settings")
			}
			found = true
			if err := json.Unmarshal(v, &p); err != nil {
				return nil, err
			}
			delete(q, k)
		}
		return p, nil
	}
	_, prior, _ := channelQuotaFields(previous)
	old, err := read(prior)
	if err != nil {
		return "", err
	}
	next, err := read(quota)
	if err != nil {
		return "", err
	}
	if next == nil && old == nil {
		return raw, nil
	}
	if next == nil || old != nil && next.Revision != old.Revision || old == nil && next.Revision != 0 {
		return "", errors.New("pool policy changed, reload before saving")
	}
	next.Previous = nil
	if old != nil {
		snapshot := old.Previous
		old.Previous = nil
		if reflect.DeepEqual(old, next) {
			next.Previous = snapshot
		} else {
			next.Previous, err = json.Marshal(old)
			if err != nil {
				return "", err
			}
			next.Revision++
		}
	} else {
		next.Revision = 1
	}
	quota["pool"], err = json.Marshal(next)
	if err != nil {
		return "", err
	}
	return writeChannelQuotaSettings(settings, quota), nil
}
