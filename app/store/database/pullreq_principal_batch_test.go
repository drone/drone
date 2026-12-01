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

package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/harness/gitness/types"

	"github.com/guregu/null"
)

// countingPrincipalCache records how a store asks for principal infos: one batched Map call, or
// one Get per principal.
type countingPrincipalCache struct {
	mu   sync.Mutex
	gets []int64
	maps [][]int64
}

func (c *countingPrincipalCache) Stats() (int64, int64)        { return 0, 0 }
func (c *countingPrincipalCache) Evict(context.Context, int64) {}

func (c *countingPrincipalCache) Get(_ context.Context, id int64) (*types.PrincipalInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.gets = append(c.gets, id)

	return principalInfoFor(id), nil
}

func (c *countingPrincipalCache) Map(_ context.Context, ids []int64) (map[int64]*types.PrincipalInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.maps = append(c.maps, append([]int64(nil), ids...))

	infos := make(map[int64]*types.PrincipalInfo, len(ids))
	for _, id := range ids {
		infos[id] = principalInfoFor(id)
	}

	return infos, nil
}

func principalInfoFor(id int64) *types.PrincipalInfo {
	return &types.PrincipalInfo{
		ID:          id,
		UID:         fmt.Sprintf("uid-%d", id),
		DisplayName: fmt.Sprintf("principal %d", id),
	}
}

func mergedPullReq(createdBy, mergedBy int64) *pullReq {
	return &pullReq{
		CreatedBy: createdBy,
		MergedBy:  null.Int{NullInt64: sql.NullInt64{Int64: mergedBy, Valid: true}},
	}
}

// TestMapPullReqBatchesAuthorAndMerger covers CODE-7029: the author and the merger of a merged pull
// request were looked up one after the other, so every pull request read paid two round trips and
// exposed two separate windows in which the request could be cancelled.
func TestMapPullReqBatchesAuthorAndMerger(t *testing.T) {
	pCache := &countingPrincipalCache{}
	s := &PullReqStore{pCache: pCache}

	pr := s.mapPullReq(context.Background(), mergedPullReq(1, 2))
	if pr == nil {
		t.Fatal("expected pull request")
	}

	if len(pCache.gets) != 0 {
		t.Errorf("principal infos fetched one by one: %v, want a single batched lookup", pCache.gets)
	}
	if len(pCache.maps) != 1 {
		t.Fatalf("got %d batched lookups, want 1", len(pCache.maps))
	}

	ids := slices.Clone(pCache.maps[0])
	slices.Sort(ids)
	if !slices.Equal(ids, []int64{1, 2}) {
		t.Errorf("batched lookup asked for %v, want [1 2]", ids)
	}

	if pr.Author.ID != 1 {
		t.Errorf("got author %d, want 1", pr.Author.ID)
	}
	if pr.Merger == nil {
		t.Fatal("expected merger")
	}
	if pr.Merger.ID != 2 {
		t.Errorf("got merger %d, want 2", pr.Merger.ID)
	}
}

// TestMapPullReqOpenRequestAsksForAuthorOnly makes sure batching does not start resolving a merger
// that a pull request does not have.
func TestMapPullReqOpenRequestAsksForAuthorOnly(t *testing.T) {
	pCache := &countingPrincipalCache{}
	s := &PullReqStore{pCache: pCache}

	pr := s.mapPullReq(context.Background(), &pullReq{CreatedBy: 1})
	if pr == nil {
		t.Fatal("expected pull request")
	}

	if len(pCache.gets) != 0 {
		t.Errorf("principal infos fetched one by one: %v, want a single batched lookup", pCache.gets)
	}
	if len(pCache.maps) != 1 {
		t.Fatalf("got %d batched lookups, want 1", len(pCache.maps))
	}
	if !slices.Equal(pCache.maps[0], []int64{1}) {
		t.Errorf("batched lookup asked for %v, want [1]", pCache.maps[0])
	}

	if pr.Author.ID != 1 {
		t.Errorf("got author %d, want 1", pr.Author.ID)
	}
	if pr.Merger != nil {
		t.Errorf("got merger %v, want none", pr.Merger)
	}
}

