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
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/harness/gitness/app/services/codeowners"
	"github.com/harness/gitness/app/store"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"

	"github.com/rs/zerolog/log"
)

// CodeOwnerMode decides how code owner recommendations are classified.
type CodeOwnerMode string

const (
	// CodeOwnerModeStrict marks every code owner that applies as required.
	CodeOwnerModeStrict CodeOwnerMode = "strict"
	// CodeOwnerModeAdaptive passes the code owners that apply through the CODEOWNERS agent.
	CodeOwnerModeAdaptive CodeOwnerMode = "adaptive"
)

const (
	codeOwnerReevalKeyPrefix = "codeowner-reeval:"
	// codeOwnerMarkStaleTimeout bounds the stale marking of a failed run.
	codeOwnerMarkStaleTimeout = 5 * time.Second
)

var (
	// ErrCodeOwnerReevalLimitReached is returned when the per-PR run limit has no run left.
	ErrCodeOwnerReevalLimitReached = errors.New("code owner re-evaluation run limit reached")
	// ErrCodeOwnerAgentUnavailable is returned in adaptive mode when no agent is configured.
	ErrCodeOwnerAgentUnavailable = errors.New("code owner agent is not available")
	// ErrCodeOwnerEvaluationIncomplete is returned when not every code owner could be resolved.
	ErrCodeOwnerEvaluationIncomplete = errors.New("code owner evaluation is incomplete")
)

// CodeOwnerRecommendationSettings are the effective settings of a pull request. They come from the
// reviewer recommendations toggle and from the code owners mode of the matching branch rule.
type CodeOwnerRecommendationSettings struct {
	Enabled bool
	Mode    CodeOwnerMode
	// ActorID is the principal the recommendations and the activity are recorded as (the Code agent identity).
	ActorID int64
}

// CodeOwnerSettingsProvider resolves the settings of a pull request.
type CodeOwnerSettingsProvider interface {
	CodeOwnerSettings(
		ctx context.Context, repo *types.RepositoryCore, pr *types.PullReq,
	) (CodeOwnerRecommendationSettings, error)
}

// CodeOwnerEvaluator computes the code owners that apply to a pull request. It is satisfied by codeowners.Service.
type CodeOwnerEvaluator interface {
	Evaluate(
		ctx context.Context, repo *types.RepositoryCore, pr *types.PullReq, reviewers []*types.PullReqReviewer,
	) (*codeowners.Evaluation, error)
}

// CodeOwnerCandidate is a code owner that applies to the pull request.
type CodeOwnerCandidate struct {
	Owner types.PrincipalInfo
	// Pattern is the CODEOWNERS pattern that matched the changed files.
	Pattern string
	// UserGroup is the user group the owner was reached through, nil for owners listed directly.
	UserGroup *types.UserGroupInfo
}

// CodeOwnerVerdict is the agent's decision for one candidate.
type CodeOwnerVerdict struct {
	PrincipalID int64
	Kind        enum.ReviewerSuggestionKind
	Reason      string
}

// CodeOwnerAgent classifies code owner candidates in adaptive mode. Candidates without a verdict stay required.
type CodeOwnerAgent interface {
	Classify(ctx context.Context, pr *types.PullReq, candidates []CodeOwnerCandidate) ([]CodeOwnerVerdict, error)
}

// CodeOwnerRunLimiter enforces the per-PR run limit.
type CodeOwnerRunLimiter interface {
	// Allow consumes a run of the pull request and reports whether it may go ahead.
	Allow(ctx context.Context, pullReqID int64) (bool, error)
}

// CodeOwnerDebouncer coalesces bursts of pushes. A debouncer may drop or delay fn, it must not run it
// concurrently for the same key.
type CodeOwnerDebouncer interface {
	Do(ctx context.Context, key string, fn func(context.Context) error) error
}

