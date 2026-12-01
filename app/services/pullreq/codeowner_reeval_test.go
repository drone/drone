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
	"fmt"
	"testing"

	"github.com/harness/gitness/app/services/codeowners"
	mockstore "github.com/harness/gitness/mocks/store"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	reevalPRID     = int64(99)
	reevalAuthorID = int64(1)
	reevalActorID  = int64(500)
	reevalSHA      = "2222222222222222222222222222222222222222"
)

var errReeval = errors.New("boom")

type fakeSettings struct {
	settings CodeOwnerRecommendationSettings
	err      error
	calls    int
}

func (f *fakeSettings) CodeOwnerSettings(
	context.Context, *types.RepositoryCore, *types.PullReq,
) (CodeOwnerRecommendationSettings, error) {
	f.calls++
	return f.settings, f.err
}

type fakeEvaluator struct {
	eval  *codeowners.Evaluation
	err   error
	calls int
	ctxs  []context.Context
}

func (f *fakeEvaluator) Evaluate(
	ctx context.Context, _ *types.RepositoryCore, _ *types.PullReq, _ []*types.PullReqReviewer,
) (*codeowners.Evaluation, error) {
	f.calls++
	f.ctxs = append(f.ctxs, ctx)
	return f.eval, f.err
}

type fakeAgent struct {
	verdicts   []CodeOwnerVerdict
	err        error
	candidates []CodeOwnerCandidate
}

func (f *fakeAgent) Classify(
	_ context.Context, _ *types.PullReq, candidates []CodeOwnerCandidate,
) ([]CodeOwnerVerdict, error) {
	f.candidates = candidates
	return f.verdicts, f.err
}

type fakeLimiter struct {
	allow bool
	err   error
	calls int
}

func (f *fakeLimiter) Allow(context.Context, int64) (bool, error) {
	f.calls++
	return f.allow, f.err
}

type fakeDebouncer struct {
	keys []string
	skip bool
}

func (f *fakeDebouncer) Do(ctx context.Context, key string, fn func(context.Context) error) error {
	f.keys = append(f.keys, key)
	if f.skip {
		return nil
	}
	return fn(ctx)
}

type fakePrincipals map[int64]*types.PrincipalInfo

func (f fakePrincipals) Map(_ context.Context, ids []int64) (map[int64]*types.PrincipalInfo, error) {
	out := make(map[int64]*types.PrincipalInfo, len(ids))
	for _, id := range ids {
		if p, ok := f[id]; ok {
			out[id] = p
		}
	}
	return out, nil
}

type reevalEnv struct {
	r            *CodeOwnerReevaluator
	settings     *fakeSettings
	evaluator    *fakeEvaluator
	suggestions  *mockstore.PullReqReviewerSuggestionStore
	pullreqStore *mockstore.PullReqStore
	activities   *mockstore.PullReqActivityStore
	repo         *types.RepositoryCore
	pr           *types.PullReq
	activity     *types.PullRequestActivityPayloadCodeOwnerRecommendations
}

func newReevalEnv(t *testing.T) *reevalEnv {
	t.Helper()

	e := &reevalEnv{
		settings: &fakeSettings{settings: CodeOwnerRecommendationSettings{
			Enabled: true, Mode: CodeOwnerModeStrict, ActorID: reevalActorID,
		}},
		evaluator:    &fakeEvaluator{eval: &codeowners.Evaluation{}},
		suggestions:  &mockstore.PullReqReviewerSuggestionStore{},
		pullreqStore: &mockstore.PullReqStore{},
		activities:   &mockstore.PullReqActivityStore{},
		repo:         &types.RepositoryCore{ID: 1},
		pr:           &types.PullReq{ID: reevalPRID, Number: 5, CreatedBy: reevalAuthorID, SourceSHA: reevalSHA},
	}
	e.r = &CodeOwnerReevaluator{
		settings:        e.settings,
		evaluator:       e.evaluator,
		suggestionStore: e.suggestions,
		pullreqStore:    e.pullreqStore,
		activityStore:   e.activities,
		principals: fakePrincipals{
			10: {ID: 10, UID: "alice"},
			11: {ID: 11, UID: "bob"},
			12: {ID: 12, UID: "carol"},
			13: {ID: 13, UID: "dave"},
		},
	}
	t.Cleanup(func() {
		e.suggestions.AssertExpectations(t)
		e.pullreqStore.AssertExpectations(t)
		e.activities.AssertExpectations(t)
	})
	return e
}

