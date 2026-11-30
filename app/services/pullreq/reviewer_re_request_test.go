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
	"errors"
	"testing"

	mockstore "github.com/harness/gitness/mocks/store"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	reRequestPRID         int64 = 42
	reRequestReviewerID   int64 = 100
	reRequestActorID      int64 = 10
	reRequestHeadSHA            = "head-sha"
	reRequestOldSHA             = "old-sha"
	reRequestInitialStamp int64 = 1000
)

type reRequestFixture struct {
	svc           *Service
	reviewerStore *mockstore.PullReqReviewerStore
	pullreqStore  *mockstore.PullReqStore
	activityStore *mockstore.PullReqActivityStore
	pr            *types.PullReq
	updatedPR     *types.PullReq
	actor         *types.Principal
}

func newReRequestFixture() *reRequestFixture {
	f := &reRequestFixture{
		reviewerStore: &mockstore.PullReqReviewerStore{},
		pullreqStore:  &mockstore.PullReqStore{},
		activityStore: &mockstore.PullReqActivityStore{},
		pr:            &types.PullReq{ID: reRequestPRID, CreatedBy: reRequestActorID, SourceSHA: reRequestHeadSHA},
		updatedPR:     &types.PullReq{ID: reRequestPRID, CreatedBy: reRequestActorID, ActivitySeq: 7},
		actor:         &types.Principal{ID: reRequestActorID},
	}

	f.svc = &Service{
		reviewerStore: f.reviewerStore,
		pullreqStore:  f.pullreqStore,
		activityStore: f.activityStore,
	}

	return f
}

func (f *reRequestFixture) reviewer(decision enum.PullReqReviewDecision, sha string) *types.PullReqReviewer {
	latestReviewID := int64(5)

	return &types.PullReqReviewer{
		PullReqID:      reRequestPRID,
		PrincipalID:    reRequestReviewerID,
		Created:        reRequestInitialStamp,
		Updated:        reRequestInitialStamp,
		Type:           enum.PullReqReviewerTypeRequested,
		LatestReviewID: &latestReviewID,
		ReviewDecision: decision,
		SHA:            sha,
	}
}

func (f *reRequestFixture) assertNoActivity(t *testing.T) {
	t.Helper()

	f.pullreqStore.AssertNotCalled(t, "UpdateActivitySeq", mock.Anything)
	f.activityStore.AssertNotCalled(
		t, "CreateWithPayload", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
	)
}

func TestReRequestReviewer_ResetsApprovedAndReviewed(t *testing.T) {
	t.Parallel()

	decisions := []enum.PullReqReviewDecision{
		enum.PullReqReviewDecisionApproved,
		enum.PullReqReviewDecisionReviewed,
	}

	// The review is reset whether it was submitted on the current head or on an older commit.
	shas := map[string]string{
		"on the current head": reRequestHeadSHA,
		"on an older commit":  reRequestOldSHA,
	}

	for _, decision := range decisions {
		for name, sha := range shas {
			t.Run(string(decision)+" "+name, func(t *testing.T) {
				t.Parallel()

				f := newReRequestFixture()
				reviewer := f.reviewer(decision, sha)

				var (
					gotPayload  types.PullReqActivityPayload
					gotMetadata *types.PullReqActivityMetadata
				)

				f.reviewerStore.On("ResetDecision", reRequestPRID, reRequestReviewerID).Return(true, nil).Once()
				f.pullreqStore.On("UpdateActivitySeq", f.pr).Return(f.updatedPR, nil).Once()
				f.activityStore.
					On("CreateWithPayload", f.updatedPR, reRequestActorID, mock.Anything, mock.Anything).
					Run(func(args mock.Arguments) {
						gotPayload, _ = args.Get(2).(types.PullReqActivityPayload)
						gotMetadata, _ = args.Get(3).(*types.PullReqActivityMetadata)
					}).
					Return(&types.PullReqActivity{}, nil).
					Once()

				outcome, err := f.svc.ReRequestReviewer(context.Background(), f.actor, f.pr, reviewer)
				require.NoError(t, err)
				require.Equal(t, ReRequestOutcomeReset, outcome)

				// The reviewer is now exactly like a newly added one.
				require.Equal(t, enum.PullReqReviewDecisionPending, reviewer.ReviewDecision)
				require.Empty(t, reviewer.SHA)
				require.Nil(t, reviewer.LatestReviewID)
				require.Greater(t, reviewer.Updated, reRequestInitialStamp)
				require.Equal(t, reRequestInitialStamp, reviewer.Created)
				require.Equal(t, enum.PullReqReviewerTypeRequested, reviewer.Type)

				// The timeline entry records the review that was reset, and who it was for.
				require.Equal(t, &types.PullRequestActivityPayloadReviewerReRequest{
					CommitSHA:   sha,
					Decision:    decision,
					PrincipalID: reRequestReviewerID,
					SourceSHA:   reRequestHeadSHA,
				}, gotPayload)
				require.NotNil(t, gotMetadata)
				require.NotNil(t, gotMetadata.Mentions)
				require.Equal(t, []int64{reRequestReviewerID}, gotMetadata.Mentions.IDs)

				f.reviewerStore.AssertExpectations(t)
				f.pullreqStore.AssertExpectations(t)
				f.activityStore.AssertExpectations(t)
			})
		}
	}
}

