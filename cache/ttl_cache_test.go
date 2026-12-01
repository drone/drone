// Copyright 2026 Harness, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package cache

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// cancelledQueryError reports a cancelled lookup the way the database driver does: as text, without
// wrapping the context error. The getters below return it on purpose, so that the cache is tested
// against an error it cannot simply unwrap.
func cancelledQueryError(ctx context.Context) error {
	return errors.New("failed to find principal info: " + ctx.Err().Error())
}

// settle is how long a test waits for other goroutines to pile up on a lookup that is already
// in flight.
const settle = 150 * time.Millisecond

// waitFor is the upper bound for a caller that is expected to return.
const waitFor = 5 * time.Second

type testPrincipal struct {
	id int64
}

func (p testPrincipal) Identifier() int64 { return p.id }

// blockingGetter stands in for a single-row database query: it records every lookup it is handed
// and blocks until the test releases it, or until the context of the caller that started the
// lookup is done.
type blockingGetter struct {
	mu       sync.Mutex
	finds    []int64
	findMany [][]int64

	entered chan int64    // receives the key of every Find that was entered.
	leaders chan any      // receives the callerKey value of the context of every Find.
	release chan struct{} // Find returns once this is closed.
}

func newBlockingGetter() *blockingGetter {
	return &blockingGetter{
		entered: make(chan int64, 64),
		leaders: make(chan any, 64),
		release: make(chan struct{}),
	}
}

// callerKey tags the context of a test caller, so that the getter can tell who started a lookup.
type callerKey struct{}

func (g *blockingGetter) Find(ctx context.Context, key int64) (testPrincipal, error) {
	g.mu.Lock()
	g.finds = append(g.finds, key)
	g.mu.Unlock()

	select {
	case g.entered <- key:
	default:
	}

	select {
	case g.leaders <- ctx.Value(callerKey{}):
	default:
	}

	select {
	case <-g.release:
	case <-ctx.Done():
		return testPrincipal{}, cancelledQueryError(ctx)
	}

	return testPrincipal{id: key}, nil
}

func (g *blockingGetter) FindMany(ctx context.Context, keys []int64) ([]testPrincipal, error) {
	g.mu.Lock()
	g.findMany = append(g.findMany, append([]int64(nil), keys...))
	g.mu.Unlock()

	select {
	case <-g.release:
	case <-ctx.Done():
		return nil, cancelledQueryError(ctx)
	}

	items := make([]testPrincipal, 0, len(keys))
	for _, key := range keys {
		items = append(items, testPrincipal{id: key})
	}

	return items, nil
}

func (g *blockingGetter) findCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.finds)
}

func (g *blockingGetter) findManyCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.findMany)
}

// requireSkippedLookup fails the test unless the error reports a lookup that was never made. A
// request that is already gone is not a failed lookup, and must not read as one in the logs of the
// caller, which is what CODE-7029 was reported as.
func requireSkippedLookup(t *testing.T, err error) {
	t.Helper()

	if !errors.Is(err, context.Canceled) {
		t.Errorf("got error %v, want it to unwrap to context.Canceled", err)
	}
	if !strings.Contains(err.Error(), "skipped lookup") {
		t.Errorf("got error %q, want it to report a skipped lookup", err)
	}
	if strings.Contains(err.Error(), "failed to find") {
		t.Errorf("got error %q, want it to not claim a failed lookup", err)
	}
}

// TestTTLCacheGetCancelledRequestSkipsGetter covers the waste behind CODE-7029: a request that is
// already gone must not be handed to the database, because its query can only ever come back
// cancelled.
func TestTTLCacheGetCancelledRequestSkipsGetter(t *testing.T) {
	getter := newBlockingGetter()
	close(getter.release)

	c := New[int64, testPrincipal](getter, time.Minute)
	defer c.Stop()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := c.Get(ctx, 1)
	requireSkippedLookup(t, err)

	if n := getter.findCount(); n != 0 {
		t.Errorf("getter called %d times on behalf of a cancelled request, want 0", n)
	}
}

