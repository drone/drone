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

package notification

import (
	"context"
	"errors"
	"testing"

	pullreqevents "github.com/harness/gitness/app/events/pullreq"
	"github.com/harness/gitness/app/store"
	"github.com/harness/gitness/app/url"
	"github.com/harness/gitness/events"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"

	"github.com/stretchr/testify/require"
)

type repoStoreStub struct {
	store.RepoStore
	repo *types.Repository
	err  error
}

func (s *repoStoreStub) Find(_ context.Context, _ int64) (*types.Repository, error) {
	return s.repo, s.err
}

type pullReqStoreStub struct {
	store.PullReqStore
	pr  *types.PullReq
	err error
}

func (s *pullReqStoreStub) Find(_ context.Context, _ int64) (*types.PullReq, error) {
	return s.pr, s.err
}

type principalInfoCacheStub struct {
	store.PrincipalInfoCache
	byID    map[int64]*types.PrincipalInfo
	errByID map[int64]error
}

func (s *principalInfoCacheStub) Get(_ context.Context, id int64) (*types.PrincipalInfo, error) {
	if err, ok := s.errByID[id]; ok {
		return nil, err
	}
	if principal, ok := s.byID[id]; ok {
		return principal, nil
	}
	return nil, errors.New("principal not found")
}

type urlProviderStub struct {
	url.Provider
	prURL string
}

func (s *urlProviderStub) GenerateUIPRURL(_ context.Context, _ string, _ int64) string {
	return s.prURL
}

func TestProcessUserGroupReviewerAddedEvent_ExcludesAuthorFromMembers(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, DisplayName: "Author", Email: "author@example.com"}
	reviewerA := &types.PrincipalInfo{ID: 2, DisplayName: "Alice", Email: "alice@example.com"}
	reviewerB := &types.PrincipalInfo{ID: 3, DisplayName: "Bob", Email: "bob@example.com"}

	svc := &Service{
		repoStore: &repoStoreStub{repo: &types.Repository{ID: 10, Path: "space/repo"}},
		pullReqStore: &pullReqStoreStub{pr: &types.PullReq{
			ID:        20,
			Number:    99,
			CreatedBy: author.ID,
			Title:     "PR title",
		}},
		principalInfoCache: &principalInfoCacheStub{
			byID: map[int64]*types.PrincipalInfo{
				author.ID:    author,
				reviewerA.ID: reviewerA,
				reviewerB.ID: reviewerB,
			},
		},
		urlProvider:           &urlProviderStub{prURL: "https://example/pr/99"},
		pullReqReviewersStore: &pullReqReviewerStoreStub{},
	}

	event := &events.Event[*pullreqevents.UserGroupReviewerAddedPayload]{
		Payload: &pullreqevents.UserGroupReviewerAddedPayload{
			Base: pullreqevents.Base{PullReqID: 20, TargetRepoID: 10},
			ReviewerIDs: []int64{
				author.ID,
				reviewerA.ID,
				reviewerB.ID,
			},
		},
	}

	base, members, err := svc.processUserGroupReviewerAddedEvent(context.Background(), event)
	require.NoError(t, err)
	require.Equal(t, author.ID, base.Author.ID)
	require.Equal(t, "https://example/pr/99", base.PullReqURL)
	require.Len(t, members, 2)
	require.Equal(t, reviewerA.ID, members[0].ID)
	require.Equal(t, reviewerB.ID, members[1].ID)
}

