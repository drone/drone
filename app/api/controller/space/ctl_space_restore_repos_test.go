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

package space

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/harness/gitness/app/api/controller/limiter"
	"github.com/harness/gitness/app/api/controller/repo"
	repoevents "github.com/harness/gitness/app/events/repo"
	"github.com/harness/gitness/app/services/instrument"
	"github.com/harness/gitness/app/services/publickey"
	spacesvc "github.com/harness/gitness/app/services/space"
	"github.com/harness/gitness/audit"
	"github.com/harness/gitness/events"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/check"

	"github.com/stretchr/testify/require"
)

// restoreLimiter fails the limits it is configured with and allows everything else.
type restoreLimiter struct {
	limiter.ResourceLimiter
	repoCountErr error
	storageErr   error
}

func (l restoreLimiter) RepoCount(context.Context, int64, int) error { return l.repoCountErr }

func (l restoreLimiter) RootSpaceStorage(context.Context, int64) error { return l.storageErr }

// ctlPassthroughTx runs the work in the transaction the caller already holds: restoring a space wraps the restore of
// its repositories in its own transaction, and a nested serializable one blocks on SQLite.
type ctlPassthroughTx struct{}

func (ctlPassthroughTx) WithTx(ctx context.Context, fn func(context.Context) error, _ ...any) error {
	return fn(ctx)
}

// ctlNewRepoController builds a repository controller with only what restoring a repository needs.
func ctlNewRepoController(
	e *ctlEnv,
	reporter *repoevents.Reporter,
	resourceLimiter limiter.ResourceLimiter,
) *repo.Controller {
	return repo.NewController(
		&types.Config{}, ctlPassthroughTx{}, nil, nil, e.repos, nil, nil, e.spaces,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, e.spaceFinder, e.repoFinder,
		nil, nil, nil, nil, nil, reporter, nil, resourceLimiter, nil, audit.New(),
		nil, check.RepoIdentifierDefault, nil, e.publicAccess, nil, instrument.Noop{}, nil, nil, nil, ctlSSE{},
		nil, nil, publickey.SignatureVerifyService{}, nil, nil, nil, nil, nil, nil,
	)
}

func TestCtlSpaceController_RestoreReportsRestoredRepositories(t *testing.T) {
	ctx := context.Background()
	e := ctlNewEnv(t, true)
	s := e.session()

	system, err := events.ProvideSystem(
		events.Config{Mode: events.ModeInMemory, Namespace: "restore", MaxStreamLength: 100},
		nil, events.NewNoopCollector())
	require.NoError(t, err)
	reporter, err := repoevents.NewReporter(system)
	require.NoError(t, err)
	factory, err := repoevents.NewReaderFactory(system)
	require.NoError(t, err)

	var mu sync.Mutex
	var restored []*repoevents.RestoredPayload
	canceler, err := factory.Launch(ctx, "restore-group", "restore-reader", func(r *repoevents.Reader) error {
		r.Configure(events.WithConcurrency(1))
		return r.RegisterRestored(func(_ context.Context, ev *events.Event[*repoevents.RestoredPayload]) error {
			mu.Lock()
			defer mu.Unlock()
			restored = append(restored, ev.Payload)
			return nil
		})
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = canceler.Cancel() })

	// Deleting a space soft-deletes its repositories through the repository controller.
	e.ctrl.spaceSvc = spacesvc.NewService(
		e.tx, nil, nil, e.repos, e.spaces, e.spacePaths, nil, nil, nil, e.spaceFinder, nil, nil,
		ctlNewRepoController(e, reporter, limiter.NewResourceLimiter()))

	parent := e.createSpace(t, "parent", 0)
	e.createRepo(t, parent, "repo1")
	e.createRepo(t, parent, "repo2")

	del, err := e.ctrl.SoftDelete(ctx, s, "parent")
	require.NoError(t, err)

	t.Run("space limit exceeded", func(t *testing.T) {
		ctrl := *e.ctrl
		ctrl.resourceLimiter = restoreLimiter{repoCountErr: errors.New("too many repos")}
		ctrl.repoCtrl = ctlNewRepoController(e, reporter, limiter.NewResourceLimiter())

		_, err := ctrl.Restore(ctx, s, "parent", del.DeletedAt, &RestoreInput{})
		require.ErrorIs(t, err, limiter.ErrMaxNumReposReached)
	})

	t.Run("space over its storage limit", func(t *testing.T) {
		ctrl := *e.ctrl
		overLimit := &limiter.TotalQuotaStorageError{Level: limiter.TotalQuotaLevelOverLimit}
		ctrl.resourceLimiter = restoreLimiter{storageErr: overLimit}
		ctrl.repoCtrl = ctlNewRepoController(e, reporter, limiter.NewResourceLimiter())

		_, err := ctrl.Restore(ctx, s, "parent", del.DeletedAt, &RestoreInput{})
		require.ErrorIs(t, err, overLimit)
	})

	t.Run("a repository cannot be restored", func(t *testing.T) {
		ctrl := *e.ctrl
		ctrl.repoCtrl = ctlNewRepoController(e, reporter, restoreLimiter{repoCountErr: errors.New("repo limit")})

		_, err := ctrl.Restore(ctx, s, "parent", del.DeletedAt, &RestoreInput{})
		require.ErrorContains(t, err, "failed to restore space repositories")
	})

	// Every failure above rolled the restore back, so no event can have been reported.
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	require.Empty(t, restored)
	mu.Unlock()

	t.Run("restores the space and reports each repository after the commit", func(t *testing.T) {
		ctrl := *e.ctrl
		ctrl.repoCtrl = ctlNewRepoController(e, reporter, limiter.NewResourceLimiter())

		out, err := ctrl.Restore(ctx, s, "parent", del.DeletedAt, &RestoreInput{})
		require.NoError(t, err)
		require.Equal(t, "parent", out.Identifier)

		require.Eventually(t, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(restored) == 2
		}, 5*time.Second, 20*time.Millisecond)

		mu.Lock()
		defer mu.Unlock()
		paths := make([]string, 0, len(restored))
		for _, payload := range restored {
			paths = append(paths, payload.RepoPath)
			require.Equal(t, "main", payload.DefaultBranch)
			require.Equal(t, s.Principal.ID, payload.PrincipalID)
		}
		require.ElementsMatch(t, []string{"parent/repo1", "parent/repo2"}, paths)
	})
}
