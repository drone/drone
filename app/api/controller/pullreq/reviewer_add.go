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

	apiauth "github.com/harness/gitness/app/api/auth"
	"github.com/harness/gitness/app/auth"
	events "github.com/harness/gitness/app/events/pullreq"
	pullreqsvc "github.com/harness/gitness/app/services/pullreq"
	"github.com/harness/gitness/errors"
	"github.com/harness/gitness/store"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"
)

type ReviewerAddInput struct {
	ReviewerID int64 `json:"reviewer_id"`
}

// ReviewerAdd adds a new reviewer to the pull request.
//
// If the reviewer is already on the pull request and has submitted a review, this re-requests their review instead:
// an approval or a plain review is reset to pending, as if the reviewer was just added. A change request is kept,
// so it keeps blocking the merge; the reviewer is only notified. A reviewer who is already pending is returned as is.
func (c *Controller) ReviewerAdd(
	ctx context.Context,
	session *auth.Session,
	repoRef string,
	prNum int64,
	in *ReviewerAddInput,
) (*types.PullReqReviewer, error) {
	repo, err := c.getRepoCheckAccess(ctx, session, repoRef, enum.PermissionRepoReview)
	if err != nil {
		return nil, fmt.Errorf("failed to acquire access to repo: %w", err)
	}

	pr, err := c.pullreqStore.FindByNumber(ctx, repo.ID, prNum)
	if err != nil {
		return nil, fmt.Errorf("failed to find pull request by number: %w", err)
	}

	err = c.checkReRequestAccessIfSubmitted(ctx, session, repo, pr, in.ReviewerID)
	if err != nil {
		return nil, err
	}

	reviewer, added, err := c.pullreqService.AddReviewer(ctx, &session.Principal, repo, pr, in.ReviewerID)
	if err != nil {
		return nil, err
	}

	if !added {
		if reviewer.ReviewDecision == enum.PullReqReviewDecisionPending {
			return reviewer, nil
		}

		return c.reviewerReRequest(ctx, session, repo, pr, reviewer)
	}

	c.reportReviewerAddition(ctx, session, pr, reviewer)

	c.sseStreamer.Publish(ctx, repo.ParentID, enum.SSETypePullReqReviewerAdded, pr)
	return reviewer, nil
}

// reviewerReRequest re-requests the submitted review of an existing reviewer.
//
// An approval or a plain review is reset to pending. A change request is kept as it is, so it keeps blocking the
// merge until the reviewer approves or is removed: the reviewer is only notified and the timeline records it.
func (c *Controller) reviewerReRequest(
	ctx context.Context,
	session *auth.Session,
	repo *types.RepositoryCore,
	pr *types.PullReq,
	reviewer *types.PullReqReviewer,
) (*types.PullReqReviewer, error) {
	if err := c.checkReRequestAccess(ctx, session, repo, pr, reviewer); err != nil {
		return nil, err
	}

	outcome, err := c.pullreqService.ReRequestReviewer(ctx, &session.Principal, pr, reviewer)
	if err != nil {
		return nil, err
	}

	if outcome == pullreqsvc.ReRequestOutcomeNone {
		// Somebody else got there first, or the reviewer was already notified for this commit. There is nothing
		// to report. Return what is stored now.
		current, findErr := c.reviewerStore.Find(ctx, pr.ID, reviewer.PrincipalID)
		if findErr != nil {
			return nil, fmt.Errorf("failed to find reviewer: %w", findErr)
		}

		return current, nil
	}

	c.reportReReviewRequested(ctx, session, pr, reviewer)

	// The timeline has a new entry and a reset also changes the merge requirements, so tell every open tab to
	// reload the pull request.
	c.sseStreamer.Publish(ctx, repo.ParentID, enum.SSETypePullReqUpdated, pr)

	return reviewer, nil
}

// checkReRequestAccessIfSubmitted checks the permission to re-request the review of the principal, if they are a
// reviewer who has submitted a review. In every other case the request is an add, which the caller is already
// allowed to do.
func (c *Controller) checkReRequestAccessIfSubmitted(
	ctx context.Context,
	session *auth.Session,
	repo *types.RepositoryCore,
	pr *types.PullReq,
	reviewerID int64,
) error {
	reviewer, err := c.reviewerStore.Find(ctx, pr.ID, reviewerID)
	if errors.Is(err, store.ErrResourceNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to find reviewer: %w", err)
	}

	if reviewer.ReviewDecision == enum.PullReqReviewDecisionPending {
		return nil
	}

	return c.checkReRequestAccess(ctx, session, repo, pr, reviewer)
}

// checkReRequestAccess checks the permission to re-request the submitted review of the reviewer.
func (c *Controller) checkReRequestAccess(
	ctx context.Context,
	session *auth.Session,
	repo *types.RepositoryCore,
	pr *types.PullReq,
	reviewer *types.PullReqReviewer,
) error {
	// The pull request author and the reviewer themselves only need the permission to review, which the caller
	// already has at this point. That is safe because a re-request never clears a change request: it can only
	// lower what counts toward merge. Everybody else needs the permission to edit the repository.
	reqPermission := enum.PermissionRepoReview
	if session.Principal.ID != pr.CreatedBy && session.Principal.ID != reviewer.PrincipalID {
		reqPermission = enum.PermissionRepoEdit
	}

	if err := apiauth.CheckRepoState(ctx, session, repo, reqPermission); err != nil {
		return err
	}

	if err := apiauth.CheckRepo(ctx, c.authorizer, session, repo, reqPermission); err != nil {
		return fmt.Errorf("access check failed: %w", err)
	}

	return nil
}

func (c *Controller) reportReviewerAddition(
	ctx context.Context,
	session *auth.Session,
	pr *types.PullReq,
	reviewer *types.PullReqReviewer,
) {
	c.eventReporter.ReviewerAdded(ctx, &events.ReviewerAddedPayload{
		Base:       eventBase(pr, &session.Principal),
		ReviewerID: reviewer.PrincipalID,
	})
}

func (c *Controller) reportReReviewRequested(
	ctx context.Context,
	session *auth.Session,
	pr *types.PullReq,
	reviewer *types.PullReqReviewer,
) {
	c.eventReporter.ReviewerAdded(ctx, &events.ReviewerAddedPayload{
		Base:       eventBase(pr, &session.Principal),
		ReviewerID: reviewer.PrincipalID,
		IsReReview: true,
	})
}