// timeline registers the re-request entries the guard against repeated mails reads.
func (f *reRequestFixture) timeline(entries ...*types.PullReqActivity) {
	f.activityStore.On("List", reRequestPRID, mock.Anything).Return(entries, nil).Once()
}

func reRequestEntry(t *testing.T, created int64, payload types.PullReqActivityPayload) *types.PullReqActivity {
	t.Helper()

	act := &types.PullReqActivity{Type: payload.ActivityType(), Created: created}
	require.NoError(t, act.SetPayload(payload))

	return act
}

// notifiedEntry is the entry that was written when a change request reviewer was notified for the given head.
func notifiedEntry(t *testing.T, created int64, sourceSHA string) *types.PullReqActivity {
	t.Helper()

	return reRequestEntry(t, created, &types.PullRequestActivityPayloadReviewerReRequest{
		CommitSHA:   reRequestOldSHA,
		Decision:    enum.PullReqReviewDecisionChangeReq,
		PrincipalID: reRequestReviewerID,
		SourceSHA:   sourceSHA,
	})
}

func (f *reRequestFixture) expectActivity(
	got *types.PullReqActivityPayload,
	gotMetadata **types.PullReqActivityMetadata,
) {
	f.pullreqStore.On("UpdateActivitySeq", f.pr).Return(f.updatedPR, nil).Once()
	f.activityStore.
		On("CreateWithPayload", f.updatedPR, reRequestActorID, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			*got, _ = args.Get(2).(types.PullReqActivityPayload)
			*gotMetadata, _ = args.Get(3).(*types.PullReqActivityMetadata)
		}).
		Return(&types.PullReqActivity{}, nil).
		Once()
}

// A change request is never cleared by a re-request: the row keeps its decision and its commit, so it keeps
// blocking the merge until the reviewer approves or is removed.
func TestReRequestReviewer_ChangeRequestIsKeptAndOnlyNotified(t *testing.T) {
	t.Parallel()

	shas := map[string]string{
		"on the current head": reRequestHeadSHA,
		"on an older commit":  reRequestOldSHA,
	}

	for name, sha := range shas {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newReRequestFixture()
			reviewer := f.reviewer(enum.PullReqReviewDecisionChangeReq, sha)
			before := *reviewer

			var (
				gotPayload  types.PullReqActivityPayload
				gotMetadata *types.PullReqActivityMetadata
			)

			f.timeline()
			f.expectActivity(&gotPayload, &gotMetadata)

			outcome, err := f.svc.ReRequestReviewer(context.Background(), f.actor, f.pr, reviewer)
			require.NoError(t, err)
			require.Equal(t, ReRequestOutcomeNotified, outcome)

			// Nothing about the row changed, not even its commit or the link to the review that holds it.
			require.Equal(t, before, *reviewer)
			f.reviewerStore.AssertNotCalled(t, "ResetDecision", mock.Anything, mock.Anything)

			// The timeline records the request, with the change request that is still in place.
			require.Equal(t, &types.PullRequestActivityPayloadReviewerReRequest{
				CommitSHA:   sha,
				Decision:    enum.PullReqReviewDecisionChangeReq,
				PrincipalID: reRequestReviewerID,
				SourceSHA:   reRequestHeadSHA,
			}, gotPayload)
			require.NotNil(t, gotMetadata)
			require.Equal(t, []int64{reRequestReviewerID}, gotMetadata.Mentions.IDs)

			f.activityStore.AssertExpectations(t)
		})
	}
}

