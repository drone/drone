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
	"fmt"
	"testing"
	"time"

	apiauth "github.com/harness/gitness/app/api/auth"
	"github.com/harness/gitness/app/auth"
	"github.com/harness/gitness/app/auth/authz"
	"github.com/harness/gitness/app/auth/authz/authztest"
	pullreqevents "github.com/harness/gitness/app/events/pullreq"
	pullreqsvc "github.com/harness/gitness/app/services/pullreq"
	"github.com/harness/gitness/events"
	mocksse "github.com/harness/gitness/mocks/sse"
	mockstore "github.com/harness/gitness/mocks/store"
	basestore "github.com/harness/gitness/store"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	reRequestRepoID       int64 = 1
	reRequestParentID     int64 = 10
	reRequestPRID         int64 = 55
	reRequestPRNum        int64 = 7
	reRequestAuthorID     int64 = 11
	reRequestReviewerID   int64 = 100
	reRequestMaintainerID int64 = 200
	reRequestSentinelID   int64 = -1
)

func reRequestSession(principalID int64) *auth.Session {
	return &auth.Session{Principal: types.Principal{
		ID:   principalID,
		UID:  fmt.Sprintf("u-%d", principalID),
		Type: enum.PrincipalTypeUser,
	}}
}

// permissionDenyAuthorizer grants every permission check except the listed permissions, for every principal.
type permissionDenyAuthorizer struct {
	denied map[enum.Permission]struct{}
}

func denyPermissions(permissions ...enum.Permission) permissionDenyAuthorizer {
	denied := make(map[enum.Permission]struct{}, len(permissions))
	for _, permission := range permissions {
		denied[permission] = struct{}{}
	}

	return permissionDenyAuthorizer{denied: denied}
}

func (a permissionDenyAuthorizer) allowed(permission enum.Permission) bool {
	_, denied := a.denied[permission]
	return !denied
}

func (a permissionDenyAuthorizer) Check(
	_ context.Context, _ *auth.Session, _ *types.Scope, _ *types.Resource, permission enum.Permission,
) (bool, error) {
	return a.allowed(permission), nil
}

func (a permissionDenyAuthorizer) CheckAll(
	_ context.Context, _ *auth.Session, permissionChecks ...types.PermissionCheck,
) (bool, error) {
	for _, check := range permissionChecks {
		if !a.allowed(check.Permission) {
			return false, nil
		}
	}

	return true, nil
}

func (a permissionDenyAuthorizer) CheckMany(
	_ context.Context, _ *auth.Session, permissionChecks ...types.PermissionCheck,
) ([]bool, error) {
	results := make([]bool, len(permissionChecks))
	for i, check := range permissionChecks {
		results[i] = a.allowed(check.Permission)
	}

	return results, nil
}

// reviewerAddedRecorder captures the reviewer added events reported by ReviewerAdd.
type reviewerAddedRecorder struct {
	ready  chan struct{}
	events chan *pullreqevents.ReviewerAddedPayload
}

// newReviewerAddedRecorder returns a reporter backed by an in-memory event system and a recorder subscribed
// to the reviewer added event.
//
// The in-memory broker drops messages for streams that have no subscribed group yet, and subscriptions happen
// asynchronously after Launch, so the stream is probed with a sentinel event until it is confirmed live.
func newReviewerAddedRecorder(t *testing.T) (*pullreqevents.Reporter, *reviewerAddedRecorder) {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	system, err := events.ProvideSystem(events.Config{
		Mode:            events.ModeInMemory,
		MaxStreamLength: 100,
	}, nil, events.NewNoopCollector())
	require.NoError(t, err)

	readerFactory, err := pullreqevents.NewReaderFactory(system)
	require.NoError(t, err)

	rec := &reviewerAddedRecorder{
		ready:  make(chan struct{}, 100),
		events: make(chan *pullreqevents.ReviewerAddedPayload, 10),
	}

	_, err = readerFactory.Launch(ctx, "test-group", "test-reader", func(r *pullreqevents.Reader) error {
		return r.RegisterReviewerAdded(
			func(_ context.Context, e *events.Event[*pullreqevents.ReviewerAddedPayload]) error {
				if e.Payload.PullReqID == reRequestSentinelID {
					rec.ready <- struct{}{}
					return nil
				}
				rec.events <- e.Payload
				return nil
			})
	})
	require.NoError(t, err)

	reporter, err := pullreqevents.NewReporter(system)
	require.NoError(t, err)

	rec.waitReady(t, func() {
		reporter.ReviewerAdded(ctx, &pullreqevents.ReviewerAddedPayload{
			Base: pullreqevents.Base{PullReqID: reRequestSentinelID},
		})
	})

	return reporter, rec
}