// CodeOwnerAccessChecker tells whether a principal may review the repository. Owners who may not are not
// recommended, a reviewer that can't review can't satisfy the code owner requirement anyway.
type CodeOwnerAccessChecker interface {
	CanReview(ctx context.Context, repo *types.RepositoryCore, principalID int64) (bool, error)
}

// CodeOwnerContextEnricher prepares the context of a run for the code that resolves owners. A push is handled
// by an event handler, which carries nothing a request would. Hosts that resolve owners from request scoped
// state (such as user groups) rebuild it here.
type CodeOwnerContextEnricher interface {
	Enrich(ctx context.Context, repo *types.RepositoryCore) (context.Context, error)
}

// principalInfoLookup is satisfied by store.PrincipalInfoCache.
type principalInfoLookup interface {
	Map(ctx context.Context, ids []int64) (map[int64]*types.PrincipalInfo, error)
}

// CodeOwnerReevaluator keeps the code owner recommendations of a pull request in line with its changes.
// It never requests anybody as reviewer and never influences the merge requirement, which is computed
// deterministically elsewhere.
type CodeOwnerReevaluator struct {
	settings        CodeOwnerSettingsProvider
	evaluator       CodeOwnerEvaluator
	agent           CodeOwnerAgent           // optional, only needed in adaptive mode
	limiter         CodeOwnerRunLimiter      // optional, no limit if nil
	debouncer       CodeOwnerDebouncer       // optional, runs immediately if nil
	access          CodeOwnerAccessChecker   // optional, nobody is filtered if nil
	enricher        CodeOwnerContextEnricher // optional, the context is used as it is if nil
	suggestionStore store.PullReqReviewerSuggestionStore
	pullreqStore    store.PullReqStore
	activityStore   store.PullReqActivityStore
	principals      principalInfoLookup
}

// NewCodeOwnerReevaluator creates a reevaluator. The agent, limiter, debouncer, access checker and enricher
// are optional.
func NewCodeOwnerReevaluator(
	settings CodeOwnerSettingsProvider,
	evaluator CodeOwnerEvaluator,
	agent CodeOwnerAgent,
	limiter CodeOwnerRunLimiter,
	debouncer CodeOwnerDebouncer,
	access CodeOwnerAccessChecker,
	enricher CodeOwnerContextEnricher,
	suggestionStore store.PullReqReviewerSuggestionStore,
	pullreqStore store.PullReqStore,
	activityStore store.PullReqActivityStore,
	principalInfoCache store.PrincipalInfoCache,
) *CodeOwnerReevaluator {
	return &CodeOwnerReevaluator{
		settings:        settings,
		evaluator:       evaluator,
		agent:           agent,
		limiter:         limiter,
		debouncer:       debouncer,
		access:          access,
		enricher:        enricher,
		suggestionStore: suggestionStore,
		pullreqStore:    pullreqStore,
		activityStore:   activityStore,
		principals:      principalInfoCache,
	}
}

// Reevaluate recomputes the code owner recommendations of the pull request after a push.
// If the run fails, the previous recommendations are kept and flagged as stale and the error is returned.
func (r *CodeOwnerReevaluator) Reevaluate(ctx context.Context, repo *types.RepositoryCore, pr *types.PullReq) error {
	settings, err := r.settings.CodeOwnerSettings(ctx, repo, pr)
	if err != nil {
		return r.markStale(ctx, pr, fmt.Errorf("failed to load code owner recommendation settings: %w", err))
	}
	if !settings.Enabled {
		return nil
	}

	run := func(ctx context.Context) error {
		ctx, err := r.enrich(ctx, repo)
		if err != nil {
			return r.markStale(ctx, pr, err)
		}
		if err := r.run(ctx, repo, pr, settings); err != nil {
			return r.markStale(ctx, pr, err)
		}
		return nil
	}

	if r.debouncer == nil {
		return run(ctx)
	}
	return r.debouncer.Do(ctx, codeOwnerReevalKeyPrefix+strconv.FormatInt(pr.ID, 10), run)
}

