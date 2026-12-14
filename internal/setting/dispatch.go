package setting

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"strconv"
	"strings"
	"sync/atomic"
)

// DispatchOption is an operator-only routing snapshot, never a lane or price.
const DispatchOption = "ChannelDispatch"

// Co-locate the publication fence with capacity leases. A queued request
// cannot use an old policy while a replica refresh is still in flight.
const DispatchRevisionKey = "chlimit:{admission}:dispatch_revision"

type DispatchConfig struct {
	Revision     int64             `json:"revision"`
	Pools        []DispatchPool    `json:"pools"`
	Policies     []DispatchPolicy  `json:"policies"`
	Bindings     []DispatchBinding `json:"bindings"`
	byPool       map[string]*DispatchPool
	activePools  map[string]*DispatchPool
	rollingPools map[string]bool
	byBinding    map[[2]string]*DispatchRule
}

type DispatchPool struct {
	Name            string   `json:"name"`     // existing shared_limit_group
	Channels        []string `json:"channels"` // explicit public channel IDs
	MaxInFlight     int      `json:"max_in_flight,omitempty"`
	MaxRPM          int      `json:"max_rpm,omitempty"`
	RollingRPM      bool     `json:"rolling_rpm,omitempty"`
	MaxRPS          int      `json:"max_rps,omitempty"`
	Burst           int      `json:"burst,omitempty"`
	RequireFresh    bool     `json:"require_fresh,omitempty"`
	Drain           bool     `json:"drain,omitempty"`
	CapacityPercent int      `json:"capacity_percent,omitempty"`
	Adaptive        bool     `json:"adaptive,omitempty"`
	FreezeRecovery  bool     `json:"freeze_recovery,omitempty"`
	RecoverySeconds int      `json:"recovery_seconds,omitempty"`
	QueueFactor     int      `json:"queue_factor,omitempty"`
	PerKey          int      `json:"per_key,omitempty"`
	PerProject      int      `json:"per_project,omitempty"`
}

type DispatchPolicy struct {
	AllowTools      bool     `json:"allow_tools,omitempty"`
	AllowVision     bool     `json:"allow_vision,omitempty"`
	MaxInputTokens  int      `json:"max_input_tokens,omitempty"`
	Name            string   `json:"name"`
	Preferred       []string `json:"preferred"`
	Backups         []string `json:"backups,omitempty"`
	SoftConcurrency int      `json:"soft_concurrency,omitempty"`
	SoftRPM         int      `json:"soft_rpm,omitempty"`
	WaitMS          int      `json:"wait_ms,omitempty"`
	RetryPercent    int      `json:"retry_percent,omitempty"`
}

type DispatchBinding struct {
	Lane           string `json:"lane"`
	Model          string `json:"model"`
	Policy         string `json:"policy"`
	Mode           string `json:"mode"`
	Percent        int    `json:"percent,omitempty"`
	SessionRollout bool   `json:"session_rollout,omitempty"`
}

type DispatchRule struct {
	Config  *DispatchConfig
	Policy  *DispatchPolicy
	Binding *DispatchBinding
	Shadow  bool
}

var dispatchConfig atomic.Pointer[DispatchConfig]

// Missing means no policies have ever been installed. A corrupt first
// snapshot must not silently widen an unknown allowlist to every route.
var invalidDispatch = &DispatchConfig{}

func (cfg *DispatchConfig) Unavailable() bool { return cfg == invalidDispatch }

func CurrentDispatch() *DispatchConfig { return dispatchConfig.Load() }

func (cfg *DispatchConfig) Pool(name string) *DispatchPool {
	if cfg == nil {
		return nil
	}
	return cfg.byPool[name]
}

// Resolve prefers an exact model. Keep cohorts stable across replicas,
// model changes and increasing rollout percentages. A session only refines
// the rollout bucket and must never be used as authorization.
func (cfg *DispatchConfig) Resolve(lane, model string, project int, cohort string) *DispatchRule {
	if cfg == nil {
		return nil
	}
	rule := cfg.byBinding[[2]string{lane, model}]
	if rule == nil {
		rule = cfg.byBinding[[2]string{lane, "*"}]
	}
	if rule == nil || rule.Binding.Mode == "off" {
		return nil
	}
	r := *rule
	if r.Binding.Mode == "active" && r.Binding.Percent < 100 {
		h := fnv.New32a()
		_, _ = h.Write([]byte(strconv.Itoa(project)))
		if r.Binding.SessionRollout {
			if cohort == "" {
				r.Shadow = true
				return &r
			}
			_, _ = h.Write([]byte{0})
			_, _ = h.Write([]byte(cohort))
		}
		r.Shadow = project <= 0 || int(h.Sum32()%100) >= r.Binding.Percent
	}
	return &r
}

func InstallDispatchConfig(raw string) error {
	next, err := ParseDispatchConfig(raw)
	if err != nil {
		dispatchConfig.CompareAndSwap(nil, invalidDispatch)
		return err
	}
	for {
		current := dispatchConfig.Load()
		if current != nil && next.Revision <= current.Revision {
			return nil
		}
		if dispatchConfig.CompareAndSwap(current, next) {
			return nil
		}
	}
}

func validDispatchName(s string) bool {
	return len(s) > 0 && len(s) <= 160 && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\x00\r\n")
}