// The guard skips a repeated click on a change request, so it does not mail the reviewer again.
func TestReRequestReviewer_ChangeRequestAlreadyNotifiedForThisCommitIsSkipped(t *testing.T) {
	t.Parallel()

	f := newReRequestFixture()
	reviewer := f.reviewer(enum.PullReqReviewDecisionChangeReq, reRequestOldSHA)
	before := *reviewer

	f.timeline(notifiedEntry(t, reRequestInitialStamp+10, reRequestHeadSHA))

	outcome, err := f.svc.ReRequestReviewer(context.Background(), f.actor, f.pr, reviewer)
	require.NoError(t, err)
	require.Equal(t, ReRequestOutcomeNone, outcome)

	require.Equal(t, before, *reviewer)
	f.assertNoActivity(t)
	f.reviewerStore.AssertNotCalled(t, "ResetDecision", mock.Anything, mock.Anything)
}

func TestReRequestReviewer_ChangeRequestIsNotifiedAgainWhenTheGuardDoesNotApply(t *testing.T) {
	t.Parallel()

	otherReviewer := reRequestEntry(t, reRequestInitialStamp+10, &types.PullRequestActivityPayloadReviewerReRequest{
		Decision:    enum.PullReqReviewDecisionChangeReq,
		PrincipalID: reRequestReviewerID + 1,
		SourceSHA:   reRequestHeadSHA,
	})

	tests := []struct {
		name     string
		timeline func(t *testing.T) []*types.PullReqActivity
	}{
		{
			name:     "no earlier request",
			timeline: func(*testing.T) []*types.PullReqActivity { return nil },
		},
		{
			name: "the earlier request was for an older head",
			timeline: func(t *testing.T) []*types.PullReqActivity {
				return []*types.PullReqActivity{notifiedEntry(t, reRequestInitialStamp+10, reRequestOldSHA)}
			},
		},
		{
			name: "the review changed after the earlier request",
			timeline: func(t *testing.T) []*types.PullReqActivity {
				// The reviewer approved and then requested changes again, so this is a different change request.
				return []*types.PullReqActivity{notifiedEntry(t, reRequestInitialStamp-10, reRequestHeadSHA)}
			},
		},
		{
			name: "the earlier request was for somebody else",
			timeline: func(*testing.T) []*types.PullReqActivity {
				return []*types.PullReqActivity{otherReviewer}
			},
		},
		{
			name: "the latest request was a reset",
			timeline: func(t *testing.T) []*types.PullReqActivity {
				return []*types.PullReqActivity{
					notifiedEntry(t, reRequestInitialStamp+10, reRequestHeadSHA),
					reRequestEntry(t, reRequestInitialStamp+20, &types.PullRequestActivityPayloadReviewerReRequest{
						Decision:    enum.PullReqReviewDecisionApproved,
						PrincipalID: reRequestReviewerID,
						SourceSHA:   reRequestHeadSHA,
					}),
				}
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			f := newReRequestFixture()
			reviewer := f.reviewer(enum.PullReqReviewDecisionChangeReq, reRequestOldSHA)

			var (
				gotPayload  types.PullReqActivityPayload
				gotMetadata *types.PullReqActivityMetadata
			)

			f.timeline(test.timeline(t)...)
			f.expectActivity(&gotPayload, &gotMetadata)

			outcome, err := f.svc.ReRequestReviewer(context.Background(), f.actor, f.pr, reviewer)
			require.NoError(t, err)
			require.Equal(t, ReRequestOutcomeNotified, outcome)
			f.activityStore.AssertExpectations(t)
		})
	}
}