func (r *CodeOwnerReevaluator) enrich(ctx context.Context, repo *types.RepositoryCore) (context.Context, error) {
	if r.enricher == nil {
		return ctx, nil
	}
	enriched, err := r.enricher.Enrich(ctx, repo)
	if err != nil {
		return ctx, fmt.Errorf("failed to prepare the context of the run: %w", err)
	}
	return enriched, nil
}

// markStale flags the previous recommendations and returns the cause unchanged. The run usually failed
// because it ran out of time, so the marking gets a context of its own.
func (r *CodeOwnerReevaluator) markStale(ctx context.Context, pr *types.PullReq, cause error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), codeOwnerMarkStaleTimeout)
	defer cancel()

	err := r.suggestionStore.MarkStaleBySource(ctx, pr.ID, enum.ReviewerSuggestionSourceCodeOwners)
	if err != nil {
		log.Ctx(ctx).Warn().Err(err).Int64("pullreq", pr.Number).
			Msg("failed to mark code owner recommendations as stale")
	}
	return cause
}

//nolint:gocognit // sequential steps, splitting them would only hide the flow.
func (r *CodeOwnerReevaluator) run(
	ctx context.Context,
	repo *types.RepositoryCore,
	pr *types.PullReq,
	settings CodeOwnerRecommendationSettings,
) error {
	if r.limiter != nil {
		allowed, err := r.limiter.Allow(ctx, pr.ID)
		if err != nil {
			return fmt.Errorf("failed to check the run limit: %w", err)
		}
		if !allowed {
			return ErrCodeOwnerReevalLimitReached
		}
	}

	// A repository without a CODEOWNERS file simply has no owners. Any previous recommendation of ours
	// has to go, so this is not a failed run.
	evaluation, err := r.evaluator.Evaluate(ctx, repo, pr, nil)
	if err != nil && !errors.Is(err, codeowners.ErrNotFound) {
		return fmt.Errorf("failed to evaluate code owners: %w", err)
	}

	// An owner that couldn't be resolved is missing from the evaluation, which is indistinguishable from
	// an owner that no longer applies. Withdrawing a recommendation on that basis would be wrong.
	if evaluation != nil && evaluation.Incomplete {
		return ErrCodeOwnerEvaluationIncomplete
	}

	candidates := collectCodeOwnerCandidates(evaluation, pr.CreatedBy)
	candidates, err = r.limitToReviewers(ctx, repo, pr, candidates)
	if err != nil {
		return err
	}

	rows, err := r.classify(ctx, pr, settings, candidates)
	if err != nil {
		return err
	}

	// One listing tells our rows from the ones somebody else made, those are theirs to keep. A recommendation
	// that was dismissed stays dismissed for as long as the owner applies.
	existing, err := r.listRecommendations(ctx, pr.ID)
	if err != nil {
		return err
	}
	applicable := make(map[int64]struct{}, len(rows))
	for _, row := range rows {
		applicable[row.Owner.ID] = struct{}{}
	}
	rows = dropRowsOf(rows, existing.foreign, existing.dismissed)
	previous := existing.previous

	added, removed, removedIDs := diffCodeOwnerRecommendations(rows, previous)
	for id := range existing.dismissed {
		if _, applies := applicable[id]; !applies {
			removedIDs = append(removedIDs, id)
		}
	}
	slices.Sort(removedIDs)

	if err = r.storeRows(ctx, pr, settings.ActorID, rows, previous); err != nil {
		return err
	}
	if len(removedIDs) > 0 {
		if err = r.suggestionStore.DeleteMany(ctx, pr.ID, removedIDs); err != nil {
			return fmt.Errorf("failed to delete code owner recommendations: %w", err)
		}
	}

	r.writeActivity(ctx, pr, settings.ActorID, added, removed)

	return nil
}

