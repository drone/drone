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

	"github.com/harness/gitness/app/auth/authz"
	gitevents "github.com/harness/gitness/app/events/git"
	pullreqevents "github.com/harness/gitness/app/events/pullreq"
	"github.com/harness/gitness/app/services/codecomments"
	"github.com/harness/gitness/app/services/codeowners"
	"github.com/harness/gitness/app/services/label"
	"github.com/harness/gitness/app/services/protection"
	"github.com/harness/gitness/app/services/refcache"
	"github.com/harness/gitness/app/sse"
	"github.com/harness/gitness/app/store"
	"github.com/harness/gitness/app/url"
	"github.com/harness/gitness/events"
	"github.com/harness/gitness/git"
	"github.com/harness/gitness/pubsub"
	"github.com/harness/gitness/store/database/dbtx"
	"github.com/harness/gitness/types"

	"github.com/google/wire"
)

var WireSet = wire.NewSet(
	ProvideCodeOwnerReevaluator,
	ProvideService,
	ProvideListService,
)

func ProvideService(ctx context.Context,
	config *types.Config,
	gitReaderFactory *events.ReaderFactory[*gitevents.Reader],
	pullReqEvFactory *events.ReaderFactory[*pullreqevents.Reader],
	pullReqEvReporter *pullreqevents.Reporter,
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
	principalInfoCache store.PrincipalInfoCache,
	codeCommentView store.CodeCommentView,
	codeCommentMigrator *codecomments.Migrator,
	fileViewStore store.PullReqFileViewStore,
	pubsub pubsub.PubSub,
	urlProvider url.Provider,
	sseStreamer sse.Streamer,
	codeOwnerReevaluator *CodeOwnerReevaluator,
) (*Service, error) {
	return New(ctx,
		config,
		gitReaderFactory,
		pullReqEvFactory,
		pullReqEvReporter,
		tx,
		authorizer,
		git,
		repoFinder,
		repoStore,
		pullreqStore,
		activityStore,
		autoMergeStore,
		principalStore,
		reviewerStore,
		reviewerSuggestionStore,
		userGroupReviewerStore,
		codeCommentView,
		codeCommentMigrator,
		fileViewStore,
		principalInfoCache,
		pubsub,
		urlProvider,
		sseStreamer,
		codeOwnerReevaluator,
	)
}

// ProvideCodeOwnerReevaluator provides the code owner re-evaluation. It is driven by the server config and runs
// without agent, run limit and debounce until those are provided.
func ProvideCodeOwnerReevaluator(
	config *types.Config,
	codeOwners *codeowners.Service,
	reviewerSuggestionStore store.PullReqReviewerSuggestionStore,
	pullreqStore store.PullReqStore,
	activityStore store.PullReqActivityStore,
	principalInfoCache store.PrincipalInfoCache,
	authorizer authz.Authorizer,
	principalStore store.PrincipalStore,
	enricher CodeOwnerContextEnricher,
) *CodeOwnerReevaluator {
	return NewCodeOwnerReevaluator(
		NewConfigCodeOwnerSettings(config),
		codeOwners,
		nil,
		nil,
		nil,
		NewAuthzCodeOwnerAccess(authorizer, principalStore),
		enricher,
		reviewerSuggestionStore,
		pullreqStore,
		activityStore,
		principalInfoCache,
	)
}

func ProvideListService(
	tx dbtx.Transactor,
	git git.Interface,
	authorizer authz.Authorizer,
	spaceStore store.SpaceStore,
	pullreqStore store.PullReqStore,
	checkStore store.CheckStore,
	repoFinder refcache.RepoFinder,
	labelSvc *label.Service,
	protectionManager *protection.Manager,
) *ListService {
	return NewListService(
		tx,
		git,
		authorizer,
		spaceStore,
		pullreqStore,
		checkStore,
		repoFinder,
		labelSvc,
		protectionManager,
	)
}
