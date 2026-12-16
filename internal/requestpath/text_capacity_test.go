package requestpath

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/model"
)

func textFixture(t *testing.T) (*redis.Client, int) {
	t.Helper()
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("TEST_REDIS_URL not configured")
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	// Match the gateway's pool default. A burst should contend on the
	// limiter, not open one cold TCP connection per goroutine.
	opts.PoolSize = 10
	client := redis.NewClient(opts)
	payer := int(time.Now().UnixNano())
	t.Cleanup(func() { client.Del(context.Background(), textKeys(payer)...); client.Close() })
	return client, payer
}

func TestTextCapacityPolicy(t *testing.T) {
	var p dto.TextCapacity
	if v := p.Effective(1); v.RPM != 2000 || v.Concurrency != 60 || v.Burst != 100 {
		t.Fatal(v)
	}
	p = dto.TextCapacity{RPM: 30, Concurrency: 3, BoostRPM: 3000, BoostConcurrency: 70, BoostUntil: 20}
	if !p.Valid() || p.Effective(19) != (dto.TextLimits{RPM: 3000, Concurrency: 70, Burst: 100}) || p.Effective(20) != (dto.TextLimits{RPM: 30, Concurrency: 3, Burst: 30}) {
		t.Fatal(p)
	}
	for _, bad := range []dto.TextCapacity{{Concurrency: -1}, {RPM: 1000001}, {BoostRPM: 1}, {BoostUntil: 10}, {BoostConcurrency: -1, BoostUntil: 10}} {
		if bad.Valid() {
			t.Fatalf("invalid policy accepted: %+v", bad)
		}
	}
}

func TestTextAdmissionAtomicBurst(t *testing.T) {
	db, id := textFixture(t)
	ctx := context.Background()
	l := dto.TextCapacity{RPM: 1, Concurrency: 2}.Effective(0)
	a, w, err := acquireText(ctx, db, id, l, TextWaitBudget)
	if err != nil || w.Remaining != 0 || w.Free != 1 {
		t.Fatalf("first = %+v %v", w, err)
	}
	a.Release()
	a.Release()
	started := time.Now()
	b, w, err := acquireText(ctx, db, id, l, TextWaitBudget)
	if b != nil || !errors.Is(err, ErrTextRPM) || w.RetryAfter < 57 || time.Since(started) > time.Second {
		t.Fatalf("impossible wait = %+v %v", w, err)
	}
	if n := db.Exists(ctx, textKeys(id)[1:3]...).Val(); n != 0 {
		t.Fatalf("rejected request leaked state %d", n)
	}
}

func TestTextAdmissionConcurrentClients(t *testing.T) {
	db, id := textFixture(t)
	peer := redis.NewClient(db.Options())
	defer peer.Close()
	ctx := context.Background()
	keys := textKeys(id)
	var group sync.WaitGroup
	for i := range 175 {
		group.Add(1)
		go func() {
			defer group.Done()
			client := []*redis.Client{db, peer}[i%2]
			ticket := fmt.Sprintf("t%d", i)
			r, err := textAdmission.Run(ctx, client, keys, ticket, 2000, 60, 100, 60000, 3000, 100).Int64Slice()
			if err != nil || len(r) != 5 {
				t.Errorf("unexpected script result %v %v", r, err)
			}
		}()
	}
	group.Wait()
	if a, q := db.ZCard(ctx, keys[1]).Val(), db.ZCard(ctx, keys[2]).Val(); a != 60 || q != 100 {
		t.Fatalf("active=%d wait=%d", a, q)
	}
	if status := textStatus(ctx, db, keys); status == nil || status.Active != 60 || status.Waiting != 100 || status.Queued != 100 || status.Rejected != 15 {
		t.Fatalf("unexpected usage: %+v", status)
	}
	other, w, err := acquireText(ctx, peer, id+1, dto.TextCapacity{}.Effective(0), time.Second)
	if err != nil || w.Free != 59 || w.Remaining != 99 {
		t.Fatalf("other payer %+v %v", w, err)
	}
	other.Release()
	db.Del(ctx, textKeys(id+1)...)
	lease, w, err := acquireText(ctx, db, id, dto.TextCapacity{}.Effective(0), time.Second)
	if lease != nil || !errors.Is(err, ErrTextConcurrency) || w.RetryAfter != 1 || w.Waited != 0 {
		t.Fatalf("queue full %+v %v", w, err)
	}
	// A refill may arrive between two polls by the FIFO head. Earlier
	// waiters have first claim on that token even though slots are free.
	lease, w, err = acquireText(ctx, db, id, dto.TextLimits{RPM: 2000, Concurrency: 100, Burst: 1}, time.Second)
	if lease != nil || !errors.Is(err, ErrTextRPM) || w.Free != 40 || w.Remaining != 0 || w.Waited != 0 {
		t.Fatalf("full queue misreported a pending refill: %+v %v", w, err)
	}
}