// limitToReviewers drops the owners who may not review the repository and keeps the pull request within the
// same cap the suggestion API enforces.
func (r *CodeOwnerReevaluator) limitToReviewers(
	ctx context.Context,
	repo *types.RepositoryCore,
	pr *types.PullReq,
	candidates []CodeOwnerCandidate,
) ([]CodeOwnerCandidate, error) {
	kept := make([]CodeOwnerCandidate, 0, min(len(candidates), MaxSuggestionsPerPullReq))
	for _, c := range candidates {
		if len(kept) == MaxSuggestionsPerPullReq {
			log.Ctx(ctx).Warn().Int64("pullreq", pr.Number).
				Msgf("code owners exceed the limit of %d suggestions, recommending the first ones",
					MaxSuggestionsPerPullReq)
			break
		}
		if r.access != nil {
			allowed, err := r.access.CanReview(ctx, repo, c.Owner.ID)
			if err != nil {
				return nil, fmt.Errorf("failed to check review access of principal %d: %w", c.Owner.ID, err)
			}
			if !allowed {
				continue
			}
		}
		kept = append(kept, c)
	}
	return kept, nil
}

// codeOwnerRow is a classified candidate.
type codeOwnerRow struct {
	CodeOwnerCandidate
	Kind   enum.ReviewerSuggestionKind
	Reason string
}

func (r *CodeOwnerReevaluator) classify(
	ctx context.Context,
	pr *types.PullReq,
	settings CodeOwnerRecommendationSettings,
	candidates []CodeOwnerCandidate,
) ([]codeOwnerRow, error) {
	rows := make([]codeOwnerRow, len(candidates))
	for i, c := range candidates {
		rows[i] = codeOwnerRow{
			CodeOwnerCandidate: c,
			Kind:               enum.ReviewerSuggestionKindRequired,
			Reason:             fmt.Sprintf("touches `%s`", c.Pattern),
		}
	}

	if settings.Mode != CodeOwnerModeAdaptive || len(candidates) == 0 {
		return rows, nil
	}
	if r.agent == nil {
		return nil, ErrCodeOwnerAgentUnavailable
	}

	verdicts, err := r.agent.Classify(ctx, pr, candidates)
	if err != nil {
		return nil, fmt.Errorf("code owner agent failed: %w", err)
	}

	for _, v := range verdicts {
		kind, ok := v.Kind.Sanitize()
		if !ok || v.Kind == "" {
			continue
		}
		// Verdicts for principals that are not candidates are ignored.
		i := slices.IndexFunc(rows, func(row codeOwnerRow) bool { return row.Owner.ID == v.PrincipalID })
		if i < 0 {
			continue
		}
		rows[i].Kind = kind
		if v.Reason != "" {
			rows[i].Reason = v.Reason
		}
	}

	return rows, nil
}

// existingRecommendations are the suggestions of a pull request, told apart by who made them.
type existingRecommendations struct {
	// previous are the recommendations of this service that are in effect.
	previous map[int64]*types.PullReqReviewerSuggestion
	// dismissed are the principals whose recommendation was dismissed by a user.
	dismissed map[int64]struct{}
	// foreign are the principals suggested by somebody else.
	foreign map[int64]struct{}
}

func (r *CodeOwnerReevaluator) listRecommendations(ctx context.Context, prID int64) (existingRecommendations, error) {
	all, err := r.suggestionStore.ListAll(ctx, prID)
	if err != nil {
		return existingRecommendations{}, fmt.Errorf("failed to list reviewer suggestions: %w", err)
	}

	out := existingRecommendations{
		previous:  make(map[int64]*types.PullReqReviewerSuggestion, len(all)),
		dismissed: map[int64]struct{}{},
		foreign:   map[int64]struct{}{},
	}
	for _, row := range all {
		switch {
		case row.Source != enum.ReviewerSuggestionSourceCodeOwners:
			out.foreign[row.PrincipalID] = struct{}{}
		case row.Dismissed:
			out.dismissed[row.PrincipalID] = struct{}{}
		default:
			out.previous[row.PrincipalID] = row
		}
	}
	return out, nil
}