func TestProcessUserGroupReviewerAddedEvent_ReturnsErrorWhenReviewerLookupFails(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, DisplayName: "Author", Email: "author@example.com"}
	reviewerA := &types.PrincipalInfo{ID: 2, DisplayName: "Alice", Email: "alice@example.com"}
	reviewerB := &types.PrincipalInfo{ID: 3, DisplayName: "Bob", Email: "bob@example.com"}

	svc := &Service{
		repoStore: &repoStoreStub{repo: &types.Repository{ID: 10, Path: "space/repo"}},
		pullReqStore: &pullReqStoreStub{pr: &types.PullReq{
			ID:        20,
			Number:    99,
			CreatedBy: author.ID,
			Title:     "PR title",
		}},
		principalInfoCache: &principalInfoCacheStub{
			byID: map[int64]*types.PrincipalInfo{
				author.ID:    author,
				reviewerA.ID: reviewerA,
				reviewerB.ID: reviewerB,
			},
			errByID: map[int64]error{
				reviewerB.ID: errors.New("cache failure"),
			},
		},
		urlProvider:           &urlProviderStub{prURL: "https://example/pr/99"},
		pullReqReviewersStore: &pullReqReviewerStoreStub{},
	}

	event := &events.Event[*pullreqevents.UserGroupReviewerAddedPayload]{
		Payload: &pullreqevents.UserGroupReviewerAddedPayload{
			Base:        pullreqevents.Base{PullReqID: 20, TargetRepoID: 10},
			ReviewerIDs: []int64{reviewerA.ID, reviewerB.ID},
		},
	}

	_, _, err := svc.processUserGroupReviewerAddedEvent(context.Background(), event)
	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to get reviewer from principalInfoCache")
}

type testNotificationClient struct {
	reviewersAddedCalls []*reviewersAddedCall
	reviewerAddedCalls  []*reviewerAddedCall
	reviewersAddedErr   error
	reviewerAddedErr    error
}

type reviewersAddedCall struct {
	recipients []*types.PrincipalInfo
	payload    *ReviewersAddedPayload
}

type reviewerAddedCall struct {
	recipients []*types.PrincipalInfo
	payload    *ReviewerAddedPayload
}

func (c *testNotificationClient) SendReviewersAdded(
	_ context.Context, recipients []*types.PrincipalInfo, payload *ReviewersAddedPayload,
) error {
	c.reviewersAddedCalls = append(c.reviewersAddedCalls, &reviewersAddedCall{
		recipients: recipients,
		payload:    payload,
	})
	return c.reviewersAddedErr
}

func (c *testNotificationClient) SendUserGroupReviewerAdded(
	_ context.Context, recipients []*types.PrincipalInfo, payload *ReviewersAddedPayload,
) error {
	c.reviewersAddedCalls = append(c.reviewersAddedCalls, &reviewersAddedCall{
		recipients: recipients,
		payload:    payload,
	})
	return c.reviewersAddedErr
}

func (c *testNotificationClient) SendReviewerAdded(
	_ context.Context, recipients []*types.PrincipalInfo, payload *ReviewerAddedPayload,
) error {
	c.reviewerAddedCalls = append(c.reviewerAddedCalls, &reviewerAddedCall{
		recipients: recipients,
		payload:    payload,
	})
	return c.reviewerAddedErr
}

func (c *testNotificationClient) SendCommentPRAuthor(
	_ context.Context, _ []*types.PrincipalInfo, _ *CommentPayload) error {
	return nil
}
func (c *testNotificationClient) SendCommentMentions(
	_ context.Context, _ []*types.PrincipalInfo, _ *CommentPayload) error {
	return nil
}
func (c *testNotificationClient) SendCommentParticipants(
	_ context.Context, _ []*types.PrincipalInfo, _ *CommentPayload) error {
	return nil
}
func (c *testNotificationClient) SendPullReqBranchUpdated(
	_ context.Context, _ []*types.PrincipalInfo, _ *PullReqBranchUpdatedPayload) error {
	return nil
}
func (c *testNotificationClient) SendReviewSubmitted(
	_ context.Context, _ []*types.PrincipalInfo, _ *ReviewSubmittedPayload) error {
	return nil
}
func (c *testNotificationClient) SendPullReqStateChanged(
	_ context.Context, _ []*types.PrincipalInfo, _ *PullReqStateChangedPayload) error {
	return nil
}