// expectExisting makes ListBySource return the given rows.
func (e *reevalEnv) expectExisting(rows ...*types.PullReqReviewerSuggestion) {
	e.suggestions.On("ListAll", reevalPRID).Return(rows, nil)
}

// expectNoForeignRow is a no-op, a single listing of the pull request tells about foreign rows.
func (e *reevalEnv) expectNoForeignRow(int64) {}

// expectWrites allows both ways of writing rows: create for new owners, upsert for the ones we maintain.
func (e *reevalEnv) expectWrites() {
	e.suggestions.On("CreateMany", mock.Anything).Return(nil).Maybe()
	e.suggestions.On("UpsertMany", mock.Anything).Return(nil).Maybe()
}

func (e *reevalEnv) expectActivity() {
	e.pullreqStore.On("UpdateActivitySeq", mock.Anything).Return(e.pr, nil)
	e.activities.On("CreateWithPayload", e.pr, reevalActorID, mock.Anything, (*types.PullReqActivityMetadata)(nil)).
		Run(func(args mock.Arguments) {
			e.activity, _ = args.Get(2).(*types.PullRequestActivityPayloadCodeOwnerRecommendations)
		}).
		Return(&types.PullReqActivity{}, nil)
}

func owner(id int64, uid string) types.PrincipalInfo { return types.PrincipalInfo{ID: id, UID: uid} }

func entryFor(pattern string, owners ...types.PrincipalInfo) codeowners.EvaluationEntry {
	e := codeowners.EvaluationEntry{Pattern: pattern}
	for _, o := range owners {
		e.UserEvaluations = append(e.UserEvaluations, codeowners.UserEvaluation{Owner: o})
	}
	return e
}

func existingRow(principalID int64) *types.PullReqReviewerSuggestion {
	return &types.PullReqReviewerSuggestion{
		PullReqID:   reevalPRID,
		PrincipalID: principalID,
		Kind:        enum.ReviewerSuggestionKindRequired,
		Source:      enum.ReviewerSuggestionSourceCodeOwners,
	}
}

// upsertedRows returns every row that was written, created or upserted.
func upsertedRows(t *testing.T, s *mockstore.PullReqReviewerSuggestionStore) []*types.PullReqReviewerSuggestion {
	t.Helper()
	var out []*types.PullReqReviewerSuggestion
	for _, c := range s.Calls {
		if c.Method == "UpsertMany" || c.Method == "CreateMany" {
			rows, _ := c.Arguments.Get(0).([]*types.PullReqReviewerSuggestion)
			out = append(out, rows...)
		}
	}
	return out
}

func TestReevaluate_DisabledDoesNothing(t *testing.T) {
	e := newReevalEnv(t)
	e.settings.settings.Enabled = false

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	assert.Zero(t, e.evaluator.calls)
	// No store expectations were registered, so any store access would panic the mock.
}

func TestReevaluate_StrictMarksNewOwnerRequiredAndRecordsOneActivity(t *testing.T) {
	e := newReevalEnv(t)
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		entryFor("package.json", owner(10, "alice"), owner(11, "bob")),
	}}
	e.expectExisting()
	e.expectNoForeignRow(10)
	e.expectNoForeignRow(11)
	e.expectWrites()
	e.expectActivity()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	rows := upsertedRows(t, e.suggestions)
	require.Len(t, rows, 2)
	for _, row := range rows {
		assert.Equal(t, reevalPRID, row.PullReqID)
		assert.Equal(t, reevalActorID, row.CreatedBy)
		assert.Equal(t, enum.ReviewerSuggestionKindRequired, row.Kind)
		assert.Equal(t, enum.ReviewerSuggestionSourceCodeOwners, row.Source)
		assert.Equal(t, reevalSHA, row.CommitSHA)
		assert.Equal(t, "touches `package.json`", row.Reason)
		assert.False(t, row.Stale)
		assert.Nil(t, row.UserGroupID)
	}

	require.NotNil(t, e.activity)
	assert.Equal(t, reevalSHA, e.activity.CommitSHA)
	require.Len(t, e.activity.Added, 2, "one activity per push covers every owner")
	assert.Empty(t, e.activity.Removed)
	e.activities.AssertNumberOfCalls(t, "CreateWithPayload", 1)
}