func (rec *reviewerAddedRecorder) waitReady(t *testing.T, send func()) {
	t.Helper()

	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.After(5 * time.Second)

	send()
	for {
		select {
		case <-rec.ready:
			// Drain probes that were already in flight.
			time.Sleep(50 * time.Millisecond)
			for len(rec.ready) > 0 {
				<-rec.ready
			}
			return
		case <-ticker.C:
			send()
		case <-timeout:
			t.Fatal("timed out waiting for event reader to subscribe")
		}
	}
}

func (rec *reviewerAddedRecorder) expectEvent(t *testing.T) *pullreqevents.ReviewerAddedPayload {
	t.Helper()

	select {
	case payload := <-rec.events:
		return payload
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for reviewer added event")
		return nil
	}
}

// expectNoEvent asserts that no event arrives within a short window.
func (rec *reviewerAddedRecorder) expectNoEvent(t *testing.T) {
	t.Helper()

	select {
	case payload := <-rec.events:
		t.Fatalf("unexpected reviewer added event: %+v", payload)
	case <-time.After(200 * time.Millisecond):
	}
}

type reRequestFixture struct {
	ctrl          *Controller
	pr            *types.PullReq
	pullreqStore  *mockstore.PullReqStore
	reviewerStore *mockstore.PullReqReviewerStore
	activityStore *mockstore.PullReqActivityStore
	suggestions   *mockstore.PullReqReviewerSuggestionStore
	sse           *mocksse.Streamer
	recorder      *reviewerAddedRecorder
}

func newReRequestFixture(t *testing.T, authorizer authz.Authorizer) *reRequestFixture {
	t.Helper()

	repo := &types.RepositoryCore{
		ID:       reRequestRepoID,
		ParentID: reRequestParentID,
		Path:     "space/repo",
		State:    enum.RepoStateActive,
	}
	pr := &types.PullReq{
		ID:        reRequestPRID,
		Number:    reRequestPRNum,
		State:     enum.PullReqStateOpen,
		CreatedBy: reRequestAuthorID,
		SourceSHA: "head-sha",
	}

	reporter, recorder := newReviewerAddedRecorder(t)

	f := &reRequestFixture{
		pr:            pr,
		pullreqStore:  &mockstore.PullReqStore{},
		reviewerStore: &mockstore.PullReqReviewerStore{},
		activityStore: &mockstore.PullReqActivityStore{},
		suggestions:   &mockstore.PullReqReviewerSuggestionStore{},
		sse:           &mocksse.Streamer{},
		recorder:      recorder,
	}

	// Every test records the live updates it got, and asserts on the ones it expects.
	f.sse.On("Publish", mock.Anything, mock.Anything, mock.Anything).Maybe()

	f.pullreqStore.On("FindByNumber", reRequestRepoID, reRequestPRNum).Return(pr, nil).Once()

	userGroupReviewerStore := &mockstore.UserGroupReviewerStore{}
	principals := principalStoreStub{principals: map[int64]*types.Principal{
		reRequestAuthorID:     {ID: reRequestAuthorID, UID: "author", Type: enum.PrincipalTypeUser},
		reRequestReviewerID:   {ID: reRequestReviewerID, UID: "reviewer", Type: enum.PrincipalTypeUser},
		reRequestMaintainerID: {ID: reRequestMaintainerID, UID: "maintainer", Type: enum.PrincipalTypeUser},
	}}

	f.ctrl = &Controller{
		repoFinder:    testRepoFinder(repo),
		authorizer:    authorizer,
		pullreqStore:  f.pullreqStore,
		reviewerStore: f.reviewerStore,
		activityStore: f.activityStore,
		eventReporter: reporter,
		sseStreamer:   f.sse,
		pullreqService: pullreqsvc.NewWithReviewerAddStores(
			&passthroughTx{}, authorizer, principals,
			f.pullreqStore, f.activityStore, f.reviewerStore, f.suggestions, userGroupReviewerStore,
		),
	}

	return f
}