// dropRowsOf removes the rows of the given principals.
func dropRowsOf(rows []codeOwnerRow, skip ...map[int64]struct{}) []codeOwnerRow {
	kept := make([]codeOwnerRow, 0, len(rows))
	for _, row := range rows {
		if !slices.ContainsFunc(skip, func(m map[int64]struct{}) bool { _, ok := m[row.Owner.ID]; return ok }) {
			kept = append(kept, row)
		}
	}
	return kept
}

// storeRows writes the rows. New owners are only created, so a suggestion that somebody adds between the
// listing and the write isn't taken over. Rows that are ours are updated.
func (r *CodeOwnerReevaluator) storeRows(
	ctx context.Context,
	pr *types.PullReq,
	actorID int64,
	rows []codeOwnerRow,
	previous map[int64]*types.PullReqReviewerSuggestion,
) error {
	var fresh, ours []codeOwnerRow
	for _, row := range rows {
		if _, ok := previous[row.Owner.ID]; ok {
			ours = append(ours, row)
		} else {
			fresh = append(fresh, row)
		}
	}

	if len(fresh) > 0 {
		if err := r.suggestionStore.CreateMany(ctx, toSuggestions(fresh, pr, actorID)); err != nil {
			return fmt.Errorf("failed to create code owner recommendations: %w", err)
		}
	}
	if len(ours) > 0 {
		if err := r.suggestionStore.UpsertMany(ctx, toSuggestions(ours, pr, actorID)); err != nil {
			return fmt.Errorf("failed to update code owner recommendations: %w", err)
		}
	}
	return nil
}

func isRecommended(kind enum.ReviewerSuggestionKind) bool {
	return kind != enum.ReviewerSuggestionKindNotNeeded
}

// diffCodeOwnerRecommendations returns the owners that are newly recommended and those that are no longer.
// Removed owners that have no row anymore are also returned as IDs, so their rows can be deleted.
func diffCodeOwnerRecommendations(
	rows []codeOwnerRow,
	previous map[int64]*types.PullReqReviewerSuggestion,
) (added, removed []types.CodeOwnerRecommendationChange, removedIDs []int64) {
	current := make(map[int64]struct{}, len(rows))
	for _, row := range rows {
		current[row.Owner.ID] = struct{}{}

		old := previous[row.Owner.ID]
		change := row.change()
		switch {
		case isRecommended(row.Kind) && (old == nil || !isRecommended(old.Kind)):
			added = append(added, change)
		case !isRecommended(row.Kind) && old != nil && isRecommended(old.Kind):
			removed = append(removed, change)
		}
	}

	for id, old := range previous {
		if _, ok := current[id]; ok {
			continue
		}
		removedIDs = append(removedIDs, id)
		if isRecommended(old.Kind) {
			removed = append(removed, types.CodeOwnerRecommendationChange{Owner: types.PrincipalInfo{ID: id}})
		}
	}

	slices.Sort(removedIDs)
	slices.SortFunc(removed, func(a, b types.CodeOwnerRecommendationChange) int {
		return cmp.Compare(a.Owner.ID, b.Owner.ID)
	})

	return added, removed, removedIDs
}

func (row codeOwnerRow) change() types.CodeOwnerRecommendationChange {
	change := types.CodeOwnerRecommendationChange{
		Owner:   row.Owner,
		Pattern: row.Pattern,
		Kind:    row.Kind,
	}
	if row.UserGroup != nil {
		change.UserGroup = row.UserGroup.Identifier
	}
	return change
}

