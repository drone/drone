// Copyright 2023 Harness, Inc.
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
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/exp/constraints"
)

// TTLCache is a generic TTL based cache that stores objects for the specified period.
// The TTLCache has no maximum capacity, so the idea is to store objects for short period.
// The goal of the TTLCache is to reduce database load.
// Every instance of TTLCache has a background routine that purges stale items.
type TTLCache[K comparable, V any] struct {
	mx        sync.RWMutex
	cache     map[K]cacheEntry[V]
	purgeStop chan struct{}
	stopOnce  sync.Once
	getter    Getter[K, V]
	loadMx    sync.Mutex
	loading   map[K]*lookup[V]
	maxAge    time.Duration
	countHit  atomic.Int64
	countMiss atomic.Int64
}

// ExtendedTTLCache is an extended version of the TTLCache.
type ExtendedTTLCache[K constraints.Ordered, V Identifiable[K]] struct {
	TTLCache[K, V]
	getter ExtendedGetter[K, V]
}

type cacheEntry[V any] struct {
	added time.Time
	data  V
}

// lookup is a single getter call that all callers of the same key share. Its result is readable
// once done is closed.
type lookup[V any] struct {
	done chan struct{}
	item V
	err  error
}

// New creates a new TTLCache instance and a background routine
// that periodically purges stale items.
func New[K comparable, V any](getter Getter[K, V], maxAge time.Duration) *TTLCache[K, V] {
	c := &TTLCache[K, V]{
		cache:     make(map[K]cacheEntry[V]),
		purgeStop: make(chan struct{}),
		getter:    getter,
		loading:   make(map[K]*lookup[V]),
		maxAge:    maxAge,
	}

	go c.purger()

	return c
}

// NewExtended creates a new TTLCacheExtended instance and a background routine
// that periodically purges stale items.
func NewExtended[K constraints.Ordered, V Identifiable[K]](
	getter ExtendedGetter[K, V],
	maxAge time.Duration,
) *ExtendedTTLCache[K, V] {
	c := &ExtendedTTLCache[K, V]{
		TTLCache: TTLCache[K, V]{
			cache:     make(map[K]cacheEntry[V]),
			purgeStop: make(chan struct{}),
			getter:    getter,
			loading:   make(map[K]*lookup[V]),
			maxAge:    maxAge,
		},
		getter: getter,
	}

	go c.purger()

	return c
}

// purger periodically evicts stale items from the Cache.
func (c *TTLCache[K, V]) purger() {
	purgeTick := time.NewTicker(time.Minute)
	defer purgeTick.Stop()

	for {
		select {
		case <-c.purgeStop:
			return
		case now := <-purgeTick.C:
			c.mx.Lock()
			for id, v := range c.cache {
				if now.Sub(v.added) >= c.maxAge {
					delete(c.cache, id)
				}
			}
			c.mx.Unlock()
		}
	}
}

// Stop stops the internal purger of stale elements.
func (c *TTLCache[K, V]) Stop() {
	c.stopOnce.Do(func() { close(c.purgeStop) })
}

// Stats returns number of cache hits and misses and can be used to monitor the cache efficiency.
func (c *TTLCache[K, V]) Stats() (int64, int64) {
	return c.countHit.Load(), c.countMiss.Load()
}

func (c *TTLCache[K, V]) Evict(_ context.Context, key K) {
	c.mx.Lock()
	delete(c.cache, key)
	c.mx.Unlock()
}

func (c *TTLCache[K, V]) EvictAll(_ context.Context) {
	c.mx.Lock()
	clear(c.cache)
	c.mx.Unlock()
}

func (c *TTLCache[K, V]) fetch(key K, now time.Time) (V, bool) {
	c.mx.RLock()
	defer c.mx.RUnlock()

	item, ok := c.cache[key]
	if !ok || now.Sub(item.added) > c.maxAge {
		c.countMiss.Add(1)
		var nothing V
		return nothing, false
	}

	c.countHit.Add(1)

	// we deliberately don't update the `item.added` timestamp for `now` because
	// we want to cache the items only for a short period.

	return item.data, true
}

// Map returns map with all objects requested through the slice of IDs.
//
// Callers batch keys that they resolve independently of each other, so a failed lookup of one key
// must not cost them the others: on an error the returned map still holds every key that the cache
// could serve from memory.
func (c *ExtendedTTLCache[K, V]) Map(ctx context.Context, keys []K) (map[K]V, error) {
	m := make(map[K]V)
	now := time.Now()

	keys = Deduplicate(keys)

	// Check what's already available in the cache.

	var idx int
	for idx < len(keys) {
		key := keys[idx]

		item, ok := c.fetch(key, now)
		if !ok {
			idx++
			continue
		}

		// found in cache: Add to the result map and remove the ID from the list.
		m[key] = item
		keys[idx] = keys[len(keys)-1]
		keys = keys[:len(keys)-1]
	}

	if len(keys) == 0 {
		return m, nil
	}

	// A request that is already gone can't be served, so don't hand the getter a lookup that is
	// cancelled before it starts. The error says that no lookup was made, because a message about a
	// failed one would read as a database error in the logs of the caller.
	if err := ctx.Err(); err != nil {
		return m, fmt.Errorf("cache: skipped lookup of many: %w", err)
	}

	// Pull entries from the getter that are not in the cache.

	items, err := c.getter.FindMany(ctx, keys)
	if err != nil {
		return m, fmt.Errorf("cache: failed to find many: %w", err)
	}

	c.mx.Lock()
	defer c.mx.Unlock()

	for _, item := range items {
		id := item.Identifier()
		m[id] = item
		c.cache[id] = cacheEntry[V]{
			added: now,
			data:  item,
		}
	}

	return m, nil
}