func TestReevaluate_RemovesOwnersThatNoLongerApply(t *testing.T) {
	e := newReevalEnv(t)
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		entryFor("package.json", owner(10, "alice")),
	}}
	e.expectExisting(
		existingRow(10),
		existingRow(11),
	)
	e.expectWrites()
	e.suggestions.On("DeleteMany", reevalPRID, []int64{11}).Return(nil)
	e.expectActivity()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	require.NotNil(t, e.activity)
	assert.Empty(t, e.activity.Added, "alice was already recommended")
	require.Len(t, e.activity.Removed, 1)
	assert.Equal(t, "bob", e.activity.Removed[0].Owner.UID)
}

func TestReevaluate_NoOwnersLeftRemovesAllPreviousOnes(t *testing.T) {
	e := newReevalEnv(t)
	e.expectExisting(existingRow(10))
	e.suggestions.On("DeleteMany", reevalPRID, []int64{10}).Return(nil)
	e.expectActivity()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	require.Len(t, e.activity.Removed, 1)
	assert.Empty(t, upsertedRows(t, e.suggestions))
}

func TestReevaluate_UnchangedOwnersRefreshRowsButWriteNoActivity(t *testing.T) {
	e := newReevalEnv(t)
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		entryFor("package.json", owner(10, "alice")),
	}}
	stale := existingRow(10)
	stale.Stale = true
	e.expectExisting(stale)
	e.expectWrites()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	rows := upsertedRows(t, e.suggestions)
	require.Len(t, rows, 1)
	assert.False(t, rows[0].Stale, "a successful run clears the stale flag")
	e.activities.AssertNotCalled(t, "CreateWithPayload")
}

func TestReevaluate_NeverTouchesSuggestionsFromOtherSources(t *testing.T) {
	e := newReevalEnv(t)
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		entryFor("package.json", owner(10, "alice"), owner(11, "bob")),
	}}
	// Alice was suggested manually, so her row is kept as it is and she is not reported as new.
	e.expectExisting(&types.PullReqReviewerSuggestion{
		PullReqID: reevalPRID, PrincipalID: 10, Kind: enum.ReviewerSuggestionKindOptional,
	})
	e.expectWrites()
	e.expectActivity()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	rows := upsertedRows(t, e.suggestions)
	require.Len(t, rows, 1)
	assert.Equal(t, int64(11), rows[0].PrincipalID)
	require.Len(t, e.activity.Added, 1)
	assert.Equal(t, "bob", e.activity.Added[0].Owner.UID)
}

func TestReevaluate_PullRequestAuthorIsNeverRecommended(t *testing.T) {
	e := newReevalEnv(t)
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		{
			Pattern: "src/",
			UserGroupEvaluations: []codeowners.UserGroupEvaluation{{
				ID: 7, Identifier: "sec",
				Members: []types.PrincipalInfo{{ID: reevalAuthorID, UID: "author"}, {ID: 11, UID: "bob"}},
			}},
		},
	}}
	e.expectExisting()
	e.expectNoForeignRow(11)
	e.expectWrites()
	e.expectActivity()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	rows := upsertedRows(t, e.suggestions)
	require.Len(t, rows, 1)
	assert.Equal(t, int64(11), rows[0].PrincipalID)
	require.NotNil(t, rows[0].UserGroupID)
	assert.Equal(t, int64(7), *rows[0].UserGroupID)
	assert.Equal(t, "sec", e.activity.Added[0].UserGroup)
}

