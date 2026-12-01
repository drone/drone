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

package pullreq

import (
	"context"
	"sync"
	"time"

	"github.com/harness/gitness/app/auth/authz"
	"github.com/harness/gitness/app/bootstrap"
	gitevents "github.com/harness/gitness/app/events/git"
	pullreqevents "github.com/harness/gitness/app/events/pullreq"
	"github.com/harness/gitness/app/githook"
	"github.com/harness/gitness/app/services/codecomments"
	"github.com/harness/gitness/app/services/refcache"
	"github.com/harness/gitness/app/sse"
	"github.com/harness/gitness/app/store"
	"github.com/harness/gitness/app/url"
	"github.com/harness/gitness/events"
	"github.com/harness/gitness/git"
	"github.com/harness/gitness/pubsub"
	"github.com/harness/gitness/store/database/dbtx"
	"github.com/harness/gitness/stream"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"
)

// gitEventIdleTimeout is how long a git event may be handled before the message is re-claimed and the
// event handled a second time. Everything the handler does inline has to stay well below it.
const gitEventIdleTimeout = 15 * time.Second

// codeOwnerReevaluator refreshes the code owner recommendations of a pull request after a push.
type codeOwnerReevaluator interface {
	Reevaluate(ctx context.Context, repo *types.RepositoryCore, pr *types.PullReq) error
}

type Service struct {
	pullreqEvReporter       *pullreqevents.Reporter
	tx                      dbtx.Transactor
	authorizer              authz.Authorizer
	git                     git.Interface
	repoFinder              refcache.RepoFinder
	repoStore               store.RepoStore
	pullreqStore            store.PullReqStore
	activityStore           store.PullReqActivityStore
	autoMergeStore          store.AutoMergeStore
	principalStore          store.PrincipalStore
	reviewerStore           store.PullReqReviewerStore
	reviewerSuggestionStore store.PullReqReviewerSuggestionStore
	userGroupReviewerStore  store.UserGroupReviewerStore
	codeCommentView         store.CodeCommentView
	principalInfoCache      store.PrincipalInfoCache
	codeCommentMigrator     *codecomments.Migrator
	fileViewStore           store.PullReqFileViewStore
	sseStreamer             sse.Streamer
	urlProvider             url.Provider
	codeOwnerReevaluator    codeOwnerReevaluator // optional

	cancelMutex        sync.Mutex
	cancelMergeability map[string]context.CancelFunc

	pubsub pubsub.PubSub
}