// The guard is best effort: if the timeline can't be read, the reviewer is notified rather than left unnotified.
func TestReRequestReviewer_ChangeRequestIsNotifiedIfTheTimelineCannotBeRead(t *testing.T) {
	t.Parallel()

	f := newReRequestFixture()
	reviewer := f.reviewer(enum.PullReqReviewDecisionChangeReq, reRequestOldSHA)

	var (
		gotPayload  types.PullReqActivityPayload
		gotMetadata *types.PullReqActivityMetadata
	)

	f.activityStore.On("List", reRequestPRID, mock.Anything).
		Return(([]*types.PullReqActivity)(nil), errors.New("db down")).Once()
	f.expectActivity(&gotPayload, &gotMetadata)

	outcome, err := f.svc.ReRequestReviewer(context.Background(), f.actor, f.pr, reviewer)
	require.NoError(t, err)
	require.Equal(t, ReRequestOutcomeNotified, outcome)
}

func TestReRequestReviewer_ChangeRequestOnMergedPullRequestIsRejected(t *testing.T) {
	t.Parallel()

	f := newReRequestFixture()
	merged := int64(123)
	f.pr.Merged = &merged
	reviewer := f.reviewer(enum.PullReqReviewDecisionChangeReq, reRequestHeadSHA)

	outcome, err := f.svc.ReRequestReviewer(context.Background(), f.actor, f.pr, reviewer)
	require.Error(t, err)
	require.Contains(t, err.Error(), "merged pull request")
	require.Equal(t, ReRequestOutcomeNone, outcome)

	f.activityStore.AssertNotCalled(t, "List", mock.Anything, mock.Anything)
	f.assertNoActivity(t)
}

func TestReRequestReviewer_NothingResetWritesNoActivity(t *testing.T) {
	t.Parallel()

	// ResetDecision reports false for an already pending reviewer, and for the loser of a double click.
	f := newReRequestFixture()
	reviewer := f.reviewer(enum.PullReqReviewDecisionApproved, reRequestHeadSHA)
	before := *reviewer

	f.reviewerStore.On("ResetDecision", reRequestPRID, reRequestReviewerID).Return(false, nil).Once()

	outcome, err := f.svc.ReRequestReviewer(context.Background(), f.actor, f.pr, reviewer)
	require.NoError(t, err)
	require.Equal(t, ReRequestOutcomeNone, outcome)

	// Nothing was reset, so neither the row nor the timeline may claim otherwise.
	require.Equal(t, before, *reviewer)
	f.assertNoActivity(t)
	f.reviewerStore.AssertExpectations(t)
}

func TestReRequestReviewer_ResetErrorIsReturned(t *testing.T) {
	t.Parallel()

	f := newReRequestFixture()
	reviewer := f.reviewer(enum.PullReqReviewDecisionApproved, reRequestHeadSHA)
	before := *reviewer

	f.reviewerStore.On("ResetDecision", reRequestPRID, reRequestReviewerID).Return(false, errors.New("db down")).Once()

	outcome, err := f.svc.ReRequestReviewer(context.Background(), f.actor, f.pr, reviewer)
	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to reset reviewer decision")
	require.Equal(t, ReRequestOutcomeNone, outcome)

	require.Equal(t, before, *reviewer)
	f.assertNoActivity(t)
}

func TestReRequestReviewer_MergedPullRequestIsRejected(t *testing.T) {
	t.Parallel()

	f := newReRequestFixture()
	merged := int64(123)
	f.pr.Merged = &merged
	reviewer := f.reviewer(enum.PullReqReviewDecisionApproved, reRequestHeadSHA)

	outcome, err := f.svc.ReRequestReviewer(context.Background(), f.actor, f.pr, reviewer)
	require.Error(t, err)
	require.Contains(t, err.Error(), "merged pull request")
	require.Equal(t, ReRequestOutcomeNone, outcome)

	// The merged check comes first, so the store is never touched.
	f.reviewerStore.AssertNotCalled(t, "ResetDecision", mock.Anything, mock.Anything)
	require.Equal(t, enum.PullReqReviewDecisionApproved, reviewer.ReviewDecision)
}