func TestReevaluate_OwnerMatchedTwiceIsRecommendedOnce(t *testing.T) {
	e := newReevalEnv(t)
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		entryFor("a.go", owner(10, "alice")),
		{
			Pattern:         "b.go",
			UserEvaluations: []codeowners.UserEvaluation{{Owner: owner(10, "alice")}},
			UserGroupEvaluations: []codeowners.UserGroupEvaluation{{
				ID: 7, Identifier: "sec", Members: []types.PrincipalInfo{{ID: 10, UID: "alice"}},
			}},
		},
	}}
	e.expectExisting()
	e.expectNoForeignRow(10)
	e.expectWrites()
	e.expectActivity()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	rows := upsertedRows(t, e.suggestions)
	require.Len(t, rows, 1)
	assert.Equal(t, "touches `a.go`", rows[0].Reason, "the first matching entry names the reason")
	assert.Nil(t, rows[0].UserGroupID, "a direct owner wins over the same person reached through a group")
	assert.Len(t, e.activity.Added, 1)
}

func TestReevaluate_FailureKeepsPreviousRowsAndMarksThemStale(t *testing.T) {
	tests := []struct {
		name  string
		setup func(e *reevalEnv)
	}{
		{"settings", func(e *reevalEnv) { e.settings.err = errReeval }},
		{"evaluator", func(e *reevalEnv) { e.evaluator.err = errReeval }},
		{"limiter error", func(e *reevalEnv) { e.r.limiter = &fakeLimiter{err: errReeval} }},
		{"limit reached", func(e *reevalEnv) { e.r.limiter = &fakeLimiter{allow: false} }},
		{"listing existing rows", func(e *reevalEnv) {
			e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
				entryFor("x", owner(10, "alice")),
			}}
			e.suggestions.On("ListAll", reevalPRID).Return(nil, errReeval)
		}},
		{"upsert", func(e *reevalEnv) {
			e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
				entryFor("x", owner(10, "alice")),
			}}
			e.expectExisting()
			e.suggestions.On("CreateMany", mock.Anything).Return(errReeval)
		}},
		{"delete", func(e *reevalEnv) {
			e.expectExisting(existingRow(11))
			e.suggestions.On("DeleteMany", reevalPRID, []int64{11}).Return(errReeval)
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newReevalEnv(t)
			tt.setup(e)
			e.suggestions.On("MarkStaleBySource", reevalPRID, enum.ReviewerSuggestionSourceCodeOwners).Return(nil)

			err := e.r.Reevaluate(t.Context(), e.repo, e.pr)

			require.Error(t, err)
			e.suggestions.AssertCalled(t, "MarkStaleBySource", reevalPRID, enum.ReviewerSuggestionSourceCodeOwners)
			e.activities.AssertNotCalled(t, "CreateWithPayload")
		})
	}
}

func TestReevaluate_FailureToMarkStaleStillReportsTheOriginalError(t *testing.T) {
	e := newReevalEnv(t)
	e.evaluator.err = errReeval
	e.suggestions.On("MarkStaleBySource", reevalPRID, enum.ReviewerSuggestionSourceCodeOwners).
		Return(errors.New("db down"))

	err := e.r.Reevaluate(t.Context(), e.repo, e.pr)

	require.ErrorIs(t, err, errReeval)
}

func TestReevaluate_ActivityFailureIsNotAnError(t *testing.T) {
	e := newReevalEnv(t)
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		entryFor("x", owner(10, "alice")),
	}}
	e.expectExisting()
	e.expectNoForeignRow(10)
	e.expectWrites()
	e.pullreqStore.On("UpdateActivitySeq", mock.Anything).Return(nil, errReeval)

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	e.suggestions.AssertNotCalled(t, "MarkStaleBySource", mock.Anything, mock.Anything)
}

func TestReevaluate_LimiterAllowsRunThenEvaluates(t *testing.T) {
	e := newReevalEnv(t)
	limiter := &fakeLimiter{allow: true}
	e.r.limiter = limiter
	e.expectExisting()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	assert.Equal(t, 1, limiter.calls)
	assert.Equal(t, 1, e.evaluator.calls)
}

func TestReevaluate_DisabledDoesNotConsumeARun(t *testing.T) {
	e := newReevalEnv(t)
	e.settings.settings.Enabled = false
	limiter := &fakeLimiter{allow: true}
	e.r.limiter = limiter

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	assert.Zero(t, limiter.calls)
}

func TestReevaluate_DebouncerIsKeyedPerPullRequestAndMayDropTheRun(t *testing.T) {
	e := newReevalEnv(t)
	d := &fakeDebouncer{skip: true}
	e.r.debouncer = d

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	assert.Equal(t, []string{"codeowner-reeval:99"}, d.keys)
	assert.Zero(t, e.evaluator.calls, "a coalesced push must not evaluate")
}