// TestTTLCacheMapCancelledRequestSkipsGetter is the batched counterpart of the single key lookup.
func TestTTLCacheMapCancelledRequestSkipsGetter(t *testing.T) {
	getter := newBlockingGetter()
	close(getter.release)

	c := NewExtended[int64, testPrincipal](getter, time.Minute)
	defer c.Stop()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := c.Map(ctx, []int64{1, 2})
	requireSkippedLookup(t, err)

	if n := getter.findManyCount(); n != 0 {
		t.Errorf("getter called %d times on behalf of a cancelled request, want 0", n)
	}
}

// TestTTLCacheGetCachedKeyIgnoresCancelledRequest pins the behaviour that explains the reported
// asymmetry between the two lookups of the same function: a cached key never touches the context,
// so only a miss can report a cancellation.
func TestTTLCacheGetCachedKeyIgnoresCancelledRequest(t *testing.T) {
	getter := newBlockingGetter()
	close(getter.release)

	c := New[int64, testPrincipal](getter, time.Minute)
	defer c.Stop()

	if _, err := c.Get(context.Background(), 1); err != nil {
		t.Fatalf("warming the cache: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	item, err := c.Get(ctx, 1)
	if err != nil {
		t.Fatalf("cached key under a cancelled request: %v", err)
	}
	if item.id != 1 {
		t.Errorf("got id %d, want 1", item.id)
	}
}

// TestTTLCacheGetCollapsesConcurrentMisses covers the missing stampede protection: one page load
// fans out to several endpoints that all look up the same principal, and a cold key currently
// costs one query per request.
func TestTTLCacheGetCollapsesConcurrentMisses(t *testing.T) {
	const callers = 20

	getter := newBlockingGetter()

	c := New[int64, testPrincipal](getter, time.Minute)
	defer c.Stop()

	var wg sync.WaitGroup
	items := make([]testPrincipal, callers)
	errs := make([]error, callers)

	for i := range callers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			items[i], errs[i] = c.Get(context.Background(), 42)
		}(i)
	}

	// Hold the lookup until every caller has had the chance to join it.
	<-getter.entered
	time.Sleep(settle)
	close(getter.release)
	wg.Wait()

	for i := range callers {
		if errs[i] != nil {
			t.Fatalf("caller %d: %v", i, errs[i])
		}
		if items[i].id != 42 {
			t.Errorf("caller %d: got id %d, want 42", i, items[i].id)
		}
	}

	if n := getter.findCount(); n != 1 {
		t.Errorf("getter called %d times for one key, want 1", n)
	}

	if n := inFlight(&c.loadMx, c.loading); n != 0 {
		t.Errorf("%d lookups left registered after all callers returned, want 0", n)
	}
}

// inFlight reports how many lookups are still registered. A lookup that is left behind would keep
// every later caller of its key waiting on a result that nobody is going to produce.
func inFlight[K comparable, V any](mx *sync.Mutex, loading map[K]*lookup[V]) int {
	mx.Lock()
	defer mx.Unlock()

	return len(loading)
}

// panickingGetter stands in for a getter that fails in the one way it cannot report: by panicking.
type panickingGetter struct {
	entered chan struct{}
	release chan struct{}
}

func (g *panickingGetter) Find(_ context.Context, _ int64) (testPrincipal, error) {
	select {
	case g.entered <- struct{}{}:
	default:
	}

	<-g.release

	panic("getter exploded")
}

// TestTTLCacheGetPanickingLookupFailsEveryCaller makes sure collapsing concurrent lookups never
// turns a getter that panics into a successful lookup of a zero value, and never leaves the callers
// waiting on it without an answer.
func TestTTLCacheGetPanickingLookupFailsEveryCaller(t *testing.T) {
	const callers = 4

	getter := &panickingGetter{
		entered: make(chan struct{}, 1),
		release: make(chan struct{}),
	}

	c := New[int64, testPrincipal](getter, time.Minute)
	defer c.Stop()

	type result struct {
		item     testPrincipal
		err      error
		panicked bool
	}
	done := make(chan result, callers)

	get := func() {
		res := result{}
		defer func() {
			if p := recover(); p != nil {
				res.panicked = true
			}
			done <- res
		}()

		res.item, res.err = c.Get(context.Background(), 3)
	}

	go get()

	// The first caller owns the in-flight lookup, the others join it.
	<-getter.entered
	for range callers - 1 {
		go get()
	}

	time.Sleep(settle)
	close(getter.release)

	for i := range callers {
		select {
		case res := <-done:
			if !res.panicked && res.err == nil {
				t.Errorf("caller %d got item %v and no error, want a failed lookup", i, res.item)
			}
		case <-time.After(waitFor):
			t.Fatalf("caller %d did not return", i)
		}
	}

	if n := inFlight(&c.loadMx, c.loading); n != 0 {
		t.Errorf("%d lookups left registered after a panicking one, want 0", n)
	}
}

