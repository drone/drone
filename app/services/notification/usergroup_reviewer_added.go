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
	"fmt"
	"strings"

	pullreqevents "github.com/harness/gitness/app/events/pullreq"
	"github.com/harness/gitness/events"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"
)

// ReviewersAddedPayload is used when multiple reviewers are added at once
// (e.g., from user groups, code owners, or default reviewers on PR creation).
type ReviewersAddedPayload struct {
	Base          *BasePullReqPayload
	ReviewerCount int
	ReviewerNames string
}

func (s *Service) notifyUserGroupReviewerAdded(
	ctx context.Context,
	event *events.Event[*pullreqevents.UserGroupReviewerAddedPayload],
) error {
	base, members, err := s.processUserGroupReviewerAddedEvent(ctx, event)
	if err != nil {
		return fmt.Errorf(
			"failed to process %s event for pullReqID %d: %w",
			pullreqevents.UserGroupReviewerAdded,
			event.Payload.PullReqID,
			err,
		)
	}

	if len(members) == 0 {
		return nil
	}

	reviewerNames := make([]string, 0, len(members))
	for _, member := range members {
		reviewerNames = append(reviewerNames, member.DisplayName)
	}

	// Send ONE email to the author listing all reviewers
	authorPayload := &ReviewersAddedPayload{
		Base:          base,
		ReviewerCount: len(members),
		ReviewerNames: strings.Join(reviewerNames, ", "),
	}

	err = s.notificationClient.SendUserGroupReviewerAdded(ctx, []*types.PrincipalInfo{base.Author}, authorPayload)
	if err != nil {
		return fmt.Errorf(
			"failed to send email for event %s for pullReqID %d: %w",
			pullreqevents.UserGroupReviewerAdded,
			event.Payload.PullReqID,
			err,
		)
	}

	// Send individual emails to each reviewer (like they were individually added)
	for _, member := range members {
		reviewerPayload := &ReviewerAddedPayload{
			Base:           base,
			Reviewer:       member,
			Reason:         reviewerAddedReason(event.Payload.Type, true),
			UserGroupNames: event.Payload.GroupNamesByReviewerID[member.ID],
		}

		err = s.notificationClient.SendReviewerAdded(ctx, []*types.PrincipalInfo{member}, reviewerPayload)
		if err != nil {
			return fmt.Errorf(
				"failed to send email for event %s for pullReqID %d: %w",
				pullreqevents.UserGroupReviewerAdded,
				event.Payload.PullReqID,
				err,
			)
		}
	}

	return nil
}

func (s *Service) processUserGroupReviewerAddedEvent(
	ctx context.Context,
	event *events.Event[*pullreqevents.UserGroupReviewerAddedPayload],
) (*BasePullReqPayload, []*types.PrincipalInfo, error) {
	base, err := s.getBasePayload(ctx, event.Payload.Base)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get base payload: %w", err)
	}

	skipIDs, err := s.groupReviewerSkipIDs(ctx, base, event.Payload)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get principals to skip: %w", err)
	}

	members := make([]*types.PrincipalInfo, 0, len(event.Payload.ReviewerIDs))
	for _, reviewerID := range event.Payload.ReviewerIDs {
		// Skip before the cache lookup; this also deduplicates repeated IDs.
		if _, skip := skipIDs[reviewerID]; skip {
			continue
		}
		skipIDs[reviewerID] = struct{}{}

		principal, err := s.principalInfoCache.Get(ctx, reviewerID)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to get reviewer from principalInfoCache: %w", err)
		}

		members = append(members, principal)
	}

	return base, members, nil
}

// groupReviewerSkipIDs returns principals who must not be mailed: the author, the actor,
// and members who already reviewed the PR. Pending reviewers are still mailed, since each
// way of being added is worth knowing about (CODE-3235).
func (s *Service) groupReviewerSkipIDs(
	ctx context.Context,
	base *BasePullReqPayload,
	payload *pullreqevents.UserGroupReviewerAddedPayload,
) (map[int64]struct{}, error) {
	skipIDs := map[int64]struct{}{
		base.Author.ID:      {},
		payload.PrincipalID: {},
	}

	reviewers, err := s.pullReqReviewersStore.List(ctx, base.PullReq.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to list pull request reviewers: %w", err)
	}
	for _, reviewer := range reviewers {
		if reviewer.ReviewDecision != "" && reviewer.ReviewDecision != enum.PullReqReviewDecisionPending {
			skipIDs[reviewer.PrincipalID] = struct{}{}
		}
	}

	return skipIDs, nil
}