func ParseDispatchConfig(raw string) (*DispatchConfig, error) {
	if len(raw) > 128<<10 {
		return nil, errors.New("dispatch snapshot too large")
	}
	var cfg DispatchConfig
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&cfg); err != nil {
		return nil, err
	}
	if d.Decode(new(json.RawMessage)) != io.EOF || cfg.Revision < 1 || len(cfg.Pools) > 64 || len(cfg.Policies) > 128 || len(cfg.Bindings) > 512 {
		return nil, errors.New("invalid dispatch snapshot")
	}
	cfg.byPool = make(map[string]*DispatchPool)
	cfg.activePools = make(map[string]*DispatchPool)
	cfg.rollingPools = make(map[string]bool)
	cfg.byBinding = make(map[[2]string]*DispatchRule)
	owners := make(map[string]string)
	for i := range cfg.Pools {
		p := &cfg.Pools[i]
		if !validDispatchName(p.Name) || cfg.byPool[p.Name] != nil || len(p.Channels) == 0 || len(p.Channels) > 64 ||
			p.MaxInFlight < 0 || p.MaxInFlight > 100000 || p.MaxRPM < 0 || p.MaxRPM > 10000000 || p.MaxRPS < 0 || p.MaxRPS > 100000 ||
			(!p.RequireFresh && p.MaxInFlight == 0) || p.Burst < 0 || p.Burst > 100000 || p.Burst > 0 && p.MaxRPS == 0 ||
			p.CapacityPercent < 0 || p.CapacityPercent > 100 || p.RecoverySeconds < 0 || p.RecoverySeconds > 3600 ||
			p.QueueFactor < 0 || p.QueueFactor > 8 || p.PerKey < 0 || p.PerKey > 128 || p.PerProject < 0 || p.PerProject > 128 {
			return nil, fmt.Errorf("invalid pool at index %d", i)
		}
		for _, id := range p.Channels {
			if !validDispatchName(id) || owners[id] != "" {
				return nil, fmt.Errorf("invalid or repeated pool channel at index %d", i)
			}
			owners[id] = p.Name
		}
		cfg.byPool[p.Name] = p
	}
	policies := make(map[string]*DispatchPolicy)
	for i := range cfg.Policies {
		p := &cfg.Policies[i]
		if !validDispatchName(p.Name) || policies[p.Name] != nil || len(p.Preferred)+len(p.Backups) == 0 || len(p.Preferred) > 8 ||
			p.MaxInputTokens < 0 || p.MaxInputTokens > 10000000 || len(p.Backups) > 16 || p.SoftConcurrency < 0 || p.SoftConcurrency > 100 || p.SoftRPM < 0 || p.SoftRPM > 100 ||
			p.WaitMS < 0 || p.WaitMS > 10000 || p.RetryPercent < 0 || p.RetryPercent > 100 || p.RetryPercent > 0 && (len(p.Backups) == 0 || len(p.Preferred) == 0) {
			return nil, fmt.Errorf("invalid policy at index %d", i)
		}
		seen := make(map[string]bool)
		for _, name := range p.Preferred {
			if cfg.byPool[name] == nil || seen[name] {
				return nil, fmt.Errorf("invalid preferred pool at policy %d", i)
			}
			seen[name] = true
		}
		seen = make(map[string]bool)
		for _, id := range p.Backups {
			if !validDispatchName(id) || owners[id] != "" || seen[id] {
				return nil, fmt.Errorf("invalid backup at policy %d", i)
			}
			seen[id] = true
		}
		policies[p.Name] = p
	}
	for i := range cfg.Bindings {
		b := &cfg.Bindings[i]
		p := policies[b.Policy]
		key := [2]string{b.Lane, b.Model}
		if !validDispatchName(b.Lane) || b.Lane != NormalizeLaneSlug(b.Lane) || !validDispatchName(b.Model) ||
			p == nil || cfg.byBinding[key] != nil || b.Mode != "active" && b.Mode != "shadow" && b.Mode != "off" ||
			b.Percent < 0 || b.Percent > 100 || b.Mode == "active" && b.Percent == 0 ||
			b.Lane == LaneSlugAgent && len(p.Backups) > 0 {
			return nil, fmt.Errorf("invalid dispatch binding at index %d", i)
		}
		for _, pool := range p.Preferred {
			if b.Mode == "active" {
				cfg.activePools[pool] = cfg.byPool[pool]
			}
			if b.Mode != "off" && cfg.byPool[pool].RollingRPM {
				cfg.rollingPools[pool] = true
			}
		}
		cfg.byBinding[key] = &DispatchRule{Config: &cfg, Policy: p, Binding: b, Shadow: b.Mode == "shadow"}
	}
	return &cfg, nil
}

// TracksRollingRPM includes shadow groups so the real sends preceding an
// activation have timestamps. A shadow decision never writes a sample.
func (cfg *DispatchConfig) TracksRollingRPM(name string) bool {
	return cfg != nil && cfg.rollingPools[name]
}

// ActivePool enforces shared hard limits on every consumer of an opted-in
// physical resource. Shadow-only and inactive bindings never change capacity.
func (cfg *DispatchConfig) ActivePool(name string) *DispatchPool {
	if cfg == nil {
		return nil
	}
	return cfg.activePools[name]
}