// structKey mimics the composite keys of the permission and repository caches, where a plain
// rendering of the struct would let two different keys collide.
type structKey struct {
	ID    int64
	Ref   string
	Scope string
}

type structKeyGetter struct {
	mu      sync.Mutex
	finds   []structKey
	entered chan struct{}
	release chan struct{}
}

func (g *structKeyGetter) Find(_ context.Context, key structKey) (string, error) {
	g.mu.Lock()
	g.finds = append(g.finds, key)
	g.mu.Unlock()

	select {
	case g.entered <- struct{}{}:
	default:
	}

	<-g.release

	return key.Ref + "|" + key.Scope, nil
}

// TestTTLCacheGetDistinctKeysDoNotShareLookup makes sure collapsing concurrent lookups never
// serves one key the result of another.
func TestTTLCacheGetDistinctKeysDoNotShareLookup(t *testing.T) {
	getter := &structKeyGetter{
		entered: make(chan struct{}, 2),
		release: make(chan struct{}),
	}

	c := New[structKey, string](getter, time.Minute)
	defer c.Stop()

	// The two keys hold the same fields, split differently.
	keys := []structKey{
		{ID: 1, Ref: "a b", Scope: "c"},
		{ID: 1, Ref: "a", Scope: "b c"},
	}

	var wg sync.WaitGroup
	items := make([]string, len(keys))
	errs := make([]error, len(keys))

	for i, key := range keys {
		wg.Add(1)
		go func(i int, key structKey) {
			defer wg.Done()
			items[i], errs[i] = c.Get(context.Background(), key)
		}(i, key)
	}

	// Hold both lookups so that the second one can only be served by the first if the two keys
	// are treated as one.
	<-getter.entered
	time.Sleep(settle)
	close(getter.release)
	wg.Wait()

	for i, key := range keys {
		if errs[i] != nil {
			t.Fatalf("%#v: %v", key, errs[i])
		}
		if want := key.Ref + "|" + key.Scope; items[i] != want {
			t.Errorf("%#v: got %q, want %q", key, items[i], want)
		}
	}

	getter.mu.Lock()
	defer getter.mu.Unlock()
	if len(getter.finds) != 2 {
		t.Errorf("getter called %d times for two distinct keys, want 2", len(getter.finds))
	}
}

// TestTTLCacheGetAbandonedLookupServesOtherCallers makes sure collapsing concurrent lookups does
// not let a caller that walks away take the other callers down with it.
func TestTTLCacheGetAbandonedLookupServesOtherCallers(t *testing.T) {
	getter := newBlockingGetter()

	c := New[int64, testPrincipal](getter, time.Minute)
	defer c.Stop()

	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	defer cancelLeader()

	leaderErr := make(chan error, 1)
	go func() {
		_, err := c.Get(leaderCtx, 7)
		leaderErr <- err
	}()

	// The first caller owns the in-flight lookup.
	<-getter.entered

	type result struct {
		item testPrincipal
		err  error
	}
	followerDone := make(chan result, 1)
	go func() {
		item, err := c.Get(context.Background(), 7)
		followerDone <- result{item: item, err: err}
	}()

	// Give the second caller time to join the in-flight lookup, then abandon the first one.
	time.Sleep(settle)
	cancelLeader()

	select {
	case err := <-leaderErr:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("abandoned caller: got error %v, want context.Canceled", err)
		}
	case <-time.After(waitFor):
		t.Fatal("abandoned caller did not return")
	}

	close(getter.release)

	select {
	case res := <-followerDone:
		if res.err != nil {
			t.Fatalf("remaining caller: %v", res.err)
		}
		if res.item.id != 7 {
			t.Errorf("remaining caller: got id %d, want 7", res.item.id)
		}
	case <-time.After(waitFor):
		t.Fatal("remaining caller did not return")
	}
}