func (f *reRequestFixture) reviewer(decision enum.PullReqReviewDecision) *types.PullReqReviewer {
	latestReviewID := int64(5)

	reviewer := &types.PullReqReviewer{
		PullReqID:      reRequestPRID,
		PrincipalID:    reRequestReviewerID,
		Type:           enum.PullReqReviewerTypeRequested,
		ReviewDecision: decision,
	}
	if decision != enum.PullReqReviewDecisionPending {
		reviewer.SHA = "reviewed-sha"
		reviewer.LatestReviewID = &latestReviewID
	}

	return reviewer
}

// existingReviewer registers the lookups ReviewerAdd makes for a reviewer who is already on the pull request:
// the permission pre-check in the controller, and then the one in AddReviewer, which also cleans up the suggestion.
func (f *reRequestFixture) existingReviewer(reviewer *types.PullReqReviewer) {
	f.reviewerStore.On("Find", reRequestPRID, reRequestReviewerID).Return(reviewer, nil).Twice()
	f.suggestions.On("Delete", reRequestPRID, reRequestReviewerID).Return(nil).Once()
}

// rejectedReviewer registers the only lookup that happens when the request is rejected by the permission check.
// Nothing else is registered, so any other store call fails the test.
func (f *reRequestFixture) rejectedReviewer(reviewer *types.PullReqReviewer) {
	f.reviewerStore.On("Find", reRequestPRID, reRequestReviewerID).Return(reviewer, nil).Once()
}

// expectReset registers a successful reset and the timeline entry that goes with it.
func (f *reRequestFixture) expectReset(actorID int64) {
	f.reviewerStore.On("ResetDecision", reRequestPRID, reRequestReviewerID).Return(true, nil).Once()
	f.pullreqStore.On("UpdateActivitySeq", f.pr).Return(f.pr, nil).Once()
	f.activityStore.
		On("CreateWithPayload", f.pr, actorID, mock.MatchedBy(isReReviewPayload), mock.Anything).
		Return(&types.PullReqActivity{}, nil).
		Once()
}

// expectNotified registers the timeline entry of a re-request that only notifies a change request reviewer, and the
// lookup of the earlier entries the guard against repeated mails reads.
func (f *reRequestFixture) expectNotified(actorID int64) {
	f.activityStore.On("List", reRequestPRID, mock.Anything).Return([]*types.PullReqActivity(nil), nil).Once()
	f.pullreqStore.On("UpdateActivitySeq", f.pr).Return(f.pr, nil).Once()
	f.activityStore.
		On("CreateWithPayload", f.pr, actorID, mock.MatchedBy(isReReviewPayload), mock.Anything).
		Return(&types.PullReqActivity{}, nil).
		Once()
}

func isReReviewPayload(payload types.PullReqActivityPayload) bool {
	_, ok := payload.(*types.PullRequestActivityPayloadReviewerReRequest)
	return ok
}

func (f *reRequestFixture) reviewerAdd(session *auth.Session) (*types.PullReqReviewer, error) {
	return f.ctrl.ReviewerAdd(
		context.Background(), session, "1", reRequestPRNum, &ReviewerAddInput{ReviewerID: reRequestReviewerID},
	)
}

func (f *reRequestFixture) assertNotReset(t *testing.T) {
	t.Helper()

	f.reviewerStore.AssertNotCalled(t, "ResetDecision", mock.Anything, mock.Anything)
	f.activityStore.AssertNotCalled(
		t, "CreateWithPayload", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
	)
	f.sse.AssertNotCalled(t, "Publish", mock.Anything, enum.SSETypePullReqUpdated, mock.Anything)
	f.recorder.expectNoEvent(t)
}

// assertNothingWritten asserts that a rejected request left every store untouched, including the cleanup of the
// reviewer suggestion that AddReviewer does as a side effect.
func (f *reRequestFixture) assertNothingWritten(t *testing.T) {
	t.Helper()

	f.assertNotReset(t)
	f.suggestions.AssertNotCalled(t, "Delete", mock.Anything, mock.Anything)
	f.reviewerStore.AssertNotCalled(t, "Create", mock.Anything)
	f.pullreqStore.AssertNotCalled(t, "FindWithLock", mock.Anything)
	f.pullreqStore.AssertNotCalled(t, "UpdateActivitySeq", mock.Anything)
}