// Get returns one object by its ID.
func (c *TTLCache[K, V]) Get(ctx context.Context, key K) (V, error) {
	now := time.Now()
	var nothing V

	// A cached key is served without ever looking at the context, so only a miss can report that
	// the request behind it is gone.
	item, ok := c.fetch(key, now)
	if ok {
		return item, nil
	}

	// A request that is already gone can't be served, so don't hand the getter a lookup that is
	// cancelled before it starts. The error says that no lookup was made, because a message about a
	// failed one would read as a database error in the logs of the caller.
	if err := ctx.Err(); err != nil {
		return nothing, fmt.Errorf("cache: skipped lookup of one: %w", err)
	}

	item, err := c.load(ctx, key, now)
	if err != nil {
		return nothing, fmt.Errorf("cache: failed to find one: %w", err)
	}

	return item, nil
}

// load pulls one key through the getter and caches it. Lookups of the same key that are in flight
// at the same time are collapsed into a single getter call, so a key that a fan-out of concurrent
// requests all need costs one query instead of one per request.
//
// Lookups are collapsed by the cache key itself, so that two keys are shared only if the cache
// considers them the same key. A rendering of the key would be a second, weaker notion of identity:
// composite keys such as a permission of a principal in a space render ambiguously, and two
// different keys would then be served one result.
//
// The collapsed lookup runs on the context of the caller that starts it. That caller can disappear
// mid-flight and fail the callers waiting on it, so those start or join another lookup, until one
// of them completes or their own context is done.
func (c *TTLCache[K, V]) load(ctx context.Context, key K, now time.Time) (V, error) {
	var nothing V

	// A lookup that was abandoned is repeated for as long as this caller is still around to receive
	// the result. The loop ends because every repetition follows a lookup that another caller walked
	// away from, and a lookup this caller starts itself can only be abandoned by this caller.
	for {
		l, owned := c.joinLookup(key)
		if owned {
			c.runLookup(ctx, key, now, l)
		} else {
			select {
			case <-l.done:
			case <-ctx.Done():
				// Waiting for a lookup of somebody else is pointless once this caller is gone.
				return nothing, ctx.Err()
			}
		}

		err := l.err
		if err == nil {
			return l.item, nil
		}

		// Only a lookup that its own caller walked away from is worth repeating, and only for a
		// caller that is still around to receive the result.
		var abandoned abandonedError
		if !errors.As(err, &abandoned) || ctx.Err() != nil {
			return nothing, err
		}
	}
}

// joinLookup returns the lookup of the key that is already in flight, or registers a new one. The
// second return value reports whether the caller owns the returned lookup and has to run it.
func (c *TTLCache[K, V]) joinLookup(key K) (*lookup[V], bool) {
	c.loadMx.Lock()
	defer c.loadMx.Unlock()

	if l, ok := c.loading[key]; ok {
		return l, false
	}

	l := &lookup[V]{
		done: make(chan struct{}),
		// Pre-set so that a getter which panics leaves the waiting callers with an error instead of
		// a zero value that looks like a successful lookup.
		err: errLookupIncomplete,
	}
	c.loading[key] = l

	return l, true
}

// runLookup calls the getter and publishes the result to every caller waiting on the lookup. The
// lookup is unregistered and the waiting callers are released even if the getter panics.
func (c *TTLCache[K, V]) runLookup(ctx context.Context, key K, now time.Time, l *lookup[V]) {
	defer func() {
		c.loadMx.Lock()
		delete(c.loading, key)
		c.loadMx.Unlock()

		close(l.done)
	}()

	item, err := c.getter.Find(ctx, key)
	if err != nil {
		// The getter can report a cancelled lookup without wrapping the context error, so the
		// context of this caller is checked as well.
		if ctxErr := ctx.Err(); ctxErr != nil {
			l.err = abandonedError{err: err, ctxErr: ctxErr}
			return
		}

		l.err = err

		return
	}

	c.mx.Lock()
	c.cache[key] = cacheEntry[V]{
		added: now,
		data:  item,
	}
	c.mx.Unlock()

	l.item, l.err = item, nil
}

// errLookupIncomplete reports a lookup that ended without producing a result or an error of its
// own, which a getter can only do by panicking.
var errLookupIncomplete = errors.New("lookup did not complete")

// abandonedError marks a getter call that failed because the caller that started it gave up. It
// reports the error of the getter and unwraps to the context error as well, so that a cancellation
// the getter reported as plain text is still detectable with errors.Is.
type abandonedError struct {
	err    error
	ctxErr error
}

func (e abandonedError) Error() string   { return e.err.Error() }
func (e abandonedError) Unwrap() []error { return []error{e.err, e.ctxErr} }

// Deduplicate is a utility function that removes duplicates from slice.
func Deduplicate[V constraints.Ordered](slice []V) []V {
	if len(slice) <= 1 {
		return slice
	}

	slices.Sort(slice)

	pointer := 0
	for i := 1; i < len(slice); i++ {
		if slice[pointer] != slice[i] {
			pointer++
			slice[pointer] = slice[i]
		}
	}

	return slice[:pointer+1]
}