func TestReevaluate_AdaptiveUsesAgentVerdicts(t *testing.T) {
	e := newReevalEnv(t)
	e.settings.settings.Mode = CodeOwnerModeAdaptive
	agent := &fakeAgent{verdicts: []CodeOwnerVerdict{
		{PrincipalID: 10, Kind: enum.ReviewerSuggestionKindOptional, Reason: "lockfile only"},
		{PrincipalID: 11, Kind: enum.ReviewerSuggestionKindNotNeeded, Reason: "docs typo"},
		{PrincipalID: 9999, Kind: enum.ReviewerSuggestionKindRequired, Reason: "unknown, must be ignored"},
	}}
	e.r.agent = agent
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		entryFor("x", owner(10, "alice"), owner(11, "bob"), owner(12, "carol")),
	}}
	e.expectExisting()
	e.expectNoForeignRow(10)
	e.expectNoForeignRow(11)
	e.expectNoForeignRow(12)
	e.expectWrites()
	e.expectActivity()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	require.Len(t, agent.candidates, 3)
	byID := map[int64]*types.PullReqReviewerSuggestion{}
	for _, row := range upsertedRows(t, e.suggestions) {
		byID[row.PrincipalID] = row
	}
	require.Len(t, byID, 3, "not_needed rows are stored so the decision survives, unknown verdicts are dropped")
	assert.Equal(t, enum.ReviewerSuggestionKindOptional, byID[10].Kind)
	assert.Equal(t, "lockfile only", byID[10].Reason)
	assert.Equal(t, enum.ReviewerSuggestionKindNotNeeded, byID[11].Kind)
	assert.Equal(t, enum.ReviewerSuggestionKindRequired, byID[12].Kind,
		"an owner the agent said nothing about stays required")
	assert.Equal(t, "touches `x`", byID[12].Reason)

	var added []string
	for _, a := range e.activity.Added {
		added = append(added, a.Owner.UID)
	}
	assert.ElementsMatch(t, []string{"alice", "carol"}, added, "a not_needed owner is not recommended")
}

func TestReevaluate_AdaptiveOwnerBecomingNotNeededCountsAsRemoved(t *testing.T) {
	e := newReevalEnv(t)
	e.settings.settings.Mode = CodeOwnerModeAdaptive
	e.r.agent = &fakeAgent{verdicts: []CodeOwnerVerdict{
		{PrincipalID: 10, Kind: enum.ReviewerSuggestionKindNotNeeded},
	}}
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		entryFor("x", owner(10, "alice")),
	}}
	e.expectExisting(existingRow(10))
	e.expectWrites()
	e.expectActivity()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	assert.Empty(t, e.activity.Added)
	require.Len(t, e.activity.Removed, 1)
	assert.Equal(t, "alice", e.activity.Removed[0].Owner.UID)
}

func TestReevaluate_AdaptiveWithoutWorkingAgentFallsBackToStale(t *testing.T) {
	tests := []struct {
		name  string
		agent CodeOwnerAgent
	}{
		{"agent missing", nil},
		{"agent fails", &fakeAgent{err: errReeval}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newReevalEnv(t)
			e.settings.settings.Mode = CodeOwnerModeAdaptive
			e.r.agent = tt.agent
			e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
				entryFor("x", owner(10, "alice")),
			}}
			e.suggestions.On("MarkStaleBySource", reevalPRID, enum.ReviewerSuggestionSourceCodeOwners).Return(nil)

			require.Error(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

			assert.Empty(t, upsertedRows(t, e.suggestions), "previous recommendations must stay untouched")
		})
	}
}

func TestReevaluate_UnknownModeIsTreatedAsStrict(t *testing.T) {
	e := newReevalEnv(t)
	e.settings.settings.Mode = "something-new"
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		entryFor("x", owner(10, "alice")),
	}}
	e.expectExisting()
	e.expectNoForeignRow(10)
	e.expectWrites()
	e.expectActivity()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	assert.Equal(t, enum.ReviewerSuggestionKindRequired, upsertedRows(t, e.suggestions)[0].Kind)
}

