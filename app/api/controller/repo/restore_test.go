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

package repo

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/harness/gitness/app/api/controller/limiter"
	"github.com/harness/gitness/app/auth"
	repoevents "github.com/harness/gitness/app/events/repo"
	"github.com/harness/gitness/app/store"
	"github.com/harness/gitness/events"
	"github.com/harness/gitness/types"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// passthroughTx is a dbtx.Transactor that runs the transaction function directly,
// standing in for a real database transaction in tests that don't need one.
type passthroughTx struct{}

func (passthroughTx) WithTx(ctx context.Context, fn func(ctx context.Context) error, _ ...any) error {
	return fn(ctx)
}

// restoreLimiterStub is Unlimited with a chosen RootSpaceStorage verdict, isolating
// RestoreNoAuth's storage check from its separate RepoCount check.
type restoreLimiterStub struct {
	limiter.Unlimited
	rootSpaceStorageErr error
}

func (s restoreLimiterStub) RootSpaceStorage(context.Context, int64) error {
	return s.rootSpaceStorageErr
}

// stubRepoStoreRestore is a store.RepoStore that only implements Restore, calling
// onRestore and echoing the repo back unchanged. Any other method call panics on the
// embedded nil interface, which is the point: it proves that method wasn't reached.
type stubRepoStoreRestore struct {
	store.RepoStore
	onRestore func()
}

func (s stubRepoStoreRestore) Restore(
	_ context.Context, repo *types.Repository, _ *string, _ *int64,
) (*types.Repository, error) {
	s.onRestore()
	return repo, nil
}

// TestRestoreNoAuth_StorageOverLimitBlocksRestore pins that RestoreNoAuth rejects a
// restore into a space over its enforced storage limit before ever reaching the
// store. repoStore is left nil on the controller: a call to repoStore.Restore would
// panic on the nil interface, which is what proves the check stopped the restore
// rather than merely returning some error.
func TestRestoreNoAuth_StorageOverLimitBlocksRestore(t *testing.T) {
	overLimit := &limiter.TotalQuotaStorageError{Level: limiter.TotalQuotaLevelOverLimit}

	c := &Controller{
		tx:              passthroughTx{},
		resourceLimiter: restoreLimiterStub{rootSpaceStorageErr: overLimit},
	}

	repo := &types.Repository{ID: 1, ParentID: 2}

	_, err := c.RestoreNoAuth(context.Background(), &auth.Session{}, repo, nil, 2)

	require.Error(t, err)
	assert.ErrorIs(t, err, overLimit)
}

// TestRestoreNoAuth_StorageAdvisoryLevelDoesNotBlock pins that an advisory-level verdict
// (below the space's enforced limit) does not stop RestoreNoAuth from reaching the
// store, unlike the over-limit case above.
func TestRestoreNoAuth_StorageAdvisoryLevelDoesNotBlock(t *testing.T) {
	warn := &limiter.TotalQuotaStorageError{Level: limiter.TotalQuotaLevelWarn}

	restoreCalled := false
	reporter, _ := newRestoreTestEvents(t)
	c := &Controller{
		tx:              passthroughTx{},
		resourceLimiter: restoreLimiterStub{rootSpaceStorageErr: warn},
		repoStore:       stubRepoStoreRestore{onRestore: func() { restoreCalled = true }},
		eventReporter:   reporter,
	}

	repo := &types.Repository{ID: 1, ParentID: 2}

	_, err := c.RestoreNoAuth(context.Background(), &auth.Session{}, repo, nil, 2)

	require.NoError(t, err)
	assert.True(t, restoreCalled, "expected repoStore.Restore to be called")
}