//nolint:funlen // needs refactoring
func New(ctx context.Context,
	config *types.Config,
	gitReaderFactory *events.ReaderFactory[*gitevents.Reader],
	pullreqEvReaderFactory *events.ReaderFactory[*pullreqevents.Reader],
	pullreqEvReporter *pullreqevents.Reporter,
	tx dbtx.Transactor,
	authorizer authz.Authorizer,
	git git.Interface,
	repoFinder refcache.RepoFinder,
	repoStore store.RepoStore,
	pullreqStore store.PullReqStore,
	activityStore store.PullReqActivityStore,
	autoMergeStore store.AutoMergeStore,
	principalStore store.PrincipalStore,
	reviewerStore store.PullReqReviewerStore,
	reviewerSuggestionStore store.PullReqReviewerSuggestionStore,
	userGroupReviewerStore store.UserGroupReviewerStore,
	codeCommentView store.CodeCommentView,
	codeCommentMigrator *codecomments.Migrator,
	fileViewStore store.PullReqFileViewStore,
	principalInfoCache store.PrincipalInfoCache,
	bus pubsub.PubSub,
	urlProvider url.Provider,
	sseStreamer sse.Streamer,
	codeOwnerReevaluator *CodeOwnerReevaluator,
) (*Service, error) {
	service := &Service{
		pullreqEvReporter:       pullreqEvReporter,
		tx:                      tx,
		authorizer:              authorizer,
		git:                     git,
		repoFinder:              repoFinder,
		repoStore:               repoStore,
		pullreqStore:            pullreqStore,
		activityStore:           activityStore,
		autoMergeStore:          autoMergeStore,
		principalStore:          principalStore,
		reviewerStore:           reviewerStore,
		reviewerSuggestionStore: reviewerSuggestionStore,
		userGroupReviewerStore:  userGroupReviewerStore,
		principalInfoCache:      principalInfoCache,
		codeCommentView:         codeCommentView,
		urlProvider:             urlProvider,
		codeCommentMigrator:     codeCommentMigrator,
		fileViewStore:           fileViewStore,
		cancelMergeability:      make(map[string]context.CancelFunc),
		pubsub:                  bus,
		sseStreamer:             sseStreamer,
	}

	// A nil pointer must not become a non-nil interface.
	if codeOwnerReevaluator != nil {
		service.codeOwnerReevaluator = codeOwnerReevaluator
	}

	var err error

	// handle git branch events to trigger specific pull request events

	const groupGit = "gitness:pullreq:git"
	_, err = gitReaderFactory.Launch(ctx, groupGit, config.InstanceID,
		func(r *gitevents.Reader) error {
			r.Configure(
				stream.WithConcurrency(config.PullReq.GitEventsConcurrency),
				stream.WithHandlerOptions(
					stream.WithIdleTimeout(gitEventIdleTimeout),
					stream.WithMaxRetries(3),
				))

			_ = r.RegisterBranchUpdated(service.updatePullReqOnBranchUpdate)
			_ = r.RegisterBranchDeleted(service.handleBranchDeleted)

			return nil
		})
	if err != nil {
		return nil, err
	}

	// pull request file viewed maintenance

	const groupPullReqFileViewed = "gitness:pullreq:fileviewed"
	_, err = pullreqEvReaderFactory.Launch(ctx, groupPullReqFileViewed, config.InstanceID,
		func(r *pullreqevents.Reader) error {
			const idleTimeout = 30 * time.Second
			r.Configure(
				stream.WithConcurrency(config.PullReq.FileViewedConcurrency),
				stream.WithHandlerOptions(
					stream.WithIdleTimeout(idleTimeout),
					stream.WithMaxRetries(1),
				))

			_ = r.RegisterBranchUpdated(service.handleFileViewedOnBranchUpdate)

			return nil
		})
	if err != nil {
		return nil, err
	}

	// mergeability check
	const groupPullReqMergeable = "gitness:pullreq:mergeable"
	_, err = pullreqEvReaderFactory.Launch(ctx, groupPullReqMergeable, config.InstanceID,
		func(r *pullreqevents.Reader) error {
			const idleTimeout = 30 * time.Second
			r.Configure(
				stream.WithConcurrency(config.PullReq.MergeabilityConcurrency),
				stream.WithHandlerOptions(
					stream.WithIdleTimeout(idleTimeout),
					stream.WithMaxRetries(2),
				))

			_ = r.RegisterCreated(service.mergeCheckOnCreated)
			_ = r.RegisterBranchUpdated(service.mergeCheckOnBranchUpdate)
			_ = r.RegisterReopened(service.mergeCheckOnReopen)
			_ = r.RegisterTargetBranchChanged(service.mergeCheckOnTargetBranchChange)

			return nil
		})
	if err != nil {
		return nil, err
	}

	// cancel any previous pr mergeability check
	// payload is oldsha.
	_ = bus.Subscribe(ctx, cancelMergeCheckKey, func(payload []byte) error {
		oldSHA := string(payload)
		if oldSHA == "" {
			return nil
		}

		service.cancelMutex.Lock()
		defer service.cancelMutex.Unlock()

		cancel := service.cancelMergeability[oldSHA]
		if cancel != nil {
			cancel()
		}

		delete(service.cancelMergeability, oldSHA)

		return nil
	}, pubsub.WithChannelNamespace("pullreq"))

	// mergeability check
	const groupPullReqCodeComments = "gitness:pullreq:codecomments"
	_, err = pullreqEvReaderFactory.Launch(ctx, groupPullReqCodeComments, config.InstanceID,
		func(r *pullreqevents.Reader) error {
			const idleTimeout = 10 * time.Second
			r.Configure(
				stream.WithConcurrency(config.PullReq.CodeCommentsConcurrency),
				stream.WithHandlerOptions(
					stream.WithIdleTimeout(idleTimeout),
					stream.WithMaxRetries(2),
				))

			_ = r.RegisterBranchUpdated(service.updateCodeCommentsOnBranchUpdate)
			_ = r.RegisterReopened(service.updateCodeCommentsOnReopen)

			return nil
		})
	if err != nil {
		return nil, err
	}

	return service, nil
}

// NewWithReviewerStores builds a Service exposing only the reviewer limit dependencies.
// It is meant for tests in other packages that need to exercise CheckReviewerLimit
// without constructing the full Service via New.
func NewWithReviewerStores(
	pullreqStore store.PullReqStore,
	reviewerStore store.PullReqReviewerStore,
	userGroupReviewerStore store.UserGroupReviewerStore,
) *Service {
	return &Service{
		pullreqStore:           pullreqStore,
		reviewerStore:          reviewerStore,
		userGroupReviewerStore: userGroupReviewerStore,
	}
}

// NewWithReviewerAddStores builds a Service exposing only the dependencies of AddReviewer and ReRequestReviewer.
// It is meant for tests in other packages that need to exercise adding or re-requesting a reviewer
// without constructing the full Service via New.
func NewWithReviewerAddStores(
	tx dbtx.Transactor,
	authorizer authz.Authorizer,
	principalStore store.PrincipalStore,
	pullreqStore store.PullReqStore,
	activityStore store.PullReqActivityStore,
	reviewerStore store.PullReqReviewerStore,
	reviewerSuggestionStore store.PullReqReviewerSuggestionStore,
	userGroupReviewerStore store.UserGroupReviewerStore,
) *Service {
	return &Service{
		tx:                      tx,
		authorizer:              authorizer,
		principalStore:          principalStore,
		pullreqStore:            pullreqStore,
		activityStore:           activityStore,
		reviewerStore:           reviewerStore,
		reviewerSuggestionStore: reviewerSuggestionStore,
		userGroupReviewerStore:  userGroupReviewerStore,
	}
}

// createRPCSystemReferencesWriteParams creates base write parameters for write operations.
func createRPCSystemReferencesWriteParams(
	ctx context.Context,
	urlProvider url.Provider,
	repoID int64,
	repoGITUID string,
) (git.WriteParams, error) {
	principal := bootstrap.NewSystemServiceSession().Principal

	return githook.CreateWriteParamsForOperation(
		ctx,
		urlProvider.GetInternalAPIURL(ctx),
		git.Identity{
			Name:  principal.DisplayName,
			Email: principal.Email,
		},
		repoID,
		repoGITUID,
		principal.ID,
		true,
		enum.GitOpTypeAPISystemRefs,
	)
}
