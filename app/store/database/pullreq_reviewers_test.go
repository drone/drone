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

package database_test

import (
	"context"
	"sync"
	"testing"

	"github.com/harness/gitness/app/store/database"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"

	"github.com/jmoiron/sqlx"
)

const (
	// reviewerTestInitialTime is the created and updated time of every fixture row, so tests can
	// tell whether a store call touched the row.
	reviewerTestInitialTime int64 = 1000

	reviewerTestPRID      int64 = 100
	reviewerTestOtherPRID int64 = 101
)

type reviewerTestEnv struct {
	db        *sqlx.DB
	reviewers *database.PullReqReviewerStore
	reviews   *database.PullReqReviewStore
}

// reviewerRow holds the stored column values of a pullreq_reviewers row, read with raw SQL so the
// tests see exactly what's in the database and not what the store maps.
type reviewerRow struct {
	Decision           string
	SHA                string
	LatestReviewID     int64 // 0 when NULL
	LatestReviewIDNull bool
	Created            int64
	Updated            int64
	Type               string
}

func setupReviewerTest(t *testing.T) (context.Context, *reviewerTestEnv, func()) {
	t.Helper()

	db, teardown := setupDB(t)
	principalStore, spaceStore, spacePathStore, repoStore := setupStores(t, db)
	ctx := context.Background()

	createUser(ctx, t, principalStore)
	for _, id := range []int64{2, 3, 4} {
		insertPrincipalRaw(ctx, t, principalStore, id)
	}
	createSpace(ctx, t, spaceStore, spacePathStore, userID, 1, 0)
	createRepo(ctx, t, repoStore, 1, 1, 0)
	insertPullReqRaw(ctx, t, db, reviewerTestPRID, 1, nil)
	insertPullReqRaw(ctx, t, db, reviewerTestOtherPRID, 2, nil)

	env := &reviewerTestEnv{
		db:        db,
		reviewers: database.NewPullReqReviewerStore(db, principalInfoCacheStub{}),
		reviews:   database.NewPullReqReviewStore(db),
	}

	return ctx, env, teardown
}

// addReviewer inserts a reviewer row. A submitted decision also gets a matching history review that
// the reviewer row points to through latest_review_id, the way review submission does it.
func (e *reviewerTestEnv) addReviewer(
	ctx context.Context,
	t *testing.T,
	prID, principalID int64,
	decision enum.PullReqReviewDecision,
	sha string,
) {
	t.Helper()

	var latestReviewID *int64
	if decision != enum.PullReqReviewDecisionPending {
		review := &types.PullReqReview{
			CreatedBy: principalID,
			Created:   reviewerTestInitialTime,
			Updated:   reviewerTestInitialTime,
			PullReqID: prID,
			Decision:  decision,
			SHA:       sha,
		}
		if err := e.reviews.Create(ctx, review); err != nil {
			t.Fatalf("failed to create review: %v", err)
		}
		latestReviewID = &review.ID
	}

	reviewer := &types.PullReqReviewer{
		PullReqID:      prID,
		PrincipalID:    principalID,
		CreatedBy:      userID,
		Created:        reviewerTestInitialTime,
		Updated:        reviewerTestInitialTime,
		RepoID:         testPullReqRepoID,
		Type:           enum.PullReqReviewerTypeRequested,
		LatestReviewID: latestReviewID,
		ReviewDecision: decision,
		SHA:            sha,
	}
	if err := e.reviewers.Create(ctx, reviewer); err != nil {
		t.Fatalf("failed to create reviewer: %v", err)
	}
}

func (e *reviewerTestEnv) readReviewer(ctx context.Context, t *testing.T, prID, principalID int64) reviewerRow {
	t.Helper()

	const sqlQuery = `
	SELECT
		 pullreq_reviewer_review_decision
		,pullreq_reviewer_sha
		,COALESCE(pullreq_reviewer_latest_review_id, 0)
		,pullreq_reviewer_latest_review_id IS NULL
		,pullreq_reviewer_created
		,pullreq_reviewer_updated
		,pullreq_reviewer_type
	FROM pullreq_reviewers
	WHERE pullreq_reviewer_pullreq_id = ? AND pullreq_reviewer_principal_id = ?`

	var row reviewerRow
	if err := e.db.QueryRowContext(ctx, sqlQuery, prID, principalID).Scan(
		&row.Decision, &row.SHA, &row.LatestReviewID, &row.LatestReviewIDNull, &row.Created, &row.Updated, &row.Type,
	); err != nil {
		t.Fatalf("failed to read reviewer %d of pull request %d: %v", principalID, prID, err)
	}

	return row
}

