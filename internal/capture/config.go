package capture

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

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
	if mode != "available" && mode != "durable" && mode != "read_only" {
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
	cfg := Config{
		Key: key, Dir: filepath.Join(common.GetExportDir(), Directory), Durable: mode == "durable", KeepDays: common.RequestContentRetentionDays(),
		MaxBytes:   int64(common.GetEnvOrDefault("LAZU_CAPTURE_MAX_MIB", 512)) << 20,
		DiskBytes:  int64(common.GetEnvOrDefault("LAZU_CAPTURE_DISK_MIB", 8192)) << 20,
		QueueBytes: int64(common.GetEnvOrDefault("LAZU_CAPTURE_QUEUE_MIB", 64)) << 20,
		Slots:      common.GetEnvOrDefault("LAZU_CAPTURE_SLOTS", 64),
		Allowed: func(r Ref) bool {
			return !denied[r.Project] && !users[r.Actor] && (all || projects[r.Project])
		},
		ReadOnly:   mode == "read_only",
		DiskPaused: func() bool { return common.GetSystemStatus().DiskUsage >= DiskPausePercent },
	}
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
