package model

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const routingConfigMigration = "routing_config_v41"

// migrateRoutingConfig materializes the old ticket counts and renames built-in
// lanes together. The marker and changes commit together, including when the
// outer schema upgrade is retried after a later step fails.
func migrateRoutingConfig(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		marker := SchemaVersion{Scope: routingConfigMigration, Version: 41, AppliedAt: time.Now().UTC()}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&marker)
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}

		for _, table := range []string{"abilities", "channels"} {
			result := tx.Table(table).Where("weight > ?", int64(math.MaxInt64-10)).Limit(1).Select("weight").Find(&[]int64{})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected > 0 {
				return fmt.Errorf("%s contains a weight too large to migrate", table)
			}
			if err := tx.Table(table).Where("1 = 1").UpdateColumn("weight", gorm.Expr("COALESCE(weight, 0) + 10")).Error; err != nil {
				return fmt.Errorf("migrate %s weights: %w", table, err)
			}
		}

		for _, column := range []struct{ table, field string }{
			{"abilities", `"group"`},
			{"tokens", `"group"`},
			{"model_sell_prices", "channel_group"},
			{"price_plans", "lanes"},
			{"route_health_state", "lane"},
			{"route_observation", "lane"},
			{"route_observation_check", "lane"},
		} {
			query := fmt.Sprintf(
				"UPDATE %s SET %s = CASE LOWER(TRIM(%s)) WHEN 'direct' THEN 'stable' ELSE 'agent' END WHERE LOWER(TRIM(%s)) IN ('direct','cheap','eco')",
				column.table, column.field, column.field, column.field)
			if err := tx.Exec(query).Error; err != nil {
				return fmt.Errorf("migrate %s.%s (check for conflicting lane rows): %w", column.table, column.field, err)
			}
		}
		if err := migrateChannelLaneAssignments(tx); err != nil {
			return err
		}
		if err := migrateTokenLanePreferences(tx); err != nil {
			return err
		}
		return migrateLaneRegistryOption(tx)
	})
}

func migrateChannelLaneAssignments(tx *gorm.DB) error {
	var channels []Channel
	if err := tx.Unscoped().Select("id", `"group"`).Find(&channels).Error; err != nil {
		return err
	}
	for _, channel := range channels {
		groups := strings.Split(channel.Group, ",")
		for i, group := range groups {
			groups[i] = canonicalStoredLane(group)
		}
		if joined := strings.Join(groups, ","); joined != channel.Group {
			if err := tx.Unscoped().Model(&Channel{}).Where("id = ?", channel.Id).UpdateColumn("group", joined).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func migrateTokenLanePreferences(tx *gorm.DB) error {
	type row struct {
		ID           int `gorm:"primaryKey"`
		VendorGroups sql.NullString
		ModelLanes   sql.NullString
	}
	var tokens []row
	return tx.Table("tokens").Select("id", "vendor_groups", "model_lanes").
		Where("vendor_groups IS NOT NULL OR model_lanes IS NOT NULL").
		FindInBatches(&tokens, 500, func(batch *gorm.DB, _ int) error {
			for _, token := range tokens {
				updates := map[string]interface{}{}
				for column, raw := range map[string]sql.NullString{"vendor_groups": token.VendorGroups, "model_lanes": token.ModelLanes} {
					if !raw.Valid || raw.String == "" || raw.String == "null" {
						continue
					}
					values := map[string]json.RawMessage{}
					if err := json.Unmarshal([]byte(raw.String), &values); err != nil {
						return fmt.Errorf("read %s for key %d: %w", column, token.ID, err)
					}
					if !canonicalizeLanePreferences(values) {
						continue
					}
					data, err := json.Marshal(values)
					if err != nil {
						return err
					}
					updates[column] = string(data)
				}
				if len(updates) > 0 {
					if err := batch.Table("tokens").Where("id = ?", token.ID).UpdateColumns(updates).Error; err != nil {
						return err
					}
				}
			}
			return nil
		}).Error
}

func canonicalizeLanePreferences(values map[string]json.RawMessage) bool {
	changed := false
	for key, raw := range values {
		var lane string
		if json.Unmarshal(raw, &lane) == nil {
			if name := canonicalStoredLane(lane); name != lane {
				data, _ := json.Marshal(name)
				values[key] = data
				changed = true
			}
			continue
		}
		// Some installations still have the older object form for vendor preferences.
		var legacy map[string]json.RawMessage
		if json.Unmarshal(raw, &legacy) == nil && canonicalizeLanePreferences(legacy) {
			data, _ := json.Marshal(legacy)
			values[key] = data
			changed = true
		}
	}
	return changed
}

func migrateLaneRegistryOption(tx *gorm.DB) error {
	var option Option
	result := tx.Where("key = ?", "ChannelLanes").Limit(1).Find(&option)
	if result.Error != nil || result.RowsAffected == 0 || strings.TrimSpace(option.Value) == "" {
		return result.Error
	}
	var entries []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(option.Value), &entries); err != nil {
		return fmt.Errorf("read ChannelLanes: %w", err)
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		var slug string
		if err := json.Unmarshal(entry["slug"], &slug); err != nil {
			return fmt.Errorf("read ChannelLanes slug: %w", err)
		}
		name := NormalizeChannelLane(slug)
		if seen[name] {
			return fmt.Errorf("conflicting ChannelLanes entries for %q", name)
		}
		seen[name] = true
		if name != slug {
			data, _ := json.Marshal(name)
			entry["slug"] = data
		}
	}
	data, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	return tx.Model(&Option{}).Where("key = ?", option.Key).UpdateColumn("value", string(data)).Error
}

func canonicalStoredLane(lane string) string {
	switch strings.ToLower(strings.TrimSpace(lane)) {
	case "direct":
		return ChannelLaneStable
	case "cheap", "eco":
		return ChannelLaneAgent
	default:
		return lane
	}
}