// TestTTLCacheGetSurvivesSuccessiveAbandonedLookups covers a live caller whose retry joins a second
// lookup that is abandoned as well: it must keep going until it has a result of its own, and never
// be handed a cancellation error for a context that is not cancelled.
func TestTTLCacheGetSurvivesSuccessiveAbandonedLookups(t *testing.T) {
	getter := newBlockingGetter()

	c := New[int64, testPrincipal](getter, time.Minute)
	defer c.Stop()

	type caller struct {
		cancel context.CancelFunc
		done   chan error
		item   chan testPrincipal
	}

	start := func(name string) *caller {
		ctx, cancel := context.WithCancel(context.WithValue(context.Background(), callerKey{}, name))
		cl := &caller{cancel: cancel, done: make(chan error, 1), item: make(chan testPrincipal, 1)}
		go func() {
			item, err := c.Get(ctx, 7)
			cl.item <- item
			cl.done <- err
		}()

		return cl
	}

	callers := map[string]*caller{}
	defer func() {
		for _, cl := range callers {
			cl.cancel()
		}
	}()

	// The first caller owns the in-flight lookup, the next two join it.
	callers["A"] = start("A")
	<-getter.leaders
	callers["B"] = start("B")
	callers["C"] = start("C")
	time.Sleep(settle)

	// Abandon the first lookup. One of the two others starts a lookup of its own, the other joins it.
	callers["A"].cancel()

	var second any
	select {
	case second = <-getter.leaders:
	case <-time.After(waitFor):
		t.Fatal("no caller started a second lookup")
	}
	time.Sleep(settle)

	// Abandon that lookup as well, which leaves exactly one live caller.
	leader, _ := second.(string)
	callers[leader].cancel()
	close(getter.release)

	for name, cl := range callers {
		if name == "A" || name == leader {
			continue
		}

		select {
		case err := <-cl.done:
			if err != nil {
				t.Fatalf("live caller %s: %v", name, err)
			}
			if item := <-cl.item; item.id != 7 {
				t.Errorf("live caller %s: got id %d, want 7", name, item.id)
			}
		case <-time.After(waitFor):
			t.Fatalf("live caller %s did not return", name)
		}
	}
}

// findManyFailsGetter serves single keys but fails every batched lookup, the way a database blip
// that hits one query of a request does.
type findManyFailsGetter struct {
	err error
}

func (g *findManyFailsGetter) Find(_ context.Context, key int64) (testPrincipal, error) {
	return testPrincipal{id: key}, nil
}

func (g *findManyFailsGetter) FindMany(_ context.Context, _ []int64) ([]testPrincipal, error) {
	return nil, g.err
}

// TestTTLCacheMapFailedLookupKeepsCachedEntries makes sure a batched lookup that fails for one key
// does not throw away the keys the cache could already serve. Callers batch keys they resolve
// independently of each other, so one failing key must not blank the rest.
func TestTTLCacheMapFailedLookupKeepsCachedEntries(t *testing.T) {
	wantErr := errors.New("database is having a moment")

	c := NewExtended[int64, testPrincipal](&findManyFailsGetter{err: wantErr}, time.Minute)
	defer c.Stop()

	// Key 1 is cached, key 2 is not, so only key 2 reaches the failing batched lookup.
	if _, err := c.Get(context.Background(), 1); err != nil {
		t.Fatalf("warming the cache: %v", err)
	}

	items, err := c.Map(context.Background(), []int64{1, 2})
	if !errors.Is(err, wantErr) {
		t.Fatalf("got error %v, want %v", err, wantErr)
	}

	if item, ok := items[1]; !ok {
		t.Error("the cached key was dropped because another key failed")
	} else if item.id != 1 {
		t.Errorf("got id %d, want 1", item.id)
	}

	if _, ok := items[2]; ok {
		t.Error("the failed key was reported as found")
	}
}