func TestNotifyUserGroupReviewerAdded_SendsGroupedEmailToAuthorAndIndividualToMembers(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, DisplayName: "Author", Email: "author@example.com"}
	reviewerA := &types.PrincipalInfo{ID: 2, DisplayName: "Alice", Email: "alice@example.com"}
	reviewerB := &types.PrincipalInfo{ID: 3, DisplayName: "Bob", Email: "bob@example.com"}

	notifClient := &testNotificationClient{}

	svc := &Service{
		repoStore: &repoStoreStub{repo: &types.Repository{ID: 10, Path: "space/repo"}},
		pullReqStore: &pullReqStoreStub{pr: &types.PullReq{
			ID:        20,
			Number:    99,
			CreatedBy: author.ID,
			Title:     "PR title",
		}},
		principalInfoCache: &principalInfoCacheStub{
			byID: map[int64]*types.PrincipalInfo{
				author.ID:    author,
				reviewerA.ID: reviewerA,
				reviewerB.ID: reviewerB,
			},
		},
		urlProvider:           &urlProviderStub{prURL: "https://example/pr/99"},
		pullReqReviewersStore: &pullReqReviewerStoreStub{},
		notificationClient:    notifClient,
	}

	event := &events.Event[*pullreqevents.UserGroupReviewerAddedPayload]{
		Payload: &pullreqevents.UserGroupReviewerAddedPayload{
			Base: pullreqevents.Base{PullReqID: 20, TargetRepoID: 10},
			ReviewerIDs: []int64{
				author.ID,
				reviewerA.ID,
				reviewerB.ID,
			},
		},
	}

	err := svc.notifyUserGroupReviewerAdded(context.Background(), event)
	require.NoError(t, err)

	// Author should get one email with all reviewers listed
	require.Len(t, notifClient.reviewersAddedCalls, 1)
	authorCall := notifClient.reviewersAddedCalls[0]
	require.Len(t, authorCall.recipients, 1)
	require.Equal(t, author.ID, authorCall.recipients[0].ID)
	require.Equal(t, 2, authorCall.payload.ReviewerCount)
	require.Equal(t, "Alice, Bob", authorCall.payload.ReviewerNames)

	// Each reviewer should get an individual email
	require.Len(t, notifClient.reviewerAddedCalls, 2)
	require.Equal(t, reviewerA.ID, notifClient.reviewerAddedCalls[0].recipients[0].ID)
	require.Equal(t, reviewerA.ID, notifClient.reviewerAddedCalls[0].payload.Reviewer.ID)
	require.Equal(t, reviewerB.ID, notifClient.reviewerAddedCalls[1].recipients[0].ID)
	require.Equal(t, reviewerB.ID, notifClient.reviewerAddedCalls[1].payload.Reviewer.ID)
}

func TestNotifyUserGroupReviewerAdded_ReturnsEarlyWhenNoMembers(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, DisplayName: "Author", Email: "author@example.com"}

	notifClient := &testNotificationClient{}

	svc := &Service{
		repoStore: &repoStoreStub{repo: &types.Repository{ID: 10, Path: "space/repo"}},
		pullReqStore: &pullReqStoreStub{pr: &types.PullReq{
			ID:        20,
			Number:    99,
			CreatedBy: author.ID,
			Title:     "PR title",
		}},
		principalInfoCache: &principalInfoCacheStub{
			byID: map[int64]*types.PrincipalInfo{
				author.ID: author,
			},
		},
		urlProvider:           &urlProviderStub{prURL: "https://example/pr/99"},
		pullReqReviewersStore: &pullReqReviewerStoreStub{},
		notificationClient:    notifClient,
	}

	// Only the author is in the group
	event := &events.Event[*pullreqevents.UserGroupReviewerAddedPayload]{
		Payload: &pullreqevents.UserGroupReviewerAddedPayload{
			Base:        pullreqevents.Base{PullReqID: 20, TargetRepoID: 10},
			ReviewerIDs: []int64{author.ID},
		},
	}

	err := svc.notifyUserGroupReviewerAdded(context.Background(), event)
	require.NoError(t, err)

	// No emails should be sent
	require.Empty(t, notifClient.reviewersAddedCalls)
	require.Empty(t, notifClient.reviewerAddedCalls)
}