func toSuggestions(rows []codeOwnerRow, pr *types.PullReq, actorID int64) []*types.PullReqReviewerSuggestion {
	out := make([]*types.PullReqReviewerSuggestion, len(rows))
	for i, row := range rows {
		s := &types.PullReqReviewerSuggestion{
			PullReqID:   pr.ID,
			CreatedBy:   actorID,
			PrincipalID: row.Owner.ID,
			Kind:        row.Kind,
			Reason:      row.Reason,
			CommitSHA:   pr.SourceSHA,
			Source:      enum.ReviewerSuggestionSourceCodeOwners,
		}
		if row.UserGroup != nil {
			groupID := row.UserGroup.ID
			s.UserGroupID = &groupID
		}
		out[i] = s
	}
	return out
}

// collectCodeOwnerCandidates flattens the evaluation into one candidate per person. Entries are in file order and
// the first one that names a person wins. A person listed directly is never reported as coming from a group.
// The pull request author is skipped, nobody has to approve their own change.
func collectCodeOwnerCandidates(evaluation *codeowners.Evaluation, authorID int64) []CodeOwnerCandidate {
	if evaluation == nil {
		return nil
	}

	var out []CodeOwnerCandidate
	index := map[int64]int{}

	add := func(owner types.PrincipalInfo, pattern string, group *types.UserGroupInfo) {
		if owner.ID == authorID {
			return
		}
		if i, seen := index[owner.ID]; seen {
			if group == nil {
				out[i].UserGroup = nil
			}
			return
		}
		index[owner.ID] = len(out)
		out = append(out, CodeOwnerCandidate{Owner: owner, Pattern: pattern, UserGroup: group})
	}

	for _, entry := range evaluation.EvaluationEntries {
		for _, u := range entry.UserEvaluations {
			add(u.Owner, entry.Pattern, nil)
		}
		for _, g := range entry.UserGroupEvaluations {
			group := &types.UserGroupInfo{ID: g.ID, Identifier: g.Identifier, Name: g.Name}
			for _, m := range g.Members {
				add(m, entry.Pattern, group)
			}
		}
	}

	return out
}

// writeActivity records one activity entry per push. Failing to do so doesn't fail the run.
func (r *CodeOwnerReevaluator) writeActivity(
	ctx context.Context,
	pr *types.PullReq,
	actorID int64,
	added, removed []types.CodeOwnerRecommendationChange,
) {
	if len(added) == 0 && len(removed) == 0 {
		return
	}

	r.fillRemovedOwners(ctx, removed)

	updated, err := r.pullreqStore.UpdateActivitySeq(ctx, pr)
	if err != nil {
		log.Ctx(ctx).Warn().Err(err).Int64("pullreq", pr.Number).
			Msg("failed to reserve activity sequence for code owner recommendations")
		return
	}

	payload := &types.PullRequestActivityPayloadCodeOwnerRecommendations{
		CommitSHA: pr.SourceSHA,
		Added:     added,
		Removed:   removed,
	}
	if _, err = r.activityStore.CreateWithPayload(ctx, updated, actorID, payload, nil); err != nil {
		log.Ctx(ctx).Warn().Err(err).Int64("pullreq", pr.Number).
			Msg("failed to write code owner recommendations activity")
	}
}

// fillRemovedOwners adds the principal details to owners that are known by ID only.
func (r *CodeOwnerReevaluator) fillRemovedOwners(ctx context.Context, removed []types.CodeOwnerRecommendationChange) {
	var ids []int64
	for _, c := range removed {
		if c.Owner.UID == "" {
			ids = append(ids, c.Owner.ID)
		}
	}
	if len(ids) == 0 || r.principals == nil {
		return
	}

	infos, err := r.principals.Map(ctx, ids)
	if err != nil {
		log.Ctx(ctx).Warn().Err(err).Msg("failed to load principals of removed code owner recommendations")
		return
	}
	for i := range removed {
		if info, ok := infos[removed[i].Owner.ID]; ok && info != nil {
			removed[i].Owner = *info
		}
	}
}
