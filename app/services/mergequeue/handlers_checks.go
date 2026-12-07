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

package mergequeue

import (
	"context"
	"fmt"
	"slices"

	checkevents "github.com/harness/gitness/app/events/check"
	"github.com/harness/gitness/app/services/protection"
	"github.com/harness/gitness/errors"
	"github.com/harness/gitness/events"
	"github.com/harness/gitness/git/sha"
	"github.com/harness/gitness/store"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"

	"github.com/rs/zerolog/log"
)

// handlerCheckFinished is invoked whenever a status check is reported for any commit.
// It looks up any merge queue entries whose ChecksCommitSHA matches the reported SHA and
// acts on the result: successful checks advance the entry toward being merged;
// failed checks remove the entry from the queue.
//
// nolint:nestif
func (s *Service) handlerCheckFinished(
	ctx context.Context,
	event *events.Event[*checkevents.ReportedPayload],
) error {
	status := event.Payload.Status

	// A bypassed check is treated as satisfied even if its status isn't terminal yet,
	// so it must be processed to let the entry advance instead of waiting for the deadline.
	bypassed := event.Payload.Bypassed

	if !status.IsCompleted() && !bypassed {
		return nil
	}

	repoID := event.Payload.RepoID
	commitSHA, err := sha.New(event.Payload.SHA)
	if err != nil {
		err = fmt.Errorf("invalid commit SHA format: %q: %w", event.Payload.SHA, err)
		return events.NewDiscardEventError(err)
	}

	repo, err := s.repoFinder.FindByID(ctx, repoID)
	if err != nil {
		return fmt.Errorf("failed to find repo: %w", err)
	}

	// Find merge queue entry by merge commit in the DB. This is column has a unique index,
	// because every entry's merge commit must be unique.
	entry, err := s.mergeQueueEntryStore.FindByMergeCommit(ctx, commitSHA)
	if errors.Is(err, store.ErrResourceNotFound) {
		return nil // This check is not a merge queue check. We're done.
	}
	if err != nil {
		return fmt.Errorf("failed to list merge queue entries by checks commit SHA: %w", err)
	}

	q, err := s.mergeQueueStore.Find(ctx, entry.MergeQueueID)
	if err != nil {
		return fmt.Errorf("failed to find merge queue from entry's ID: %w", err)
	}

	repoLevelBranchRules, err := s.protectionManager.ListOnlyRepoBranchRules(ctx, repo)
	if err != nil {
		return fmt.Errorf("failed to list only repo-level branch rules: %w", err)
	}

	mergeQueueSetup, err := repoLevelBranchRules.GetMergeQueueSetup(protection.MergeQueueSetupInput{
		Repo:         repo,
		TargetBranch: q.Branch,
	})
	if err != nil {
		return fmt.Errorf("failed to get merge queue setup: %w", err)
	}

	if !mergeQueueSetup.IsActive() {
		err = s.RemoveAll(ctx, repo, q.Branch, types.PullRequestActivityPayloadMergeQueueRemove{
			Reason: enum.MergeQueueRemovalReasonNoQueue,
		}, nil)
		if err != nil {
			return fmt.Errorf("failed to clear merge queue: %w", err)
		}

		return nil
	}

	// One failure is enough to remove the PR from the merge queue, unless the check has been bypassed.
	if !status.IsSuccess() && !bypassed {
		checkIdent := event.Payload.Identifier
		var checkLink string

		if check, err := s.checkStore.FindByIdentifier(ctx, repoID, commitSHA.String(), checkIdent); err != nil {
			log.Ctx(ctx).Warn().Err(err).
				Int64("repo_id", repoID).
				Int64("pullreq_id", entry.PullReqID).
				Msg("failed to find merge queue failed check by commit SHA and identifier")
		} else {
			checkLink = check.Link
		}

		err = s.remove(ctx, entry.PullReqID, types.PullRequestActivityPayloadMergeQueueRemove{
			Reason:          enum.MergeQueueRemovalReasonCheckFail,
			CheckLink:       checkLink,
			MergeQueueCheck: checkIdent,
			MergeCommitSHA:  commitSHA.String(),
		}, nil)
		if errors.Is(err, ErrNotInQueue) {
			// Perhaps a check was running after the PR has already been taken from the merge queue.
			return nil
		}
		if err != nil {
			log.Ctx(ctx).Warn().Err(err).
				Int64("repo_id", repoID).
				Int64("pullreq_id", entry.PullReqID).
				Msg("failed to remove merge queue entry from merge queue")
			return err
		}

		err = s.reprocess(ctx, repo, q, mergeQueueSetup)
		if err != nil {
			return fmt.Errorf("failed to process merge queue after removing entry because failed check: %w", err)
		}

		return nil
	}

	// Only act on success checks for entries that are the checks leader.
	if entry.State != enum.MergeQueueEntryStateChecksInProgress {
		return nil
	}

	checks, err := s.ListChecks(ctx, repoID, commitSHA)
	if err != nil {
		return fmt.Errorf("failed to list checks: %w", err)
	}

	completedChecks := make([]string, 0, len(checks))
	for _, check := range checks {
		if check.Status.IsSuccess() || check.BypassedByID != nil {
			completedChecks = append(completedChecks, check.Identifier)
		}
	}

	requiredChecks := mergeQueueSetup.RequiredChecks

	for _, check := range requiredChecks {
		if !slices.Contains(completedChecks, check) {
			// Not all required checks have finished successfully. Waiting for more checks to finish...
			return nil
		}
	}

	err = s.fastForward(ctx, q, entry)
	if err != nil {
		if isFastForwardError(err) {
			// Somebody bypassed the merge queue and changed the protected branch directly, so we reset and reprocess.
			// reset is best-effort: reprocess re-reads the live target SHA and recreates merge commits for any entry
			// whose base no longer matches, so the queue self-heals even if this reset fails.
			s.reset(ctx, repo, q)
		} else {
			return fmt.Errorf("failed to fast forward target branch to the merge commit: %w", err)
		}
	}

	err = s.reprocess(ctx, repo, q, mergeQueueSetup)
	if err != nil {
		return fmt.Errorf("failed to process merge queue after fast forwarding: %w", err)
	}

	return nil
}

func (s *Service) ListChecks(ctx context.Context, repoID int64, commitSHA sha.SHA) ([]types.Check, error) {
	const largeLimit = 10000 // use a reasonably large limit because we need all reported checks

	checks, err := s.checkStore.List(ctx, repoID, commitSHA.String(), types.CheckListOptions{
		ListQueryFilter: types.ListQueryFilter{
			Pagination: types.Pagination{Page: 0, Size: largeLimit},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list merge queue entries by checks commit SHA: %w", err)
	}

	return checks, nil
}