// A repository without a CODEOWNERS file has no owners, it is not a failed run.
func TestReevaluate_MissingCodeownersFileWithdrawsRecommendations(t *testing.T) {
	e := newReevalEnv(t)
	e.evaluator.err = fmt.Errorf("failed to find CODEOWNERS: %w", codeowners.ErrNotFound)
	e.expectExisting(existingRow(10))
	e.suggestions.On("DeleteMany", reevalPRID, []int64{10}).Return(nil)
	e.expectActivity()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	require.Len(t, e.activity.Removed, 1)
	e.suggestions.AssertNotCalled(t, "MarkStaleBySource", mock.Anything, mock.Anything)
}

// ctxRecordingSuggestionStore captures the context the stale marking runs on, which the mock drops.
type ctxRecordingSuggestionStore struct {
	*mockstore.PullReqReviewerSuggestionStore
	markStaleCtxErr error
}

func (s *ctxRecordingSuggestionStore) MarkStaleBySource(
	ctx context.Context, prID int64, source enum.ReviewerSuggestionSource,
) error {
	s.markStaleCtxErr = ctx.Err()
	return s.PullReqReviewerSuggestionStore.MarkStaleBySource(ctx, prID, source)
}

// The fallback has to work in the very case it exists for: a run that ran out of time.
func TestReevaluate_StaleMarkingSurvivesACancelledContext(t *testing.T) {
	e := newReevalEnv(t)
	recorder := &ctxRecordingSuggestionStore{PullReqReviewerSuggestionStore: e.suggestions}
	e.r.suggestionStore = recorder
	e.evaluator.err = context.DeadlineExceeded
	e.suggestions.On("MarkStaleBySource", reevalPRID, enum.ReviewerSuggestionSourceCodeOwners).Return(nil)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	require.Error(t, e.r.Reevaluate(ctx, e.repo, e.pr))

	assert.NoError(t, recorder.markStaleCtxErr, "stale marking must not run on the expired context")
}

// A group with hundreds of members must not fill the pull request past the suggestion cap.
func TestReevaluate_CapsRecommendationsAtTheSuggestionLimit(t *testing.T) {
	e := newReevalEnv(t)
	entry := codeowners.EvaluationEntry{Pattern: "src/"}
	for i := int64(1); i <= MaxSuggestionsPerPullReq+10; i++ {
		id := 1000 + i
		entry.UserEvaluations = append(entry.UserEvaluations, codeowners.UserEvaluation{
			Owner: owner(id, fmt.Sprintf("user-%d", id)),
		})
		if i <= MaxSuggestionsPerPullReq {
			e.expectNoForeignRow(id)
		}
	}
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{entry}}
	e.expectExisting()
	e.expectWrites()
	e.expectActivity()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	assert.Len(t, upsertedRows(t, e.suggestions), MaxSuggestionsPerPullReq)
	assert.Len(t, e.activity.Added, MaxSuggestionsPerPullReq)
}

// An owner that could not be resolved is not an owner that no longer applies: withdrawing the
// recommendation and announcing it would be wrong, so the previous rows are kept and flagged.
func TestReevaluate_IncompleteEvaluationKeepsPreviousRowsAndMarksThemStale(t *testing.T) {
	e := newReevalEnv(t)
	e.evaluator.eval = &codeowners.Evaluation{
		Incomplete:        true,
		EvaluationEntries: []codeowners.EvaluationEntry{entryFor("x", owner(10, "alice"))},
	}
	e.suggestions.On("MarkStaleBySource", reevalPRID, enum.ReviewerSuggestionSourceCodeOwners).Return(nil)

	require.Error(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	e.suggestions.AssertNotCalled(t, "DeleteMany", mock.Anything, mock.Anything)
	e.suggestions.AssertNotCalled(t, "UpsertMany", mock.Anything)
	e.activities.AssertNotCalled(t, "CreateWithPayload")
}

func TestReevaluate_NewOwnersAreCreatedAndOwnRowsUpserted(t *testing.T) {
	e := newReevalEnv(t)
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		entryFor("x", owner(10, "alice"), owner(11, "bob")),
	}}
	e.expectExisting(existingRow(10))
	e.suggestions.On("CreateMany", mock.Anything).Return(nil)
	e.suggestions.On("UpsertMany", mock.Anything).Return(nil)
	e.expectActivity()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	// A new owner must never overwrite a row somebody else adds in the meantime, so it is only created.
	created := rowsOfCall(e.suggestions, "CreateMany")
	require.Len(t, created, 1)
	assert.Equal(t, int64(11), created[0].PrincipalID)
	upserted := rowsOfCall(e.suggestions, "UpsertMany")
	require.Len(t, upserted, 1)
	assert.Equal(t, int64(10), upserted[0].PrincipalID)
	e.suggestions.AssertNotCalled(t, "Find", mock.Anything, mock.Anything)
}