func TestReviewerAdd_ReRequestResetsSubmittedReview(t *testing.T) {
	t.Parallel()

	decisions := []enum.PullReqReviewDecision{
		enum.PullReqReviewDecisionApproved,
		enum.PullReqReviewDecisionReviewed,
	}

	for _, decision := range decisions {
		t.Run(string(decision), func(t *testing.T) {
			t.Parallel()

			f := newReRequestFixture(t, authztest.AllowAuthorizer{})
			f.existingReviewer(f.reviewer(decision))
			f.expectReset(reRequestMaintainerID)

			got, err := f.reviewerAdd(reRequestSession(reRequestMaintainerID))
			require.NoError(t, err)

			// The response is the reviewer as it is now: waiting for a new review.
			require.Equal(t, enum.PullReqReviewDecisionPending, got.ReviewDecision)
			require.Empty(t, got.SHA)
			require.Nil(t, got.LatestReviewID)

			// The re-request is reported as an event, so the emails go out.
			event := f.recorder.expectEvent(t)
			require.True(t, event.IsReReview)
			require.Equal(t, reRequestReviewerID, event.ReviewerID)
			require.Equal(t, reRequestMaintainerID, event.PrincipalID)
			require.Equal(t, reRequestPRID, event.PullReqID)

			// Open tabs reload the pull request, because the merge requirements changed.
			f.sse.AssertCalled(t, "Publish", reRequestParentID, enum.SSETypePullReqUpdated, f.pr)
			f.sse.AssertNotCalled(t, "Publish", mock.Anything, enum.SSETypePullReqReviewerAdded, mock.Anything)

			f.reviewerStore.AssertExpectations(t)
			f.activityStore.AssertExpectations(t)
		})
	}
}

func TestReviewerAdd_ReRequestNeedsEditForSomeoneElse(t *testing.T) {
	t.Parallel()

	decisions := []enum.PullReqReviewDecision{
		enum.PullReqReviewDecisionApproved,
		enum.PullReqReviewDecisionChangeReq,
		enum.PullReqReviewDecisionReviewed,
	}

	for _, decision := range decisions {
		t.Run(string(decision), func(t *testing.T) {
			t.Parallel()

			f := newReRequestFixture(t, denyPermissions(enum.PermissionRepoEdit))
			f.rejectedReviewer(f.reviewer(decision))

			// The maintainer is not the reviewer, and only has the permission to review.
			_, err := f.reviewerAdd(reRequestSession(reRequestMaintainerID))
			require.ErrorIs(t, err, apiauth.ErrForbidden)

			// A rejected request writes nothing. In particular it must not consume the reviewer suggestion.
			f.assertNothingWritten(t)
			f.reviewerStore.AssertExpectations(t)
		})
	}
}

func TestReviewerAdd_ReRequestByAuthorNeedsOnlyReview(t *testing.T) {
	t.Parallel()

	f := newReRequestFixture(t, denyPermissions(enum.PermissionRepoEdit))
	f.existingReviewer(f.reviewer(enum.PullReqReviewDecisionApproved))
	f.expectReset(reRequestAuthorID)

	got, err := f.reviewerAdd(reRequestSession(reRequestAuthorID))
	require.NoError(t, err)
	require.Equal(t, enum.PullReqReviewDecisionPending, got.ReviewDecision)

	event := f.recorder.expectEvent(t)
	require.True(t, event.IsReReview)
	require.Equal(t, reRequestAuthorID, event.PrincipalID)

	f.sse.AssertCalled(t, "Publish", reRequestParentID, enum.SSETypePullReqUpdated, f.pr)
	f.reviewerStore.AssertExpectations(t)
}