func TestNotifyUserGroupReviewerAdded_ReturnsErrorWhenAuthorEmailFails(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, DisplayName: "Author", Email: "author@example.com"}
	reviewerA := &types.PrincipalInfo{ID: 2, DisplayName: "Alice", Email: "alice@example.com"}

	notifClient := &testNotificationClient{
		reviewersAddedErr: errors.New("email service unavailable"),
	}

	svc := &Service{
		repoStore: &repoStoreStub{repo: &types.Repository{ID: 10, Path: "space/repo"}},
		pullReqStore: &pullReqStoreStub{pr: &types.PullReq{
			ID:        20,
			Number:    99,
			CreatedBy: author.ID,
			Title:     "PR title",
		}},
		principalInfoCache: &principalInfoCacheStub{
			byID: map[int64]*types.PrincipalInfo{
				author.ID:    author,
				reviewerA.ID: reviewerA,
			},
		},
		urlProvider:           &urlProviderStub{prURL: "https://example/pr/99"},
		pullReqReviewersStore: &pullReqReviewerStoreStub{},
		notificationClient:    notifClient,
	}

	event := &events.Event[*pullreqevents.UserGroupReviewerAddedPayload]{
		Payload: &pullreqevents.UserGroupReviewerAddedPayload{
			Base:        pullreqevents.Base{PullReqID: 20, TargetRepoID: 10},
			ReviewerIDs: []int64{author.ID, reviewerA.ID},
		},
	}

	err := svc.notifyUserGroupReviewerAdded(context.Background(), event)
	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to send email")

	// Only author email attempted, no individual reviewer emails sent
	require.Len(t, notifClient.reviewersAddedCalls, 1)
	require.Empty(t, notifClient.reviewerAddedCalls)
}

func TestNotifyUserGroupReviewerAdded_ReturnsErrorWhenReviewerEmailFails(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, DisplayName: "Author", Email: "author@example.com"}
	reviewerA := &types.PrincipalInfo{ID: 2, DisplayName: "Alice", Email: "alice@example.com"}
	reviewerB := &types.PrincipalInfo{ID: 3, DisplayName: "Bob", Email: "bob@example.com"}

	notifClient := &testNotificationClient{
		reviewerAddedErr: errors.New("email service down"),
	}

	svc := &Service{
		repoStore: &repoStoreStub{repo: &types.Repository{ID: 10, Path: "space/repo"}},
		pullReqStore: &pullReqStoreStub{pr: &types.PullReq{
			ID:        20,
			Number:    99,
			CreatedBy: author.ID,
			Title:     "PR title",
		}},
		principalInfoCache: &principalInfoCacheStub{
			byID: map[int64]*types.PrincipalInfo{
				author.ID:    author,
				reviewerA.ID: reviewerA,
				reviewerB.ID: reviewerB,
			},
		},
		urlProvider:           &urlProviderStub{prURL: "https://example/pr/99"},
		pullReqReviewersStore: &pullReqReviewerStoreStub{},
		notificationClient:    notifClient,
	}

	event := &events.Event[*pullreqevents.UserGroupReviewerAddedPayload]{
		Payload: &pullreqevents.UserGroupReviewerAddedPayload{
			Base: pullreqevents.Base{PullReqID: 20, TargetRepoID: 10},
			ReviewerIDs: []int64{
				author.ID,
				reviewerA.ID,
				reviewerB.ID,
			},
		},
	}

	err := svc.notifyUserGroupReviewerAdded(context.Background(), event)
	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to send email")

	// Author email succeeded, but first reviewer email failed
	require.Len(t, notifClient.reviewersAddedCalls, 1)
	require.Len(t, notifClient.reviewerAddedCalls, 1) // Only first attempt
}

