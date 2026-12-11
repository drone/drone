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
	"errors"
	"fmt"
	"strconv"
	"strings"

	pullreqevents "github.com/harness/gitness/app/events/pullreq"
	"github.com/harness/gitness/events"
	"github.com/harness/gitness/store"
	"github.com/harness/gitness/types"
	gitnessenum "github.com/harness/gitness/types/enum"

	"github.com/rs/zerolog/log"
	"golang.org/x/exp/maps"
)

// errCodeCommentsNotSupported is a permanent condition: code-comments never trigger notifications.
var errCodeCommentsNotSupported = errors.New("code-comments are not supported currently")

type CommentPayload struct {
	Base      *BasePullReqPayload
	Commenter *types.PrincipalInfo
	Text      string
}

func (s *Service) notifyCommentCreated(
	ctx context.Context,
	event *events.Event[*pullreqevents.CommentCreatedPayload],
) error {
	payload, mentions, participants, author, err := s.processCommentCreatedEvent(ctx, event)
	if errors.Is(err, errCodeCommentsNotSupported) {
		// permanent condition: retrying can't change the activity type, so ack the event.
		log.Ctx(ctx).Debug().
			Int64("pullreq_id", event.Payload.PullReqID).
			Int64("activity_id", event.Payload.ActivityID).
			Msg("skipping comment-created event: code-comments are not supported")
		return nil
	}
	if err != nil {
		return fmt.Errorf(
			"failed to process %s event for pullReqID %d: %w",
			pullreqevents.CommentCreatedEvent,
			event.Payload.PullReqID,
			err,
		)
	}

	if len(mentions) > 0 {
		err = s.notificationClient.SendCommentMentions(ctx, mentions, payload)
		if err != nil {
			return fmt.Errorf(
				"failed to send notification to mentions for event %s for pullReqID %d: %w",
				pullreqevents.CommentCreatedEvent,
				event.Payload.PullReqID,
				err,
			)
		}
	}

	if len(participants) > 0 {
		err = s.notificationClient.SendCommentParticipants(ctx, participants, payload)
		if err != nil {
			return fmt.Errorf(
				"failed to send notification to participants for event %s for pullReqID %d: %w",
				pullreqevents.CommentCreatedEvent,
				event.Payload.PullReqID,
				err,
			)
		}
	}

	if author != nil {
		err = s.notificationClient.SendCommentPRAuthor(
			ctx,
			[]*types.PrincipalInfo{author},
			payload,
		)
		if err != nil {
			return fmt.Errorf(
				"failed to send notification to author for event %s for pullReqID %d: %w",
				pullreqevents.CommentCreatedEvent,
				event.Payload.PullReqID,
				err,
			)
		}
	}

	return nil
}

func (s *Service) processCommentCreatedEvent(
	ctx context.Context,
	event *events.Event[*pullreqevents.CommentCreatedPayload],
) (
	payload *CommentPayload,
	mentions []*types.PrincipalInfo,
	participants []*types.PrincipalInfo,
	author *types.PrincipalInfo,
	err error,
) {
	base, err := s.getBasePayload(ctx, event.Payload.Base)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("failed to get base payload: %w", err)
	}

	activity, err := s.pullReqActivityStore.Find(ctx, event.Payload.ActivityID)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("failed to fetch activity from pullReqActivityStore: %w", err)
	}

	if activity.Type != gitnessenum.PullReqActivityTypeComment {
		return nil, nil, nil, nil, errCodeCommentsNotSupported
	}

	commenter, err := s.principalInfoView.Find(ctx, activity.CreatedBy)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("failed to fetch commenter from principalInfoView: %w", err)
	}

	payload = &CommentPayload{
		Base:      base,
		Commenter: commenter,
		Text:      activity.Text,
	}

	seen := make(map[int64]bool)
	seen[commenter.ID] = true

	// process mentions (users only — service accounts cannot receive email notifications)
	mentionsMap, err := s.processMentions(ctx, activity.Metadata, seen)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	for i, mention := range mentionsMap {
		payload.Text = strings.ReplaceAll(
			payload.Text, "@["+strconv.FormatInt(i, 10)+"]", mention.DisplayName,
		)
	}

	// process group mentions: resolve group members (users only) to notify them and replace
	// the group tokens in the email body with the group names.
	groupInfos, groupMembers, err := s.processGroupMentions(ctx, activity.Metadata, seen)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	for id, group := range groupInfos {
		name := group.Name
		if name == "" {
			name = group.Identifier
		}
		payload.Text = strings.ReplaceAll(
			payload.Text, "@[ug:"+strconv.FormatInt(id, 10)+"]", name,
		)
	}
	for id, member := range groupMembers {
		mentionsMap[id] = member
	}

	// process participants
	participants, err = s.processParticipants(
		ctx, event.Payload.IsReply, seen, event.Payload.PullReqID, activity.Order)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	// process author (skip service accounts — they cannot receive email notifications)
	if !seen[base.Author.ID] && base.Author.Type == gitnessenum.PrincipalTypeUser {
		author = base.Author
	}

	// process watchers (users only) - they share the email sent to the participants.
	// The author is skipped as they are already notified separately.
	watchers, err := s.listWatchers(ctx, event.Payload.PullReqID, base.Author.ID)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	for _, watcher := range watchers {
		if seen[watcher.ID] {
			continue
		}
		seen[watcher.ID] = true
		participants = append(participants, watcher)
	}

	return payload, maps.Values(mentionsMap), participants, author, nil
}