// TestRestoreNoAuth_ReportsRestoredEvent pins that a successful restore reports the restored event with the
// repository's path and branch state, so consumers that disabled anything on soft delete can re-enable it.
func TestRestoreNoAuth_ReportsRestoredEvent(t *testing.T) {
	reporter, readerFactory := newRestoreTestEvents(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	received := startRestoredReader(ctx, t, reporter, readerFactory)

	c := &Controller{
		tx:              passthroughTx{},
		resourceLimiter: restoreLimiterStub{},
		repoStore:       stubRepoStoreRestore{onRestore: func() {}},
		eventReporter:   reporter,
	}
	repo := &types.Repository{ID: 1, ParentID: 2, Path: "acc/org/repo", DefaultBranch: "main", IsEmpty: true}
	session := &auth.Session{Principal: types.Principal{ID: 7}}

	_, err := c.RestoreNoAuth(ctx, session, repo, nil, 2)
	require.NoError(t, err)

	select {
	case payload := <-received:
		assert.Equal(t, int64(1), payload.RepoID)
		assert.Equal(t, int64(7), payload.PrincipalID)
		assert.Equal(t, "acc/org/repo", payload.RepoPath)
		assert.Equal(t, "main", payload.DefaultBranch)
		assert.True(t, payload.IsEmpty)
	case <-time.After(10 * time.Second):
		t.Fatal("restored event was not reported")
	}
}

// TestRestoreNoEventNoAuth_LeavesReportingToCaller pins that the in-transaction restore used by space restore reports
// nothing itself: only the caller's ReportRestored, made after its transaction commits, produces the event.
func TestRestoreNoEventNoAuth_LeavesReportingToCaller(t *testing.T) {
	reporter, readerFactory := newRestoreTestEvents(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	received := startRestoredReader(ctx, t, reporter, readerFactory)

	c := &Controller{
		tx:              passthroughTx{},
		resourceLimiter: restoreLimiterStub{},
		repoStore:       stubRepoStoreRestore{onRestore: func() {}},
		eventReporter:   reporter,
	}
	repo := &types.Repository{ID: 3, ParentID: 2, Path: "acc/org/repo3", DefaultBranch: "main"}

	restored, err := c.RestoreNoEventNoAuth(ctx, repo, nil, 2)
	require.NoError(t, err)

	// The reader is known to be live, so silence here means the restore itself reported nothing.
	select {
	case payload := <-received:
		t.Fatalf("restore reported an event for repo %d before the caller did", payload.RepoID)
	case <-time.After(time.Second):
	}

	c.ReportRestored(ctx, &auth.Session{Principal: types.Principal{ID: 7}}, restored)

	select {
	case payload := <-received:
		assert.Equal(t, int64(3), payload.RepoID)
	case <-time.After(10 * time.Second):
		t.Fatal("restored event was not reported")
	}
	select {
	case payload := <-received:
		t.Fatalf("unexpected second restored event for repo %d", payload.RepoID)
	case <-time.After(time.Second):
	}
}

// startRestoredReader launches a reader for restored events and returns the payloads it receives, excluding its
// own readiness probes. The in-memory broker delivers only to consumer groups that already exist, and Launch creates
// the group in a goroutine, so a probe event is re-sent until the reader has seen one; sending a single event right
// after Launch races the group's creation and was flaky on loaded machines.
func startRestoredReader(
	ctx context.Context,
	t *testing.T,
	reporter *repoevents.Reporter,
	readerFactory *events.ReaderFactory[*repoevents.Reader],
) <-chan *repoevents.RestoredPayload {
	t.Helper()

	const probeRepoID = -1
	received := make(chan *repoevents.RestoredPayload, 4)
	ready := make(chan struct{})
	var markReady sync.Once

	_, err := readerFactory.Launch(ctx, "restore-test", "restore-test", func(r *repoevents.Reader) error {
		return r.RegisterRestored(func(_ context.Context, e *events.Event[*repoevents.RestoredPayload]) error {
			if e.Payload.RepoID == probeRepoID {
				markReady.Do(func() { close(ready) })
				return nil
			}
			received <- e.Payload
			return nil
		})
	})
	require.NoError(t, err)

	deadline := time.After(10 * time.Second)
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		reporter.Restored(ctx, &repoevents.RestoredPayload{Base: repoevents.Base{RepoID: probeRepoID}})
		select {
		case <-ready:
			return received
		case <-deadline:
			t.Fatal("restored event reader did not become ready")
		case <-ticker.C:
		}
	}
}

func newRestoreTestEvents(t *testing.T) (*repoevents.Reporter, *events.ReaderFactory[*repoevents.Reader]) {
	t.Helper()

	eventSystem, err := events.ProvideSystem(events.Config{
		Mode:            events.ModeInMemory,
		MaxStreamLength: 100,
	}, nil, events.NewNoopCollector())
	require.NoError(t, err)

	reporter, err := repoevents.NewReporter(eventSystem)
	require.NoError(t, err)
	readerFactory, err := repoevents.NewReaderFactory(eventSystem)
	require.NoError(t, err)

	return reporter, readerFactory
}