type groupEmailFixture struct {
	author         *types.PrincipalInfo
	principals     []*types.PrincipalInfo
	reviewers      []*types.PullReqReviewer
	actorID        int64
	eventReviewers []int64
}

func (f groupEmailFixture) notify(t *testing.T) *testNotificationClient {
	t.Helper()

	byID := map[int64]*types.PrincipalInfo{f.author.ID: f.author}
	for _, principal := range f.principals {
		byID[principal.ID] = principal
	}

	notifClient := &testNotificationClient{}

	svc := &Service{
		repoStore: &repoStoreStub{repo: &types.Repository{ID: 10, Path: "space/repo"}},
		pullReqStore: &pullReqStoreStub{pr: &types.PullReq{
			ID:        20,
			Number:    99,
			CreatedBy: f.author.ID,
			Title:     "PR title",
		}},
		principalInfoCache:    &principalInfoCacheStub{byID: byID},
		urlProvider:           &urlProviderStub{prURL: "https://example/pr/99"},
		notificationClient:    notifClient,
		pullReqReviewersStore: &pullReqReviewerStoreStub{reviewers: f.reviewers},
	}

	event := &events.Event[*pullreqevents.UserGroupReviewerAddedPayload]{
		Payload: &pullreqevents.UserGroupReviewerAddedPayload{
			Base:                 pullreqevents.Base{PullReqID: 20, TargetRepoID: 10, PrincipalID: f.actorID},
			UserGroupReviewerIDs: []int64{100},
			ReviewerIDs:          f.eventReviewers,
		},
	}

	require.NoError(t, svc.notifyUserGroupReviewerAdded(context.Background(), event))

	return notifClient
}

func mailedReviewerIDs(c *testNotificationClient) []int64 {
	ids := make([]int64, 0, len(c.reviewerAddedCalls))
	for _, call := range c.reviewerAddedCalls {
		ids = append(ids, call.recipients[0].ID)
	}
	return ids
}

func TestNotifyUserGroupReviewerAdded_StillMailsPendingIndividualReviewer(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, DisplayName: "Author", Email: "author@example.com"}
	alice := &types.PrincipalInfo{ID: 2, DisplayName: "Alice", Email: "alice@example.com"}
	bob := &types.PrincipalInfo{ID: 3, DisplayName: "Bob", Email: "bob@example.com"}

	// Alice was requested individually and is also in the group: being added via the group is news to her.
	notifClient := groupEmailFixture{
		author:     author,
		principals: []*types.PrincipalInfo{alice, bob},
		reviewers: []*types.PullReqReviewer{{
			PrincipalID:    alice.ID,
			Type:           enum.PullReqReviewerTypeRequested,
			ReviewDecision: enum.PullReqReviewDecisionPending,
		}},
		eventReviewers: []int64{alice.ID, bob.ID},
	}.notify(t)

	require.Equal(t, []int64{alice.ID, bob.ID}, mailedReviewerIDs(notifClient))
}

func TestNotifyUserGroupReviewerAdded_SkipsMemberWhoAlreadyReviewed(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, DisplayName: "Author", Email: "author@example.com"}
	aliceID := int64(2)
	bob := &types.PrincipalInfo{ID: 3, DisplayName: "Bob", Email: "bob@example.com"}

	notifClient := groupEmailFixture{
		author:     author,
		principals: []*types.PrincipalInfo{bob},
		reviewers: []*types.PullReqReviewer{{
			PrincipalID:    aliceID,
			Type:           enum.PullReqReviewerTypeSelfAssigned,
			ReviewDecision: enum.PullReqReviewDecisionApproved,
		}},
		eventReviewers: []int64{aliceID, bob.ID},
	}.notify(t)

	require.Equal(t, []int64{bob.ID}, mailedReviewerIDs(notifClient))
	require.Len(t, notifClient.reviewersAddedCalls, 1)
	require.Equal(t, "Bob", notifClient.reviewersAddedCalls[0].payload.ReviewerNames)
}