// TestMapPullReqActivityBatchesAuthorAndResolver covers the same unbatched pair of lookups in the
// activity store: a resolved comment paid two round trips per activity.
func TestMapPullReqActivityBatchesAuthorAndResolver(t *testing.T) {
	pCache := &countingPrincipalCache{}
	s := &PullReqActivityStore{pCache: pCache}

	act := &pullReqActivity{
		CreatedBy:  1,
		ResolvedBy: null.Int{NullInt64: sql.NullInt64{Int64: 2, Valid: true}},
		Metadata:   []byte("{}"),
	}

	got, err := s.mapPullReqActivity(context.Background(), act)
	if err != nil {
		t.Fatalf("mapPullReqActivity: %v", err)
	}

	if len(pCache.gets) != 0 {
		t.Errorf("principal infos fetched one by one: %v, want a single batched lookup", pCache.gets)
	}
	if len(pCache.maps) != 1 {
		t.Fatalf("got %d batched lookups, want 1", len(pCache.maps))
	}

	ids := slices.Clone(pCache.maps[0])
	slices.Sort(ids)
	if !slices.Equal(ids, []int64{1, 2}) {
		t.Errorf("batched lookup asked for %v, want [1 2]", ids)
	}

	if got.Author.ID != 1 {
		t.Errorf("got author %d, want 1", got.Author.ID)
	}
	if got.Resolver == nil || got.Resolver.ID != 2 {
		t.Errorf("got resolver %v, want principal 2", got.Resolver)
	}
}

// TestMapPullReqActivityUnresolvedAsksForAuthorOnly makes sure batching does not start resolving a
// resolver that an activity does not have.
func TestMapPullReqActivityUnresolvedAsksForAuthorOnly(t *testing.T) {
	pCache := &countingPrincipalCache{}
	s := &PullReqActivityStore{pCache: pCache}

	got, err := s.mapPullReqActivity(context.Background(), &pullReqActivity{CreatedBy: 1, Metadata: []byte("{}")})
	if err != nil {
		t.Fatalf("mapPullReqActivity: %v", err)
	}

	if len(pCache.maps) != 1 {
		t.Fatalf("got %d batched lookups, want 1", len(pCache.maps))
	}
	if !slices.Equal(pCache.maps[0], []int64{1}) {
		t.Errorf("batched lookup asked for %v, want [1]", pCache.maps[0])
	}
	if got.Resolver != nil {
		t.Errorf("got resolver %v, want none", got.Resolver)
	}
}

// TestMapPullReqReviewerBatchesPrincipals covers the same unbatched pair of lookups in the reviewer
// store, which always resolves two principals per reviewer.
func TestMapPullReqReviewerBatchesPrincipals(t *testing.T) {
	pCache := &countingPrincipalCache{}
	s := &PullReqReviewerStore{pCache: pCache}

	got := s.mapPullReqReviewer(context.Background(), &pullReqReviewer{CreatedBy: 1, PrincipalID: 2})
	if got == nil {
		t.Fatal("expected reviewer")
	}

	if len(pCache.gets) != 0 {
		t.Errorf("principal infos fetched one by one: %v, want a single batched lookup", pCache.gets)
	}
	if len(pCache.maps) != 1 {
		t.Fatalf("got %d batched lookups, want 1", len(pCache.maps))
	}

	ids := slices.Clone(pCache.maps[0])
	slices.Sort(ids)
	if !slices.Equal(ids, []int64{1, 2}) {
		t.Errorf("batched lookup asked for %v, want [1 2]", ids)
	}

	if got.AddedBy.ID != 1 {
		t.Errorf("got addedBy %d, want 1", got.AddedBy.ID)
	}
	if got.Reviewer.ID != 2 {
		t.Errorf("got reviewer %d, want 2", got.Reviewer.ID)
	}
}

// TestMapPullReqSelfMergedRequestAsksOnce covers the common case of the author merging their own
// pull request: that is one principal, so it must cost one lookup of one key.
func TestMapPullReqSelfMergedRequestAsksOnce(t *testing.T) {
	pCache := &countingPrincipalCache{}
	s := &PullReqStore{pCache: pCache}

	pr := s.mapPullReq(context.Background(), mergedPullReq(1, 1))
	if pr == nil {
		t.Fatal("expected pull request")
	}

	if len(pCache.maps) != 1 {
		t.Fatalf("got %d batched lookups, want 1", len(pCache.maps))
	}
	if pr.Author.ID != 1 {
		t.Errorf("got author %d, want 1", pr.Author.ID)
	}
	if pr.Merger == nil || pr.Merger.ID != 1 {
		t.Errorf("got merger %v, want principal 1", pr.Merger)
	}
}