func TestReevaluate_ListingIsASingleQueryRegardlessOfOwnerCount(t *testing.T) {
	e := newReevalEnv(t)
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		entryFor("x", owner(10, "alice"), owner(11, "bob"), owner(12, "carol")),
	}}
	e.expectExisting()
	e.expectWrites()
	e.expectActivity()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	e.suggestions.AssertNumberOfCalls(t, "ListAll", 1)
	e.suggestions.AssertNotCalled(t, "Find", mock.Anything, mock.Anything)
}

func rowsOfCall(s *mockstore.PullReqReviewerSuggestionStore, method string) []*types.PullReqReviewerSuggestion {
	for _, c := range s.Calls {
		if c.Method == method {
			rows, _ := c.Arguments.Get(0).([]*types.PullReqReviewerSuggestion)
			return rows
		}
	}
	return nil
}

type fakeAccess struct {
	denied map[int64]bool
	err    error
	calls  []int64
}

func (f *fakeAccess) CanReview(_ context.Context, _ *types.RepositoryCore, principalID int64) (bool, error) {
	f.calls = append(f.calls, principalID)
	return !f.denied[principalID], f.err
}

func TestReevaluate_SkipsOwnersWhoCannotReview(t *testing.T) {
	e := newReevalEnv(t)
	e.r.access = &fakeAccess{denied: map[int64]bool{10: true}}
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		entryFor("x", owner(10, "alice"), owner(11, "bob")),
	}}
	e.expectExisting()
	e.expectWrites()
	e.expectActivity()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	rows := upsertedRows(t, e.suggestions)
	require.Len(t, rows, 1)
	assert.Equal(t, int64(11), rows[0].PrincipalID)
	require.Len(t, e.activity.Added, 1)
}

// An owner that lost access has to be withdrawn like one that no longer applies.
func TestReevaluate_WithdrawsAnOwnerWhoLostAccess(t *testing.T) {
	e := newReevalEnv(t)
	e.r.access = &fakeAccess{denied: map[int64]bool{10: true}}
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		entryFor("x", owner(10, "alice")),
	}}
	e.expectExisting(existingRow(10))
	e.suggestions.On("DeleteMany", reevalPRID, []int64{10}).Return(nil)
	e.expectActivity()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	require.Len(t, e.activity.Removed, 1)
}

func TestReevaluate_AccessCheckFailureMarksStale(t *testing.T) {
	e := newReevalEnv(t)
	e.r.access = &fakeAccess{err: errReeval}
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		entryFor("x", owner(10, "alice")),
	}}
	e.suggestions.On("MarkStaleBySource", reevalPRID, enum.ReviewerSuggestionSourceCodeOwners).Return(nil)

	err := e.r.Reevaluate(t.Context(), e.repo, e.pr)

	require.ErrorIs(t, err, errReeval)
	e.suggestions.AssertNotCalled(t, "DeleteMany", mock.Anything, mock.Anything, mock.Anything)
}

// Owners that can't review don't use up the cap, and the checks stop once the cap is reached.
func TestReevaluate_AccessChecksStopAtTheCap(t *testing.T) {
	e := newReevalEnv(t)
	access := &fakeAccess{denied: map[int64]bool{3: true, 4: true}}
	e.r.access = access
	var owners []types.PrincipalInfo
	for i := int64(1); i <= MaxSuggestionsPerPullReq+10; i++ {
		owners = append(owners, owner(i+100, "u"))
	}
	owners = append([]types.PrincipalInfo{owner(3, "d1"), owner(4, "d2")}, owners...)
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{entryFor("x", owners...)}}
	e.expectExisting()
	e.expectWrites()
	e.expectActivity()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	assert.Len(t, upsertedRows(t, e.suggestions), MaxSuggestionsPerPullReq)
	assert.Len(t, access.calls, MaxSuggestionsPerPullReq+2)
}