func TestNotifyUserGroupReviewerAdded_SkipsActorWhoIsInTheGroup(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, DisplayName: "Author", Email: "author@example.com"}
	actorID := int64(2)
	bob := &types.PrincipalInfo{ID: 3, DisplayName: "Bob", Email: "bob@example.com"}

	notifClient := groupEmailFixture{
		author:         author,
		principals:     []*types.PrincipalInfo{bob},
		actorID:        actorID,
		eventReviewers: []int64{actorID, bob.ID},
	}.notify(t)

	require.Equal(t, []int64{bob.ID}, mailedReviewerIDs(notifClient))
}

func TestNotifyUserGroupReviewerAdded_MailsDuplicateReviewerIDsOnce(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, DisplayName: "Author", Email: "author@example.com"}
	bob := &types.PrincipalInfo{ID: 3, DisplayName: "Bob", Email: "bob@example.com"}

	notifClient := groupEmailFixture{
		author:         author,
		principals:     []*types.PrincipalInfo{bob},
		eventReviewers: []int64{bob.ID, bob.ID},
	}.notify(t)

	require.Equal(t, []int64{bob.ID}, mailedReviewerIDs(notifClient))
	require.Len(t, notifClient.reviewersAddedCalls, 1)
	require.Equal(t, 1, notifClient.reviewersAddedCalls[0].payload.ReviewerCount)
}

func TestNotifyUserGroupReviewerAdded_SendsNothingWhenEveryoneIsFilteredOut(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, DisplayName: "Author", Email: "author@example.com"}
	aliceID := int64(2)

	notifClient := groupEmailFixture{
		author: author,
		reviewers: []*types.PullReqReviewer{{
			PrincipalID:    aliceID,
			ReviewDecision: enum.PullReqReviewDecisionChangeReq,
		}},
		eventReviewers: []int64{author.ID, aliceID},
	}.notify(t)

	require.Empty(t, notifClient.reviewersAddedCalls)
	require.Empty(t, notifClient.reviewerAddedCalls)
}

func TestProcessUserGroupReviewerAddedEvent_ReturnsErrorWhenReviewerListFails(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, DisplayName: "Author", Email: "author@example.com"}

	svc := &Service{
		repoStore: &repoStoreStub{repo: &types.Repository{ID: 10, Path: "space/repo"}},
		pullReqStore: &pullReqStoreStub{pr: &types.PullReq{
			ID: 20, Number: 99, CreatedBy: author.ID, Title: "PR title",
		}},
		principalInfoCache:    &principalInfoCacheStub{byID: map[int64]*types.PrincipalInfo{author.ID: author}},
		urlProvider:           &urlProviderStub{prURL: "https://example/pr/99"},
		pullReqReviewersStore: &pullReqReviewerStoreStub{err: errors.New("boom")},
	}

	event := &events.Event[*pullreqevents.UserGroupReviewerAddedPayload]{
		Payload: &pullreqevents.UserGroupReviewerAddedPayload{
			Base:                 pullreqevents.Base{PullReqID: 20, TargetRepoID: 10},
			UserGroupReviewerIDs: []int64{100},
			ReviewerIDs:          []int64{2},
		},
	}

	_, _, err := svc.processUserGroupReviewerAddedEvent(context.Background(), event)
	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to list pull request reviewers")
}

