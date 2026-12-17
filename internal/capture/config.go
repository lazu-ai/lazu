package capture

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/storage"
)

// RemoteEnabled is safe during scheduler setup, before the journal starts.
func RemoteEnabled() bool {
	return os.Getenv("LAZU_CAPTURE_MODE") != "" && common.GetEnvOrDefaultBool("LAZU_CAPTURE_UPLOAD", false)
}

// Empty mode preserves existing self-hosted configuration. A malformed
// opt-in fails closed at boot instead of silently reverting to plain JSONL.
func FromEnvironment() (*Journal, error) {
	mode := os.Getenv("LAZU_CAPTURE_MODE")
	if mode == "" {
		return nil, nil
	}
	if mode != "available" && mode != "packed" && mode != "durable" && mode != "read_only" {
		return nil, fmt.Errorf("invalid LAZU_CAPTURE_MODE")
	}
	if mode != "read_only" && !common.ModelLogEnabled {
		return nil, fmt.Errorf("LAZU_CAPTURE_MODE requires model logging to be enabled")
	}
	key, err := base64.StdEncoding.DecodeString(os.Getenv("LAZU_CAPTURE_KEY"))
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("LAZU_CAPTURE_KEY must encode 32 bytes in base64")
	}
	var projects map[int]bool
	all := strings.TrimSpace(os.Getenv("LAZU_CAPTURE_PROJECTS")) == "*"
	if !all {
		projects, err = ids("LAZU_CAPTURE_PROJECTS")
		if err != nil {
			return nil, err
		}
		if len(projects) == 0 && mode != "read_only" {
			return nil, fmt.Errorf("LAZU_CAPTURE_PROJECTS requires project IDs or explicit * for all projects")
		}
	}
	denied, err := ids("LAZU_CAPTURE_EXCLUDE_PROJECTS")
	if err != nil {
		return nil, err
	}
	users, err := ids("LAZU_CAPTURE_EXCLUDE_USERS")
	if err != nil {
		return nil, err
	}
	cutover, err := retentionCutover()
	if err != nil {
		return nil, err
	}
	cfg := Config{
		ShortFrom: cutover,
		Key:       key, Dir: filepath.Join(common.GetExportDir(), Directory), Durable: mode == "durable", KeepDays: common.RequestContentRetentionDays(),
		Allowed: func(r Ref) bool {
			return !denied[r.Project] && !users[r.Actor] && (all || projects[r.Project])
		},
		ReadOnly:   mode == "read_only",
		DiskPaused: func() bool { return common.GetSystemStatus().DiskUsage >= DiskPausePercent },
	}
	if mode == "packed" {
		n, err := captureNumber("LAZU_CAPTURE_PACK_PERCENT", 0, 1, 100)
		if err != nil {
			return nil, err
		}
		cfg.PackPercent = int(n)
		cfg.ExternalInputs = common.GetEnvOrDefaultBool("LAZU_CAPTURE_INPUT_FILES", false)
		minutes, err := captureNumber("LAZU_CAPTURE_PACK_MINUTES", 1440, 1, 1440)
		if err != nil {
			return nil, err
		}
		mib, err := captureNumber("LAZU_CAPTURE_PACK_MIB", 512, 1, 512)
		if err != nil {
			return nil, err
		}
		cfg.PackAge = time.Duration(minutes) * time.Minute
		cfg.PackTarget = mib << 20
	}
	for _, limit := range []struct {
		key               string
		value             *int64
		fallback, minimum int64
	}{
		{"LAZU_CAPTURE_RESERVE_MIB", &cfg.ReserveBytes, 0, 0},
		{"LAZU_CAPTURE_FREE_MIB", &cfg.MinFreeBytes, 0, 0},
		{"LAZU_CAPTURE_DISK_MIB", &cfg.DiskBytes, 8192, 1},
		{"LAZU_CAPTURE_QUEUE_MIB", &cfg.QueueBytes, 64, 1},
		{"LAZU_CAPTURE_MAX_MIB", &cfg.MaxBytes, 512, 1},
	} {
		n, err := captureNumber(limit.key, limit.fallback, limit.minimum, 1<<42-1)
		if err != nil {
			return nil, err
		}
		*limit.value = n << 20
	}
	slots, err := captureNumber("LAZU_CAPTURE_SLOTS", 64, 1, int64(cfg.maxSlots()))
	if err != nil {
		return nil, err
	}
	cfg.Slots = int(slots)
	if RemoteEnabled() {
		cfg.Remote, err = storage.NewClient(common.AppConfig.Upload.S3)
		if err != nil {
			return nil, err
		}
	}
	return New(cfg)
}
func ids(key string) (map[int]bool, error) {
	result := map[int]bool{}
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return result, nil
	}
	for _, id := range strings.Split(raw, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(id))
		if err != nil || n < 0 {
			return nil, fmt.Errorf("invalid numeric id in %s", key)
		}
		result[n] = true
	}
	return result, nil
}

func captureNumber(key string, fallback, low, high int64) (int64, error) {
	raw := os.Getenv(key)
	if raw == "" && fallback >= low && fallback <= high {
		return fallback, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < low || n > high {
		return 0, fmt.Errorf("invalid %s", key)
	}
	return n, nil
}

func retentionCutover() (string, error) {
	raw := os.Getenv("LAZU_CAPTURE_30D_FROM")
	if raw != "" {
		if _, err := time.Parse(time.DateOnly, raw); err != nil {
			return "", fmt.Errorf("invalid LAZU_CAPTURE_30D_FROM")
		}
	}
	return raw, nil
}