func TestTextAdmissionFIFOAndCancel(t *testing.T) {
	db, id := textFixture(t)
	ctx := context.Background()
	limits := dto.TextCapacity{Concurrency: 1, RPM: 10}.Effective(0)
	keys := textKeys(id)
	first, _, err := acquireText(ctx, db, id, limits, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Release()
	type result struct {
		ticket int
		lease  *TextLease
		err    error
	}
	replies := make(chan result, 3)
	canceled, cancel := context.WithCancel(ctx)
	defer cancel()
	for i := range 3 {
		parent := ctx
		if i == 1 {
			parent = canceled
		}
		go func() {
			lease, _, err := acquireText(parent, db, id, limits, TextWaitBudget)
			replies <- result{i, lease, err}
		}()
		end := time.Now().Add(time.Second)
		for db.ZCard(ctx, keys[2]).Val() != int64(i+1) {
			if time.Now().After(end) {
				t.Fatal("waiter missing")
			}
			time.Sleep(time.Millisecond)
		}
	}
	cancel()
	if r := <-replies; r.ticket != 1 || r.lease != nil || !errors.Is(r.err, context.Canceled) {
		t.Fatalf("cancel = %+v", r)
	}
	first.Release()
	for _, i := range []int{0, 2} {
		r := <-replies
		if r.ticket != i || r.err != nil {
			t.Fatalf("FIFO got %+v, want %d", r, i)
		}
		r.lease.Release()
	}
	if n := db.Exists(ctx, keys[1:3]...).Val(); n != 0 {
		t.Fatalf("leaked tickets %d", n)
	}
	if units, _ := db.HGet(ctx, keys[0], "units").Int64(); units < 420000 {
		t.Fatalf("waits consumed tokens: %d", units)
	}
}

func TestTextAdmissionTimeoutAndLeaseRecovery(t *testing.T) {
	db, id := textFixture(t)
	ctx := context.Background()
	limits := dto.TextCapacity{Concurrency: 1}.Effective(0)
	keys := textKeys(id)
	a, _, err := acquireText(ctx, db, id, limits, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Release()
	b, w, err := acquireText(ctx, db, id, limits, 80*time.Millisecond)
	if !errors.Is(err, ErrTextConcurrency) || b != nil || w.Waited < 70*time.Millisecond || db.ZCard(ctx, keys[2]).Val() != 0 {
		t.Fatalf("deadline = %+v %v", w, err)
	}
	if status := textStatus(ctx, db, keys); status == nil || status.Timeouts != 1 || status.Rejected != 1 || status.Active != 1 || status.Waiting != 0 {
		t.Fatalf("unexpected timeouts: %+v", status)
	}
	before := db.ZScore(ctx, keys[1], a.id).Val()
	a.renew()
	if db.ZScore(ctx, keys[1], a.id).Val() <= before {
		t.Fatal("lease was not renewed")
	}
	db.ZAdd(ctx, keys[1], &redis.Z{Score: 1, Member: a.id})
	a.renew()
	b, _, err = acquireText(ctx, db, id, limits, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Release()
	a.Release()
	a.renew()
	if db.ZCard(ctx, keys[1]).Val() != 1 || db.ZScore(ctx, keys[1], b.id).Val() <= 0 {
		t.Fatal("stale release or renewal modified another request")
	}
}

func TestTextAdmissionRefillsSmoothly(t *testing.T) {
	db, id := textFixture(t)
	ctx := context.Background()
	limits := dto.TextLimits{Concurrency: 2, Burst: 1, RPM: 600}
	first, _, err := acquireText(ctx, db, id, limits, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Release()
	next, w, err := acquireText(ctx, db, id, limits, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Release()
	if w.Waited < 60*time.Millisecond || w.Free != 0 || w.Remaining != 0 {
		t.Fatal(w)
	}
}

// A slow poller must have first claim on both resources without serializing
// every other request behind its next timer once capacity has recovered.
func TestTextAdmissionQueueRecovery(t *testing.T) {
	db, id := textFixture(t)
	ctx := context.Background()
	keys := textKeys(id)
	check := func(ticket string, slots, burst int) []int64 {
		t.Helper()
		r, err := textAdmission.Run(ctx, db, keys, ticket, 60000, slots, burst, 60000, 3000, 100).Int64Slice()
		if err != nil || len(r) != 5 {
			t.Fatalf("admission: %v %v", r, err)
		}
		return r
	}
	if r := check("holder", 1, 100); r[0] != 0 {
		t.Fatal(r)
	}
	for i := range textQueueLimit {
		if r := check(fmt.Sprint(i), 1, 100); r[0] != 1 || r[3] != int64(i) {
			t.Fatalf("queue at %d: %v", i, r)
		}
	}
	db.ZRem(ctx, keys[1], "holder")
	// Neither scarce slots nor scarce tokens can be taken from earlier tickets.
	if r := check("1", 1, 100); r[0] != 1 {
		t.Fatalf("stole first slot: %v", r)
	}
	if r := check("1", 100, 1); r[0] != 2 {
		t.Fatalf("stole first token: %v", r)
	}
	if r := check("newcomer", 100, 100); r[3] != -1 {
		t.Fatalf("passed a full queue: %v", r)
	}
	// Resume all polls in reverse order. One round is enough if there are
	// as many free slots and tokens as waiting clients.
	db.Del(ctx, keys[0])
	for i := textQueueLimit - 1; i >= 0; i-- {
		if r := check(fmt.Sprint(i), 100, 100); r[0] != 0 || r[2] != int64(i) {
			t.Fatalf("ready ticket %d blocked behind a timer: %v", i, r)
		}
	}
	if r := check("0", 100, 100); r[0] != 0 {
		t.Fatalf("lost reply could not be retried: %v", r)
	}
	if s := textStatus(ctx, db, keys); s == nil || s.Waiting != 0 || s.Active != 100 || s.Queued != 100 || s.Rejected != 1 {
		t.Fatalf("recovery: %+v", s)
	}
}

func TestWarmTextFenceAndClaim(t *testing.T) {
	client, payer := textFixture(t)
	ctx := context.Background()
	scope := fmt.Sprintf("test:%d", payer)
	version, pending := "gen:"+scope, "pending:"+scope
	defer client.Del(ctx, version, pending)
	fences := []model.IdentityGeneration{{Key: version, Value: "9007199254740993", PendingKey: "wrong"}}
	limits := dto.TextLimits{RPM: 30, Concurrency: 3, Burst: 3}
	keys := textKeys(payer)
	try := func() *TextTicket { ticket, _ := warmTicket(ctx, client, payer, limits, fences); return ticket }
	reject := func() {
		t.Helper()
		if ticket, verified := warmTicket(ctx, client, payer, limits, fences); ticket != nil || verified || client.Exists(ctx, keys[0], keys[1]).Val() != 0 {
			t.Fatal("unverified credential reserved capacity")
		}
	}
	reject()
	client.Set(ctx, version, "9007199254740992", 0)
	reject()
	client.Set(ctx, version, fences[0].Value, 0)
	client.ZAdd(ctx, pending, &redis.Z{Score: float64(time.Now().Add(time.Minute).UnixMilli()), Member: "writer"})
	reject()
	client.Del(ctx, pending)
	client.ZAdd(ctx, keys[2], &redis.Z{Score: float64(time.Now().UnixMicro()), Member: "older"})
	if ticket, verified := warmTicket(ctx, client, payer, limits, fences); ticket != nil || !verified {
		t.Fatal("queue must keep verified identity without a ticket")
	}
	client.Del(ctx, keys[2])
	ticket := try()
	if ticket == nil {
		t.Fatal("warm admission failed")
	}
	ticket.Return()
	ticket.Return()
	if lease, _ := ticket.Claim(payer, limits); lease != nil {
		t.Fatal("claimed returned ticket")
	}
	if n := client.HGet(ctx, keys[0], "units").Val(); n != "180000" {
		t.Fatal("lost RPM on early return", n)
	}
	ticket = try()
	if l, _ := ticket.Claim(payer+1, limits); l != nil {
		t.Fatal("wrong payer")
	}
	ticket = try()
	lease, w := ticket.Claim(payer, limits)
	if lease == nil || w.Remaining != 2 || w.Free != 2 {
		t.Fatal(w)
	}
	ticket.Return()
	if n := client.ZCard(ctx, keys[1]).Val(); n != 1 {
		t.Fatal("lost claimed slot", n)
	}
	lease.Release()
	if n := client.HGet(ctx, keys[0], "started").Val(); n != "1" {
		t.Fatal("wrong starts", n)
	}
	if n := client.ZCard(ctx, keys[1]).Val(); n != 0 {
		t.Fatal("leak", n)
	}
}