// The author's lower permission is safe because a change request is never cleared: the author can only notify.
func TestReviewerAdd_ReRequestOfChangeRequestByAuthorNeedsOnlyReview(t *testing.T) {
	t.Parallel()

	f := newReRequestFixture(t, denyPermissions(enum.PermissionRepoEdit))
	changeReq := f.reviewer(enum.PullReqReviewDecisionChangeReq)
	f.existingReviewer(changeReq)
	f.expectNotified(reRequestAuthorID)

	got, err := f.reviewerAdd(reRequestSession(reRequestAuthorID))
	require.NoError(t, err)

	// The change request is exactly as it was, so it keeps blocking the merge.
	require.Same(t, changeReq, got)
	require.Equal(t, enum.PullReqReviewDecisionChangeReq, got.ReviewDecision)
	require.Equal(t, "reviewed-sha", got.SHA)
	require.NotNil(t, got.LatestReviewID)
	f.reviewerStore.AssertNotCalled(t, "ResetDecision", mock.Anything, mock.Anything)

	// The reviewer is still mailed, and the timeline and open tabs are updated.
	event := f.recorder.expectEvent(t)
	require.True(t, event.IsReReview)
	require.Equal(t, reRequestReviewerID, event.ReviewerID)
	require.Equal(t, reRequestAuthorID, event.PrincipalID)

	f.sse.AssertCalled(t, "Publish", reRequestParentID, enum.SSETypePullReqUpdated, f.pr)
	f.activityStore.AssertExpectations(t)
}

// A repeated click on a change request that was already notified for this commit sends nothing.
func TestReviewerAdd_ReRequestOfChangeRequestAlreadyNotifiedIsSkipped(t *testing.T) {
	t.Parallel()

	f := newReRequestFixture(t, authztest.AllowAuthorizer{})
	changeReq := f.reviewer(enum.PullReqReviewDecisionChangeReq)
	f.existingReviewer(changeReq)

	notified := &types.PullReqActivity{Type: enum.PullReqActivityTypeReviewerReRequest, Created: 100}
	require.NoError(t, notified.SetPayload(&types.PullRequestActivityPayloadReviewerReRequest{
		CommitSHA:   "reviewed-sha",
		Decision:    enum.PullReqReviewDecisionChangeReq,
		PrincipalID: reRequestReviewerID,
		SourceSHA:   f.pr.SourceSHA,
	}))
	f.activityStore.On("List", reRequestPRID, mock.Anything).Return([]*types.PullReqActivity{notified}, nil).Once()

	// The request finds nothing to do, and returns the reviewer as it is stored.
	f.reviewerStore.On("Find", reRequestPRID, reRequestReviewerID).Return(changeReq, nil).Once()

	got, err := f.reviewerAdd(reRequestSession(reRequestMaintainerID))
	require.NoError(t, err)
	require.Same(t, changeReq, got)

	f.assertNotReset(t)
	f.reviewerStore.AssertExpectations(t)
}

func TestReviewerAdd_ReRequestByReviewerThemselvesNeedsOnlyReview(t *testing.T) {
	t.Parallel()

	f := newReRequestFixture(t, denyPermissions(enum.PermissionRepoEdit))
	f.existingReviewer(f.reviewer(enum.PullReqReviewDecisionApproved))
	f.expectReset(reRequestReviewerID)

	got, err := f.reviewerAdd(reRequestSession(reRequestReviewerID))
	require.NoError(t, err)
	require.Equal(t, enum.PullReqReviewDecisionPending, got.ReviewDecision)

	// The reviewer is the actor, so the notification service leaves them out of the recipients.
	event := f.recorder.expectEvent(t)
	require.True(t, event.IsReReview)
	require.Equal(t, reRequestReviewerID, event.ReviewerID)
	require.Equal(t, reRequestReviewerID, event.PrincipalID)

	f.sse.AssertCalled(t, "Publish", reRequestParentID, enum.SSETypePullReqUpdated, f.pr)
	f.reviewerStore.AssertExpectations(t)
}

func TestReviewerAdd_PendingReviewerIsReturnedAsIs(t *testing.T) {
	t.Parallel()

	f := newReRequestFixture(t, authztest.AllowAuthorizer{})
	pending := f.reviewer(enum.PullReqReviewDecisionPending)
	f.existingReviewer(pending)

	got, err := f.reviewerAdd(reRequestSession(reRequestAuthorID))
	require.NoError(t, err)
	require.Same(t, pending, got)

	// Asking again for a review that was already asked for does nothing.
	f.assertNotReset(t)
	f.sse.AssertNotCalled(t, "Publish", mock.Anything, enum.SSETypePullReqReviewerAdded, mock.Anything)
}

