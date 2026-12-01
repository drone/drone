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

package pullreq

import (
	"context"
	"errors"
	"testing"
	"time"

	mockgit "github.com/harness/gitness/mocks/git"
	mocksse "github.com/harness/gitness/mocks/sse"
	mockstore "github.com/harness/gitness/mocks/store"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"

	"github.com/stretchr/testify/mock"
)

type recordingReevaluator struct {
	err    error
	prs    []*types.PullReq
	repoID []int64
	ctxs   []context.Context
	order  *[]string
}

func (r *recordingReevaluator) Reevaluate(ctx context.Context, repo *types.RepositoryCore, pr *types.PullReq) error {
	r.prs = append(r.prs, pr)
	r.repoID = append(r.repoID, repo.ID)
	r.ctxs = append(r.ctxs, ctx)
	if r.order != nil {
		*r.order = append(*r.order, "reevaluate")
	}
	return r.err
}

func newCodeOwnerBranchUpdateMocks() *branchUpdateMocks {
	return &branchUpdateMocks{
		pullreqStore:   &mockstore.PullReqStore{},
		activityStore:  &mockstore.PullReqActivityStore{},
		autoMergeStore: &mockstore.AutoMergeStore{},
		git:            &mockgit.Interface{},
		sse:            &mocksse.Streamer{},
	}
}

func expectHappyBranchUpdate(m *branchUpdateMocks, pr *types.PullReq) {
	expectGitAndListCalls(m, pr)
	expectUpdateOptLock(m, pr, nil)
	m.activityStore.On("CreateWithPayload",
		mock.AnythingOfType("*types.PullReq"), int64(7),
		mock.AnythingOfType("*types.PullRequestActivityPayloadBranchUpdate"),
		(*types.PullReqActivityMetadata)(nil),
	).Return((*types.PullReqActivity)(nil), nil).Once()
	m.sse.On("Publish", int64(10), enum.SSETypePullReqUpdated, mock.Anything).Once()
}

