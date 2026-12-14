package worker

import (
	"context"
	"errors"
	"github.com/lazu-ai/lazu/internal/model"
	"testing"
	"time"
)

type namedTestTask struct{ name string }

func (t namedTestTask) Name() string              { return t.name }
func (t namedTestTask) Interval() time.Duration   { return time.Minute }
func (t namedTestTask) Run(context.Context) error { return nil }

func TestTaskFailureCountResetsOnSuccess(t *testing.T) {
	task := namedTestTask{name: "ops-watch-test"}
	ctx := context.Background()
	defer taskFailures.Delete(task.name)
	for i := 1; i <= 2; i++ {
		noteTaskResult(ctx, task, errors.New("boom"))
		if got, _ := taskFailures.Load(task.name); got != i {
			t.Fatalf("after %d failures count=%v", i, got)
		}
	}
	noteTaskResult(ctx, task, nil)
	if _, ok := taskFailures.Load(task.name); ok {
		t.Fatal("a successful run must reset the streak")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	noteTaskResult(cancelled, task, context.Canceled)
	if _, ok := taskFailures.Load(task.name); ok {
		t.Fatal("shutdown is not a failing run")
	}
}

func TestCostChange(t *testing.T) {
	old := model.QueryCost{Calls: 10, Total: time.Second}
	for _, tc := range []struct {
		calls int
		total time.Duration
		want  string
	}{{10, time.Second, "stable"}, {10, 3 * time.Second, "mean_doubled"}, {30, 3 * time.Second, "total_doubled"}} {
		if got := costChange(model.QueryCost{Calls: tc.calls, Total: tc.total}, old); got != tc.want {
			t.Fatal(got)
		}
	}
	if costChange(old, model.QueryCost{}) != "unseen" {
		t.Fatal("missing baseline")
	}
}