func TestReviewerAdd_ReRequestLosingTheRaceReportsNothing(t *testing.T) {
	t.Parallel()

	f := newReRequestFixture(t, authztest.AllowAuthorizer{})
	f.existingReviewer(f.reviewer(enum.PullReqReviewDecisionApproved))

	// Another request reset the reviewer between the lookup and the reset.
	f.reviewerStore.On("ResetDecision", reRequestPRID, reRequestReviewerID).Return(false, nil).Once()
	current := f.reviewer(enum.PullReqReviewDecisionPending)
	f.reviewerStore.On("Find", reRequestPRID, reRequestReviewerID).Return(current, nil).Once()

	got, err := f.reviewerAdd(reRequestSession(reRequestAuthorID))
	require.NoError(t, err)

	// The response is what is stored now, but no second timeline entry, email or live update is produced.
	require.Same(t, current, got)
	f.activityStore.AssertNotCalled(
		t, "CreateWithPayload", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
	)
	f.sse.AssertNotCalled(t, "Publish", mock.Anything, enum.SSETypePullReqUpdated, mock.Anything)
	f.recorder.expectNoEvent(t)
	f.reviewerStore.AssertExpectations(t)
}

func TestReviewerAdd_NewReviewerIsAddedNotReset(t *testing.T) {
	t.Parallel()

	f := newReRequestFixture(t, authztest.AllowAuthorizer{})

	f.reviewerStore.On("Find", reRequestPRID, reRequestReviewerID).
		Return((*types.PullReqReviewer)(nil), basestore.ErrResourceNotFound).Twice()

	// The reviewer limit check inside the transaction.
	f.pullreqStore.On("FindWithLock", reRequestPRID).Return(f.pr, nil).Once()
	f.reviewerStore.On("Count", reRequestPRID).Return(int64(0), nil).Once()
	f.reviewerStore.On("Create", mock.AnythingOfType("*types.PullReqReviewer")).Return(nil).Once()
	f.suggestions.On("Delete", reRequestPRID, reRequestReviewerID).Return(nil).Once()

	userGroupReviewerStore := &mockstore.UserGroupReviewerStore{}
	userGroupReviewerStore.On("Count", reRequestPRID).Return(int64(0), nil).Once()
	f.ctrl.pullreqService = pullreqsvc.NewWithReviewerAddStores(
		&passthroughTx{}, authztest.AllowAuthorizer{},
		principalStoreStub{principals: map[int64]*types.Principal{
			reRequestReviewerID: {ID: reRequestReviewerID, UID: "reviewer", Type: enum.PrincipalTypeUser},
		}},
		f.pullreqStore, f.activityStore, f.reviewerStore, f.suggestions, userGroupReviewerStore,
	)

	// The timeline entry of a new reviewer is the existing reviewer-add one.
	f.pullreqStore.On("UpdateActivitySeq", f.pr).Return(f.pr, nil).Once()
	f.activityStore.
		On("CreateWithPayload", f.pr, reRequestAuthorID, mock.Anything, mock.Anything).
		Return(&types.PullReqActivity{}, nil).
		Once()

	got, err := f.reviewerAdd(reRequestSession(reRequestAuthorID))
	require.NoError(t, err)
	require.Equal(t, reRequestReviewerID, got.PrincipalID)

	// It is announced as an add, not as a re-request.
	event := f.recorder.expectEvent(t)
	require.False(t, event.IsReReview)
	require.Equal(t, reRequestReviewerID, event.ReviewerID)

	f.sse.AssertCalled(t, "Publish", reRequestParentID, enum.SSETypePullReqReviewerAdded, f.pr)
	f.sse.AssertNotCalled(t, "Publish", mock.Anything, enum.SSETypePullReqUpdated, mock.Anything)
	f.reviewerStore.AssertNotCalled(t, "ResetDecision", mock.Anything, mock.Anything)
	f.reviewerStore.AssertExpectations(t)
	f.activityStore.AssertExpectations(t)
}

func TestReviewerAdd_MergedPullRequestIsNotReset(t *testing.T) {
	t.Parallel()

	f := newReRequestFixture(t, authztest.AllowAuthorizer{})
	merged := int64(123)
	f.pr.Merged = &merged
	f.reviewerStore.On("Find", reRequestPRID, reRequestReviewerID).
		Return((*types.PullReqReviewer)(nil), basestore.ErrResourceNotFound).Once()

	_, err := f.reviewerAdd(reRequestSession(reRequestMaintainerID))
	require.Error(t, err)
	require.Contains(t, err.Error(), "merged pull request")

	f.assertNotReset(t)
}