func TestUpdatePullReqOnBranchUpdate_ReevaluatesCodeOwnersWithTheUpdatedPR(t *testing.T) {
	t.Parallel()

	m := newCodeOwnerBranchUpdateMocks()
	pr := makeBranchUpdatePR(enum.PullReqSubStateNone)
	expectHappyBranchUpdate(m, pr)

	reeval := &recordingReevaluator{}
	svc := newBranchUpdateService(t, m)
	svc.codeOwnerReevaluator = reeval

	if err := svc.updatePullReqOnBranchUpdate(context.Background(), makeBranchUpdatedEvent()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(reeval.prs) != 1 {
		t.Fatalf("reevaluated %d times, want once", len(reeval.prs))
	}
	if reeval.prs[0].SourceSHA != branchUpdateNewSHA {
		t.Errorf("reevaluated with SourceSHA %q, want the pushed %q", reeval.prs[0].SourceSHA, branchUpdateNewSHA)
	}
	if reeval.repoID[0] != 1 {
		t.Errorf("reevaluated against repo %d, want the target repo 1", reeval.repoID[0])
	}
	m.assertExpectations(t)
}

func TestUpdatePullReqOnBranchUpdate_ReevaluationFailureDoesNotFailTheEvent(t *testing.T) {
	t.Parallel()

	m := newCodeOwnerBranchUpdateMocks()
	pr := makeBranchUpdatePR(enum.PullReqSubStateNone)
	expectHappyBranchUpdate(m, pr)

	reeval := &recordingReevaluator{err: errors.New("agent down")}
	svc := newBranchUpdateService(t, m)
	svc.codeOwnerReevaluator = reeval

	// An error would make the event stream redeliver the push and repeat every other step of the handler.
	if err := svc.updatePullReqOnBranchUpdate(context.Background(), makeBranchUpdatedEvent()); err != nil {
		t.Fatalf("handler must swallow reevaluation errors, got: %v", err)
	}
	if len(reeval.prs) != 1 {
		t.Fatalf("reevaluated %d times, want once", len(reeval.prs))
	}
	m.assertExpectations(t)
}

func TestUpdatePullReqOnBranchUpdate_NoReevaluationWhenThePRWasClosedConcurrently(t *testing.T) {
	t.Parallel()

	m := newCodeOwnerBranchUpdateMocks()
	pr := makeBranchUpdatePR(enum.PullReqSubStateNone)
	expectGitAndListCalls(m, pr)
	expectUpdateOptLock(m, pr, ErrPullReqNotOpen)

	reeval := &recordingReevaluator{}
	svc := newBranchUpdateService(t, m)
	svc.codeOwnerReevaluator = reeval

	if err := svc.updatePullReqOnBranchUpdate(context.Background(), makeBranchUpdatedEvent()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(reeval.prs) != 0 {
		t.Errorf("reevaluated a closed pull request %d times", len(reeval.prs))
	}
}

func TestUpdatePullReqOnBranchUpdate_WithoutReevaluatorBehavesAsBefore(t *testing.T) {
	t.Parallel()

	m := newCodeOwnerBranchUpdateMocks()
	pr := makeBranchUpdatePR(enum.PullReqSubStateNone)
	expectHappyBranchUpdate(m, pr)

	svc := newBranchUpdateService(t, m) // codeOwnerReevaluator stays nil

	if err := svc.updatePullReqOnBranchUpdate(context.Background(), makeBranchUpdatedEvent()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	m.assertExpectations(t)
}

// The push has to reach the UI even when the re-evaluation is slow or fails.
func TestUpdatePullReqOnBranchUpdate_PublishesTheUpdateBeforeReevaluating(t *testing.T) {
	t.Parallel()

	m := newCodeOwnerBranchUpdateMocks()
	pr := makeBranchUpdatePR(enum.PullReqSubStateNone)
	expectGitAndListCalls(m, pr)
	expectUpdateOptLock(m, pr, nil)
	m.activityStore.On("CreateWithPayload",
		mock.AnythingOfType("*types.PullReq"), int64(7),
		mock.AnythingOfType("*types.PullRequestActivityPayloadBranchUpdate"),
		(*types.PullReqActivityMetadata)(nil),
	).Return((*types.PullReqActivity)(nil), nil).Once()

	var order []string
	m.sse.On("Publish", int64(10), enum.SSETypePullReqUpdated, mock.Anything).
		Run(func(mock.Arguments) { order = append(order, "publish") }).Once()

	reeval := &recordingReevaluator{order: &order}
	svc := newBranchUpdateService(t, m)
	svc.codeOwnerReevaluator = reeval

	if err := svc.updatePullReqOnBranchUpdate(context.Background(), makeBranchUpdatedEvent()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := []string{"publish", "reevaluate"}; len(order) != 2 || order[0] != want[0] || order[1] != want[1] {
		t.Errorf("order was %v, want %v", order, want)
	}
	m.assertExpectations(t)
}

// The git event handler is re-claimed once it goes idle for longer than its idle timeout, so the
// re-evaluation of all pull requests of one push shares a budget well below it.
func TestUpdatePullReqOnBranchUpdate_BoundsReevaluationWellBelowTheIdleTimeout(t *testing.T) {
	t.Parallel()

	m := newCodeOwnerBranchUpdateMocks()
	pr := makeBranchUpdatePR(enum.PullReqSubStateNone)
	expectHappyBranchUpdate(m, pr)

	reeval := &recordingReevaluator{}
	svc := newBranchUpdateService(t, m)
	svc.codeOwnerReevaluator = reeval

	start := time.Now()
	if err := svc.updatePullReqOnBranchUpdate(context.Background(), makeBranchUpdatedEvent()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(reeval.ctxs) != 1 {
		t.Fatalf("reevaluated %d times, want once", len(reeval.ctxs))
	}
	deadline, ok := reeval.ctxs[0].Deadline()
	if !ok {
		t.Fatal("re-evaluation ran without a deadline")
	}
	if budget := deadline.Sub(start); budget > gitEventIdleTimeout {
		t.Errorf("re-evaluation budget is %s, want at most the %s idle timeout", budget, gitEventIdleTimeout)
	}
}