func TestReRequestReviewer_ActivityFailureDoesNotUndoTheReset(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		setup func(f *reRequestFixture)
	}{
		{
			name: "activity sequence update fails",
			setup: func(f *reRequestFixture) {
				f.pullreqStore.On("UpdateActivitySeq", f.pr).Return((*types.PullReq)(nil), errors.New("seq failed")).Once()
			},
		},
		{
			name: "activity creation fails",
			setup: func(f *reRequestFixture) {
				f.pullreqStore.On("UpdateActivitySeq", f.pr).Return(f.updatedPR, nil).Once()
				f.activityStore.
					On("CreateWithPayload", f.updatedPR, reRequestActorID, mock.Anything, mock.Anything).
					Return((*types.PullReqActivity)(nil), errors.New("activity failed")).
					Once()
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			f := newReRequestFixture()
			reviewer := f.reviewer(enum.PullReqReviewDecisionApproved, reRequestHeadSHA)

			f.reviewerStore.On("ResetDecision", reRequestPRID, reRequestReviewerID).Return(true, nil).Once()
			test.setup(f)

			// The reviewer is already reset in the database, so the request still succeeds.
			outcome, err := f.svc.ReRequestReviewer(context.Background(), f.actor, f.pr, reviewer)
			require.NoError(t, err)
			require.Equal(t, ReRequestOutcomeReset, outcome)
			require.Equal(t, enum.PullReqReviewDecisionPending, reviewer.ReviewDecision)

			f.reviewerStore.AssertExpectations(t)
			f.pullreqStore.AssertExpectations(t)
		})
	}
}

// TestAddReviewer_ExistingSubmittedReviewIsNotReset makes sure the reset can only come from ReRequestReviewer.
// AddReviewer is also used by flows that must never reset a review, like applying a reviewer suggestion.
func TestAddReviewer_ExistingSubmittedReviewIsNotReset(t *testing.T) {
	t.Parallel()

	existing := &types.PullReqReviewer{
		PullReqID:      reRequestPRID,
		PrincipalID:    reRequestReviewerID,
		Type:           enum.PullReqReviewerTypeSelfAssigned,
		ReviewDecision: enum.PullReqReviewDecisionApproved,
		SHA:            reRequestOldSHA,
	}

	reviewerStore := &mockstore.PullReqReviewerStore{}
	suggestionStore := &mockstore.PullReqReviewerSuggestionStore{}
	activityStore := &mockstore.PullReqActivityStore{}

	reviewerStore.On("Find", reRequestPRID, reRequestReviewerID).Return(existing, nil).Once()
	suggestionStore.On("Delete", reRequestPRID, reRequestReviewerID).Return(nil).Once()

	svc := &Service{
		tx:                      &testTransactor{},
		reviewerStore:           reviewerStore,
		reviewerSuggestionStore: suggestionStore,
		activityStore:           activityStore,
	}

	reviewer, added, err := svc.AddReviewer(
		context.Background(),
		&types.Principal{ID: reRequestReviewerID},
		&types.RepositoryCore{ID: 1},
		&types.PullReq{ID: reRequestPRID, CreatedBy: 11},
		reRequestReviewerID,
	)
	require.NoError(t, err)
	require.False(t, added)
	require.Same(t, existing, reviewer)

	require.Equal(t, enum.PullReqReviewDecisionApproved, reviewer.ReviewDecision)
	require.Equal(t, reRequestOldSHA, reviewer.SHA)
	reviewerStore.AssertNotCalled(t, "ResetDecision", mock.Anything, mock.Anything)
	activityStore.AssertNotCalled(
		t, "CreateWithPayload", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
	)
}