// partialPrincipalCache fails a batched lookup the way the cache does when one of the keys could not
// be loaded: it reports the error, and hands back the principals it could still serve.
type partialPrincipalCache struct {
	served map[int64]*types.PrincipalInfo
	err    error
}

func (c partialPrincipalCache) Stats() (int64, int64)        { return 0, 0 }
func (c partialPrincipalCache) Evict(context.Context, int64) {}

func (c partialPrincipalCache) Get(_ context.Context, id int64) (*types.PrincipalInfo, error) {
	if info, ok := c.served[id]; ok {
		return info, nil
	}

	return nil, c.err
}

func (c partialPrincipalCache) Map(_ context.Context, ids []int64) (map[int64]*types.PrincipalInfo, error) {
	infos := make(map[int64]*types.PrincipalInfo, len(ids))
	for _, id := range ids {
		if info, ok := c.served[id]; ok {
			infos[id] = info
		}
	}

	return infos, c.err
}

// partialCache serves every id but the one it is told to fail.
func partialCache(failing int64) partialPrincipalCache {
	return partialPrincipalCache{
		served: map[int64]*types.PrincipalInfo{1: principalInfoFor(1), 2: principalInfoFor(2)},
		err:    errors.New("database is having a moment"),
	}.without(failing)
}

func (c partialPrincipalCache) without(id int64) partialPrincipalCache {
	served := make(map[int64]*types.PrincipalInfo, len(c.served))
	for k, v := range c.served {
		if k != id {
			served[k] = v
		}
	}

	return partialPrincipalCache{served: served, err: c.err}
}

// TestMapPullReqFailedMergerKeepsAuthor makes sure batching the two lookups did not couple them: a
// principal the cache can still serve has to reach the response even when the other one failed.
func TestMapPullReqFailedMergerKeepsAuthor(t *testing.T) {
	s := &PullReqStore{pCache: partialCache(2)}

	pr := s.mapPullReq(context.Background(), mergedPullReq(1, 2))
	if pr == nil {
		t.Fatal("expected pull request")
	}

	if pr.Author.ID != 1 {
		t.Errorf("got author %d, want the author that the cache could serve (1)", pr.Author.ID)
	}
	if pr.Merger != nil {
		t.Errorf("got merger %v, want none", pr.Merger)
	}
}

// TestMapPullReqActivityFailedResolverKeepsAuthor is the same for the activity store.
func TestMapPullReqActivityFailedResolverKeepsAuthor(t *testing.T) {
	s := &PullReqActivityStore{pCache: partialCache(2)}

	act := &pullReqActivity{
		CreatedBy:  1,
		ResolvedBy: null.Int{NullInt64: sql.NullInt64{Int64: 2, Valid: true}},
		Metadata:   []byte("{}"),
	}

	got, err := s.mapPullReqActivity(context.Background(), act)
	if err != nil {
		t.Fatalf("mapPullReqActivity: %v", err)
	}

	if got.Author.ID != 1 {
		t.Errorf("got author %d, want the author that the cache could serve (1)", got.Author.ID)
	}
	if got.Resolver != nil {
		t.Errorf("got resolver %v, want none", got.Resolver)
	}
}

// TestMapPullReqReviewerFailedAdderKeepsReviewer is the same for the reviewer store, where the
// failing principal is the one that added the reviewer.
func TestMapPullReqReviewerFailedAdderKeepsReviewer(t *testing.T) {
	s := &PullReqReviewerStore{pCache: partialCache(1)}

	got := s.mapPullReqReviewer(context.Background(), &pullReqReviewer{CreatedBy: 1, PrincipalID: 2})
	if got == nil {
		t.Fatal("expected reviewer")
	}

	if got.Reviewer.ID != 2 {
		t.Errorf("got reviewer %d, want the reviewer that the cache could serve (2)", got.Reviewer.ID)
	}
	if got.AddedBy.ID != 0 {
		t.Errorf("got addedBy %d, want none", got.AddedBy.ID)
	}
}
