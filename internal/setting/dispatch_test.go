package setting

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

func TestDispatchPolicyLookupAndGuardrails(t *testing.T) {
	const sample = `{"revision":1,"pools":[{"name":"pool-a","channels":["ch_primary"],"max_in_flight":4,"max_rpm":24}],"policies":[{"name":"local","preferred":["pool-a"],"wait_ms":3000},{"name":"overflow","preferred":["pool-a"],"backups":["ch_other"],"retry_percent":10,"soft_concurrency":90,"soft_rpm":95}],"bindings":[{"lane":"agent","model":"text","policy":"local","mode":"active","percent":100},{"lane":"stable","model":"*","policy":"overflow","mode":"active","percent":10},{"lane":"stable","model":"text","policy":"local","mode":"shadow"}]}`
	cfg, err := ParseDispatchConfig(sample)
	if err != nil {
		t.Fatal(err)
	}
	if p := cfg.Resolve("agent", "text", 42, ""); p == nil || p.Shadow || p.Policy.Name != "local" {
		t.Fatal(p)
	}
	if cfg.Resolve("agent", "other", 42, "") != nil {
		t.Fatal("unexpected implicit binding")
	}
	if p := cfg.Resolve("stable", "text", 42, ""); p == nil || !p.Shadow || p.Policy.Name != "local" {
		t.Fatal(p)
	}
	if p := cfg.Resolve("stable", "other", 42, ""); p == nil || p.Policy.Name != "overflow" || p.Shadow != cfg.Resolve("stable", "other", 42, "").Shadow {
		t.Fatal(p)
	}
	seen := 0
	for i := 1; i <= 1000; i++ {
		if !cfg.Resolve("stable", "other", i, "").Shadow {
			seen++
		}
	}
	if seen < 60 || seen > 140 {
		t.Fatal("bad cohort", seen)
	}
	for _, invalid := range []string{
		strings.Replace(sample, "3000", "60000", 1),
		strings.Replace(sample, `"policy":"local"`, `"policy":"overflow"`, 1),
		strings.Replace(sample, `"ch_other"`, `"ch_primary"`, 1),
		strings.Replace(sample, `"max_rpm"`, `"typo"`, 1),
		strings.Replace(sample, `"pool-a"`, `"other"`, 1),
		strings.Replace(sample, `"model":"*"`, `"model":"text"`, 1),
		strings.Replace(sample, `"percent":100`, `"percent":0`, 1),
		sample + "{}",
	} {
		if _, err := ParseDispatchConfig(invalid); err == nil {
			t.Fatalf("accepted %s", invalid)
		}
	}
	raw, _ := json.Marshal(cfg)
	if _, err := ParseDispatchConfig(string(raw)); err != nil {
		t.Fatal(err)
	}
}

func TestDispatchPublishingIsMonotonic(t *testing.T) {
	prev := dispatchConfig.Load()
	t.Cleanup(func() { dispatchConfig.Store(prev) })
	dispatchConfig.Store(nil)
	if CurrentDispatch().Unavailable() {
		t.Fatal("absent config must preserve normal routing")
	}
	if err := InstallDispatchConfig("{"); err == nil || !CurrentDispatch().Unavailable() {
		t.Fatal("corrupt initial config widened routing")
	}
	if err := InstallDispatchConfig(`{"revision":4}`); err != nil {
		t.Fatal(err)
	}
	if err := InstallDispatchConfig(`{"revision":5,"pools":[{}]}`); err == nil {
		t.Fatal("corrupt configuration installed")
	}
	if err := InstallDispatchConfig(`{"revision":2}`); err != nil {
		t.Fatal(err)
	}
	if CurrentDispatch().Revision != 4 {
		t.Fatal("stale snapshot replaced active configuration")
	}
}

func TestDispatchSingleProjectRollout(t *testing.T) {
	const sample = `{"revision":2,"policies":[{"name":"p","backups":["ch_other"]}],"bindings":[{"lane":"stable","model":"*","policy":"p","mode":"active","session_rollout":true,"percent":1}]}`
	selected := make(map[string]bool)
	for _, pct := range []int{1, 5, 25} {
		cfg, err := ParseDispatchConfig(strings.Replace(sample, `"percent":1`, `"percent":`+strconv.Itoa(pct), 1))
		if err != nil {
			t.Fatal(err)
		}
		if !cfg.Resolve("stable", "m", 3, "").Shadow || !cfg.Resolve("stable", "m", 0, "request").Shadow {
			t.Fatal("invalid cohort enabled")
		}
		for i := 0; i < 10000; i++ {
			k := "request-" + strconv.Itoa(i)
			enabled := !cfg.Resolve("stable", "m", 3, k).Shadow
			if selected[k] && !enabled {
				t.Fatal("cohort regressed on expansion")
			}
			if enabled == cfg.Resolve("stable", "other", 3, k).Shadow {
				t.Fatal("session moved across models")
			}
			if enabled {
				selected[k] = true
			}
		}
		if n := len(selected); n < pct*75 || n > pct*125 {
			t.Fatalf("got %d/10000 at %d%%", n, pct)
		}
	}
	cfg, err := ParseDispatchConfig(strings.Replace(sample, `"session_rollout":true,`, "", 1))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1000; i++ {
		if cfg.Resolve("stable", "m", 3, strconv.Itoa(i)).Shadow != cfg.Resolve("stable", "m", 3, "").Shadow {
			t.Fatal("session changed default project bucket")
		}
	}
}

func TestRollingTrackingFollowsBindings(t *testing.T) {
	for _, mode := range []string{"off", "shadow", "active"} {
		cfg, err := ParseDispatchConfig(`{"revision":1,"pools":[{"name":"g","channels":["ch"],"max_in_flight":4,"max_rpm":24,"rolling_rpm":true}],"policies":[{"name":"p","preferred":["g"]}],"bindings":[{"model":"a","lane":"stable","policy":"p","mode":"` + mode + `","percent":100}]}`)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.TracksRollingRPM("g") != (mode != "off") || (cfg.ActivePool("g") != nil) != (mode == "active") || cfg.TracksRollingRPM("other") {
			t.Fatal("incorrect tracking or enforcement in", mode)
		}
	}
}