func (s *Service) processMentions(
	ctx context.Context,
	metadata *types.PullReqActivityMetadata,
	seen map[int64]bool,
) (map[int64]*types.PrincipalInfo, error) {
	if metadata == nil || metadata.Mentions == nil {
		return map[int64]*types.PrincipalInfo{}, nil
	}

	var ids []int64
	for _, id := range metadata.Mentions.IDs {
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	if len(ids) == 0 {
		return map[int64]*types.PrincipalInfo{}, nil
	}

	mentions, err := s.principalInfoCache.Map(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch thread mentions from principalInfoView: %w", err)
	}

	deleteNonUserPrincipals(mentions)

	return mentions, nil
}

// processGroupMentions resolves mentioned user groups to their info (for rendering the group
// name in the email body) and to their member principals (users only), deduplicated against
// the seen set so a member is never notified twice.
func (s *Service) processGroupMentions(
	ctx context.Context,
	metadata *types.PullReqActivityMetadata,
	seen map[int64]bool,
) (map[int64]*types.UserGroupInfo, map[int64]*types.PrincipalInfo, error) {
	emptyGroups := map[int64]*types.UserGroupInfo{}
	emptyMembers := map[int64]*types.PrincipalInfo{}
	if metadata == nil || metadata.Mentions == nil || len(metadata.Mentions.UserGroupIDs) == 0 {
		return emptyGroups, emptyMembers, nil
	}

	groups, err := s.userGroupStore.Map(ctx, metadata.Mentions.UserGroupIDs)
	if err != nil {
		// groups deleted since the comment was written are simply skipped, not an error.
		if errors.Is(err, store.ErrResourceNotFound) {
			return emptyGroups, emptyMembers, nil
		}
		return nil, nil, fmt.Errorf("failed to fetch mentioned user groups from userGroupStore: %w", err)
	}
	groupInfos := make(map[int64]*types.UserGroupInfo, len(groups))
	for id, g := range groups {
		if g != nil {
			groupInfos[id] = g.ToUserGroupInfo()
		}
	}

	memberIDs, err := s.userGroupService.ListUserIDsByGroupIDs(ctx, metadata.Mentions.UserGroupIDs)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to resolve members of mentioned user groups: %w", err)
	}

	var ids []int64
	for _, id := range memberIDs {
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	if len(ids) == 0 {
		return groupInfos, emptyMembers, nil
	}

	members, err := s.principalInfoCache.Map(ctx, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to fetch user group members from principalInfoCache: %w", err)
	}

	deleteNonUserPrincipals(members)

	return groupInfos, members, nil
}

func (s *Service) processParticipants(
	ctx context.Context,
	isReply bool,
	seen map[int64]bool,
	prID int64,
	order int64,
) ([]*types.PrincipalInfo, error) {
	var participants []*types.PrincipalInfo

	if !isReply {
		return participants, nil
	}

	authorIDs, err := s.pullReqActivityStore.ListAuthorIDs(
		ctx,
		prID,
		order,
	)
	if err != nil {
		return participants, fmt.Errorf("failed to fetch thread participant IDs from pullReqActivityStore: %w", err)
	}

	var participantIDs []int64
	for _, authorID := range authorIDs {
		if !seen[authorID] {
			participantIDs = append(participantIDs, authorID)
			seen[authorID] = true
		}
	}
	if len(participantIDs) > 0 {
		participants, err = s.principalInfoView.FindMany(ctx, participantIDs)
		if err != nil {
			return participants, fmt.Errorf("failed to fetch thread participants from principalInfoView: %w", err)
		}
		participants = filterUserPrincipals(participants)
	}

	return participants, nil
}

// filterUserPrincipals returns only principals of type user, excluding service accounts and services.
func filterUserPrincipals(principals []*types.PrincipalInfo) []*types.PrincipalInfo {
	var filtered []*types.PrincipalInfo
	for _, p := range principals {
		if p.Type == gitnessenum.PrincipalTypeUser {
			filtered = append(filtered, p)
		}
	}
	return filtered
}

// deleteNonUserPrincipals removes non-user principals from the map in-place.
func deleteNonUserPrincipals(principals map[int64]*types.PrincipalInfo) {
	for id, p := range principals {
		if p.Type != gitnessenum.PrincipalTypeUser {
			delete(principals, id)
		}
	}
}