type enricherKey struct{}

type fakeEnricher struct {
	err   error
	calls int
}

func (f *fakeEnricher) Enrich(ctx context.Context, _ *types.RepositoryCore) (context.Context, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return context.WithValue(ctx, enricherKey{}, "enriched"), nil
}

func TestReevaluate_EvaluatesWithTheEnrichedContext(t *testing.T) {
	e := newReevalEnv(t)
	e.r.enricher = &fakeEnricher{}
	e.expectExisting()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	require.Len(t, e.evaluator.ctxs, 1)
	assert.Equal(t, "enriched", e.evaluator.ctxs[0].Value(enricherKey{}))
}

func TestReevaluate_EnricherFailureMarksStaleWithoutEvaluating(t *testing.T) {
	e := newReevalEnv(t)
	e.r.enricher = &fakeEnricher{err: errReeval}
	e.suggestions.On("MarkStaleBySource", reevalPRID, enum.ReviewerSuggestionSourceCodeOwners).Return(nil)

	err := e.r.Reevaluate(t.Context(), e.repo, e.pr)

	require.ErrorIs(t, err, errReeval)
	assert.Zero(t, e.evaluator.calls)
}

func TestReevaluate_DisabledSkipsTheEnricher(t *testing.T) {
	e := newReevalEnv(t)
	enricher := &fakeEnricher{}
	e.r.enricher = enricher
	e.settings.settings.Enabled = false

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	assert.Zero(t, enricher.calls)
}

func dismissedRow() *types.PullReqReviewerSuggestion {
	row := existingRow(10)
	row.Dismissed = true
	return row
}

func TestReevaluate_DoesNotRecommendADismissedOwnerAgain(t *testing.T) {
	e := newReevalEnv(t)
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		entryFor("x", owner(10, "alice"), owner(11, "bob")),
	}}
	e.expectExisting(dismissedRow())
	e.expectWrites()
	e.expectActivity()

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	rows := upsertedRows(t, e.suggestions)
	require.Len(t, rows, 1)
	assert.Equal(t, int64(11), rows[0].PrincipalID)
	require.Len(t, e.activity.Added, 1)
	assert.Equal(t, "bob", e.activity.Added[0].Owner.UID)
	e.suggestions.AssertNotCalled(t, "DeleteMany", mock.Anything, mock.Anything)
}

func TestReevaluate_StaysQuietWhenOnlyDismissedOwnersApply(t *testing.T) {
	e := newReevalEnv(t)
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		entryFor("x", owner(10, "alice")),
	}}
	e.expectExisting(dismissedRow())

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	assert.Empty(t, upsertedRows(t, e.suggestions))
	e.activities.AssertNotCalled(t, "CreateWithPayload")
}

// Once the owner stops applying the dismissal is forgotten, silently, as nobody sees the row.
func TestReevaluate_ForgetsTheDismissalOfAnOwnerThatNoLongerApplies(t *testing.T) {
	e := newReevalEnv(t)
	e.expectExisting(dismissedRow())
	e.suggestions.On("DeleteMany", reevalPRID, []int64{10}).Return(nil)

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	e.activities.AssertNotCalled(t, "CreateWithPayload")
}

func TestReevaluate_AdaptiveVerdictsDontReviveADismissedOwner(t *testing.T) {
	e := newReevalEnv(t)
	e.settings.settings.Mode = CodeOwnerModeAdaptive
	e.r.agent = &fakeAgent{verdicts: []CodeOwnerVerdict{{PrincipalID: 10, Kind: enum.ReviewerSuggestionKindRequired}}}
	e.evaluator.eval = &codeowners.Evaluation{EvaluationEntries: []codeowners.EvaluationEntry{
		entryFor("x", owner(10, "alice")),
	}}
	e.expectExisting(dismissedRow())

	require.NoError(t, e.r.Reevaluate(t.Context(), e.repo, e.pr))

	assert.Empty(t, upsertedRows(t, e.suggestions))
}