func (e *reviewerTestEnv) countReviews(ctx context.Context, t *testing.T) int {
	t.Helper()

	var count int
	err := e.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pullreq_reviews WHERE pullreq_review_pullreq_id = ?`, reviewerTestPRID,
	).Scan(&count)
	if err != nil {
		t.Fatalf("failed to count reviews of pull request %d: %v", reviewerTestPRID, err)
	}

	return count
}

func TestPullReqReviewerStore_ResetDecision_ResetsApprovedAndReviewed(t *testing.T) {
	ctx, env, teardown := setupReviewerTest(t)
	defer teardown()

	decisions := []enum.PullReqReviewDecision{
		enum.PullReqReviewDecisionApproved,
		enum.PullReqReviewDecisionReviewed,
	}

	for i, decision := range decisions {
		principalID := int64(i + 2)

		t.Run(string(decision), func(t *testing.T) {
			env.addReviewer(ctx, t, reviewerTestPRID, principalID, decision, "reviewed-sha")
			historyBefore := env.countReviews(ctx, t)

			changed, err := env.reviewers.ResetDecision(ctx, reviewerTestPRID, principalID)
			if err != nil {
				t.Fatalf("ResetDecision: %v", err)
			}
			if !changed {
				t.Fatal("ResetDecision = false, want true for a submitted review")
			}

			row := env.readReviewer(ctx, t, reviewerTestPRID, principalID)
			if row.Decision != string(enum.PullReqReviewDecisionPending) {
				t.Errorf("decision = %q, want %q", row.Decision, enum.PullReqReviewDecisionPending)
			}
			if row.SHA != "" {
				t.Errorf("sha = %q, want empty", row.SHA)
			}
			if !row.LatestReviewIDNull {
				t.Errorf("latest_review_id = %d, want NULL", row.LatestReviewID)
			}
			if row.Updated <= reviewerTestInitialTime {
				t.Errorf("updated = %d, want it to move past %d", row.Updated, reviewerTestInitialTime)
			}

			// What identifies and describes the reviewer is left alone.
			if row.Created != reviewerTestInitialTime {
				t.Errorf("created = %d, want %d", row.Created, reviewerTestInitialTime)
			}
			if row.Type != string(enum.PullReqReviewerTypeRequested) {
				t.Errorf("type = %q, want %q", row.Type, enum.PullReqReviewerTypeRequested)
			}

			// The review history keeps the old review.
			if got := env.countReviews(ctx, t); got != historyBefore {
				t.Errorf("review history rows = %d, want %d", got, historyBefore)
			}
		})
	}
}

// A change request keeps blocking the merge, so the store never resets it, not even for a caller that loaded
// the reviewer as an approval before the reviewer requested changes.
func TestPullReqReviewerStore_ResetDecision_ChangeRequestIsNeverReset(t *testing.T) {
	ctx, env, teardown := setupReviewerTest(t)
	defer teardown()

	env.addReviewer(ctx, t, reviewerTestPRID, 2, enum.PullReqReviewDecisionChangeReq, "reviewed-sha")
	before := env.readReviewer(ctx, t, reviewerTestPRID, 2)
	historyBefore := env.countReviews(ctx, t)

	changed, err := env.reviewers.ResetDecision(ctx, reviewerTestPRID, 2)
	if err != nil {
		t.Fatalf("ResetDecision: %v", err)
	}
	if changed {
		t.Error("ResetDecision = true, want false for a change request")
	}

	// The decision, the commit and the link to the review that holds it are all still there.
	if after := env.readReviewer(ctx, t, reviewerTestPRID, 2); after != before {
		t.Errorf("row changed: before %+v, after %+v", before, after)
	}
	if got := env.countReviews(ctx, t); got != historyBefore {
		t.Errorf("review history rows = %d, want %d", got, historyBefore)
	}
}

func TestPullReqReviewerStore_ResetDecision_PendingReviewerIsNoOp(t *testing.T) {
	ctx, env, teardown := setupReviewerTest(t)
	defer teardown()

	env.addReviewer(ctx, t, reviewerTestPRID, 2, enum.PullReqReviewDecisionPending, "")
	before := env.readReviewer(ctx, t, reviewerTestPRID, 2)

	changed, err := env.reviewers.ResetDecision(ctx, reviewerTestPRID, 2)
	if err != nil {
		t.Fatalf("ResetDecision: %v", err)
	}
	if changed {
		t.Error("ResetDecision = true, want false for a pending reviewer")
	}

	if after := env.readReviewer(ctx, t, reviewerTestPRID, 2); after != before {
		t.Errorf("row changed: before %+v, after %+v", before, after)
	}
}

func TestPullReqReviewerStore_ResetDecision_MissingReviewer(t *testing.T) {
	ctx, env, teardown := setupReviewerTest(t)
	defer teardown()

	changed, err := env.reviewers.ResetDecision(ctx, reviewerTestPRID, 2)
	if err != nil {
		t.Fatalf("ResetDecision: %v", err)
	}
	if changed {
		t.Error("ResetDecision = true, want false when the reviewer doesn't exist")
	}
}

func TestPullReqReviewerStore_ResetDecision_SecondCallIsNoOp(t *testing.T) {
	ctx, env, teardown := setupReviewerTest(t)
	defer teardown()

	env.addReviewer(ctx, t, reviewerTestPRID, 2, enum.PullReqReviewDecisionApproved, "reviewed-sha")

	for call, want := range []bool{true, false, false} {
		changed, err := env.reviewers.ResetDecision(ctx, reviewerTestPRID, 2)
		if err != nil {
			t.Fatalf("call %d: ResetDecision: %v", call+1, err)
		}
		if changed != want {
			t.Errorf("call %d: ResetDecision = %v, want %v", call+1, changed, want)
		}
	}
}

func TestPullReqReviewerStore_ResetDecision_OnlyTouchesTargetRow(t *testing.T) {
	ctx, env, teardown := setupReviewerTest(t)
	defer teardown()

	// The reviewer to reset, another reviewer on the same pull request,
	// and the same reviewer on another pull request.
	env.addReviewer(ctx, t, reviewerTestPRID, 2, enum.PullReqReviewDecisionApproved, "sha-a")
	env.addReviewer(ctx, t, reviewerTestPRID, 3, enum.PullReqReviewDecisionApproved, "sha-b")
	env.addReviewer(ctx, t, reviewerTestOtherPRID, 2, enum.PullReqReviewDecisionChangeReq, "sha-c")

	otherReviewerBefore := env.readReviewer(ctx, t, reviewerTestPRID, 3)
	otherPRBefore := env.readReviewer(ctx, t, reviewerTestOtherPRID, 2)

	changed, err := env.reviewers.ResetDecision(ctx, reviewerTestPRID, 2)
	if err != nil {
		t.Fatalf("ResetDecision: %v", err)
	}
	if !changed {
		t.Fatal("ResetDecision = false, want true")
	}

	if got := env.readReviewer(ctx, t, reviewerTestPRID, 3); got != otherReviewerBefore {
		t.Errorf("other reviewer on the same pull request changed: before %+v, after %+v", otherReviewerBefore, got)
	}
	if got := env.readReviewer(ctx, t, reviewerTestOtherPRID, 2); got != otherPRBefore {
		t.Errorf("same reviewer on another pull request changed: before %+v, after %+v", otherPRBefore, got)
	}
}

// TestPullReqReviewerStore_ResetDecision_ConcurrentCallsHaveOneWinner checks that when many callers
// reset the same reviewer at once, exactly one is told the row changed. That caller is the only one
// that may write the timeline entry and send the email. The pool is limited to one connection so
// SQLite serializes the callers; in production the database's row lock gives the same guarantee.
func TestPullReqReviewerStore_ResetDecision_ConcurrentCallsHaveOneWinner(t *testing.T) {
	ctx, env, teardown := setupReviewerTest(t)
	defer teardown()

	env.db.SetMaxOpenConns(1)
	env.addReviewer(ctx, t, reviewerTestPRID, 2, enum.PullReqReviewDecisionApproved, "reviewed-sha")

	const callers = 8

	var (
		wg      sync.WaitGroup
		results [callers]bool
		errs    [callers]error
	)
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = env.reviewers.ResetDecision(ctx, reviewerTestPRID, 2)
		}()
	}
	wg.Wait()

	winners := 0
	for i := range callers {
		if errs[i] != nil {
			t.Fatalf("caller %d: ResetDecision: %v", i, errs[i])
		}
		if results[i] {
			winners++
		}
	}
	if winners != 1 {
		t.Errorf("callers told the row changed = %d, want exactly 1", winners)
	}
}