func TestNotifyUserGroupReviewerAdded_SetsGroupMemberReason(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, DisplayName: "Author", Email: "author@example.com"}
	memberA := &types.PrincipalInfo{ID: 2, DisplayName: "Alice", Email: "alice@example.com"}
	memberB := &types.PrincipalInfo{ID: 3, DisplayName: "Bob", Email: "bob@example.com"}

	// One event per source: all members share its Type -> usergroup_* reason.
	cases := []struct {
		name       string
		eventType  enum.PullReqReviewerType
		wantReason ReviewerAddedReason
	}{
		{"code owners group", enum.PullReqReviewerTypeCodeOwners, ReviewerAddedReasonUserGroupCodeOwners},
		{"default reviewer group", enum.PullReqReviewerTypeDefault, ReviewerAddedReasonUserGroupDefault},
		{"requested group", enum.PullReqReviewerTypeRequested, ReviewerAddedReasonUserGroupRequested},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			notifClient := &testNotificationClient{}
			svc := &Service{
				repoStore: &repoStoreStub{repo: &types.Repository{ID: 10, Path: "space/repo"}},
				pullReqStore: &pullReqStoreStub{pr: &types.PullReq{
					ID: 20, Number: 99, CreatedBy: author.ID, Title: "PR title",
				}},
				principalInfoCache: &principalInfoCacheStub{
					byID: map[int64]*types.PrincipalInfo{
						author.ID:  author,
						memberA.ID: memberA,
						memberB.ID: memberB,
					},
				},
				urlProvider:           &urlProviderStub{prURL: "https://example/pr/99"},
				pullReqReviewersStore: &pullReqReviewerStoreStub{},
				notificationClient:    notifClient,
			}

			event := &events.Event[*pullreqevents.UserGroupReviewerAddedPayload]{
				Payload: &pullreqevents.UserGroupReviewerAddedPayload{
					Base:        pullreqevents.Base{PullReqID: 20, TargetRepoID: 10},
					ReviewerIDs: []int64{memberA.ID, memberB.ID},
					Type:        tc.eventType,
				},
			}

			err := svc.notifyUserGroupReviewerAdded(context.Background(), event)
			require.NoError(t, err)

			require.Len(t, notifClient.reviewerAddedCalls, 2)
			for _, call := range notifClient.reviewerAddedCalls {
				require.Equal(t, tc.wantReason, call.payload.Reason)
			}
		})
	}
}

func TestNotifyUserGroupReviewerAdded_PassesGroupNamesToMemberEmail(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, DisplayName: "Author", Email: "author@example.com"}
	reviewerA := &types.PrincipalInfo{ID: 2, DisplayName: "Alice", Email: "alice@example.com"}
	reviewerB := &types.PrincipalInfo{ID: 3, DisplayName: "Bob", Email: "bob@example.com"}

	notifClient := &testNotificationClient{}
	svc := &Service{
		repoStore: &repoStoreStub{repo: &types.Repository{ID: 10, Path: "space/repo"}},
		pullReqStore: &pullReqStoreStub{pr: &types.PullReq{
			ID: 20, Number: 99, CreatedBy: author.ID, Title: "PR title",
		}},
		principalInfoCache: &principalInfoCacheStub{
			byID: map[int64]*types.PrincipalInfo{
				author.ID: author, reviewerA.ID: reviewerA, reviewerB.ID: reviewerB,
			},
		},
		urlProvider:           &urlProviderStub{prURL: "https://example/pr/99"},
		pullReqReviewersStore: &pullReqReviewerStoreStub{},
		notificationClient:    notifClient,
	}

	event := &events.Event[*pullreqevents.UserGroupReviewerAddedPayload]{
		Payload: &pullreqevents.UserGroupReviewerAddedPayload{
			Base:                   pullreqevents.Base{PullReqID: 20, TargetRepoID: 10},
			ReviewerIDs:            []int64{reviewerA.ID, reviewerB.ID},
			GroupNamesByReviewerID: map[int64]string{reviewerA.ID: "frontend-owners, platform"},
		},
	}

	require.NoError(t, svc.notifyUserGroupReviewerAdded(context.Background(), event))

	require.Len(t, notifClient.reviewerAddedCalls, 2)
	require.Equal(t, "frontend-owners, platform", notifClient.reviewerAddedCalls[0].payload.UserGroupNames)
	require.Empty(t, notifClient.reviewerAddedCalls[1].payload.UserGroupNames)
}
