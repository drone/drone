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
	"testing"

	pullreqevents "github.com/harness/gitness/app/events/pullreq"
	"github.com/harness/gitness/events"
	"github.com/harness/gitness/types"

	"github.com/stretchr/testify/require"
)

// renderReviewerAdded renders reviewer_added.html through the real mail client and returns the body.
func renderReviewerAdded(t *testing.T, payload *ReviewerAddedPayload) string {
	t.Helper()

	stub := &mailerStub{}
	recipient := &types.PrincipalInfo{ID: 2, DisplayName: "Recipient", Email: "recipient@example.com"}

	err := NewMailClient(stub).SendReviewerAdded(context.Background(), []*types.PrincipalInfo{recipient}, payload)
	require.NoError(t, err)
	require.Len(t, stub.calls, 1)

	return stub.calls[0].Body
}

func TestReviewerAddedEmail_ReRequestWording(t *testing.T) {
	t.Parallel()

	alice := &types.PrincipalInfo{ID: 2, DisplayName: "Alice", Email: "alice@example.com"}

	// The re-request wording must win over every reason, since the reviewer is already on the PR.
	reasons := []ReviewerAddedReason{
		"",
		ReviewerAddedReasonRequested,
		ReviewerAddedReasonCodeOwners,
		ReviewerAddedReasonDefault,
		ReviewerAddedReasonUserGroupRequested,
		ReviewerAddedReasonUserGroupCodeOwners,
		ReviewerAddedReasonUserGroupDefault,
	}

	for _, reason := range reasons {
		t.Run("reason="+string(reason), func(t *testing.T) {
			t.Parallel()

			body := renderReviewerAdded(t, &ReviewerAddedPayload{
				Base:       buildBasePayload(),
				Reviewer:   alice,
				Reason:     reason,
				IsReReview: true,
			})

			require.Contains(t, body, "A review was re-requested from <b>@Alice</b> for the Pull request: <b>#42:My PR</b>")
			require.NotContains(t, body, "was added as")
			require.Contains(t, body, "View pull request #42")
		})
	}
}

func TestReviewerAddedEmail_AddWordingIsUnchanged(t *testing.T) {
	t.Parallel()

	alice := &types.PrincipalInfo{ID: 2, DisplayName: "Alice", Email: "alice@example.com"}

	tests := []struct {
		reason ReviewerAddedReason
		want   string
	}{
		{"", "<b>@Alice</b> was added as a reviewer for the Pull request"},
		{ReviewerAddedReasonRequested, "<b>@Alice</b> was added as a reviewer for the Pull request"},
		{ReviewerAddedReasonCodeOwners, "<b>@Alice</b> was added as a code owner reviewer (CODEOWNERS)"},
		{ReviewerAddedReasonDefault, "<b>@Alice</b> was added as a default reviewer by a repository rule"},
		{ReviewerAddedReasonUserGroupRequested, "was added as a reviewer as a member of a reviewer group"},
		{ReviewerAddedReasonUserGroupCodeOwners, "was added as a reviewer as a member of a code owner group"},
		{ReviewerAddedReasonUserGroupDefault, "was added as a reviewer as a member of a default reviewer group"},
	}

	for _, test := range tests {
		t.Run("reason="+string(test.reason), func(t *testing.T) {
			t.Parallel()

			body := renderReviewerAdded(t, &ReviewerAddedPayload{
				Base:     buildBasePayload(),
				Reviewer: alice,
				Reason:   test.reason,
			})

			require.Contains(t, body, test.want)
			require.NotContains(t, body, "re-requested")
		})
	}
}

func notifyReviewerAddedEventForTest(
	t *testing.T,
	author, reviewer *types.PrincipalInfo,
	actorID int64,
	isReReview bool,
) *testNotificationClient {
	t.Helper()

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
				author.ID:   author,
				reviewer.ID: reviewer,
			},
		},
		urlProvider:        &urlProviderStub{prURL: "https://example/pr/99"},
		notificationClient: notifClient,
	}

	event := &events.Event[*pullreqevents.ReviewerAddedPayload]{
		Payload: &pullreqevents.ReviewerAddedPayload{
			Base:       pullreqevents.Base{PullReqID: 20, TargetRepoID: 10, PrincipalID: actorID},
			ReviewerID: reviewer.ID,
			IsReReview: isReReview,
		},
	}

	require.NoError(t, svc.notifyReviewerAdded(context.Background(), event))

	return notifClient
}

func TestNotifyReviewerAdded_ReRequestFlagReachesTheEmailPayload(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, DisplayName: "Author", Email: "author@example.com"}
	reviewer := &types.PrincipalInfo{ID: 2, DisplayName: "Reviewer", Email: "reviewer@example.com"}

	tests := []struct {
		name       string
		isReReview bool
	}{
		{"re-request", true},
		{"add", false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			notifClient := notifyReviewerAddedEventForTest(t, author, reviewer, author.ID, test.isReReview)

			require.Len(t, notifClient.reviewerAddedCalls, 1)
			require.Equal(t, test.isReReview, notifClient.reviewerAddedCalls[0].payload.IsReReview)

			// Recipients are the same as for an add: the author and the reviewer.
			recipients := notifClient.reviewerAddedCalls[0].recipients
			require.Len(t, recipients, 2)
			require.Equal(t, author.ID, recipients[0].ID)
			require.Equal(t, reviewer.ID, recipients[1].ID)
		})
	}
}

func TestNotifyReviewerAdded_ReRequestByTheReviewerMailsOnlyTheAuthor(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, DisplayName: "Author", Email: "author@example.com"}
	reviewer := &types.PrincipalInfo{ID: 2, DisplayName: "Reviewer", Email: "reviewer@example.com"}

	// Same rule as for an add: the person who triggered it is never mailed about their own action.
	notifClient := notifyReviewerAddedEventForTest(t, author, reviewer, reviewer.ID, true)

	require.Len(t, notifClient.reviewerAddedCalls, 1)
	recipients := notifClient.reviewerAddedCalls[0].recipients
	require.Len(t, recipients, 1)
	require.Equal(t, author.ID, recipients[0].ID)
}
