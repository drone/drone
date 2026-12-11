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
	"testing"

	"github.com/harness/gitness/app/store"
	gitnessstore "github.com/harness/gitness/store"
	"github.com/harness/gitness/types"
	gitnessenum "github.com/harness/gitness/types/enum"

	"github.com/stretchr/testify/require"
)

// userGroupStoreStub stubs store.UserGroupStore (only Map is exercised here).
type userGroupStoreStub struct {
	store.UserGroupStore
	groups map[int64]*types.UserGroup
	err    error
}

func (s *userGroupStoreStub) Map(_ context.Context, ids []int64) (map[int64]*types.UserGroup, error) {
	if s.err != nil {
		return nil, s.err
	}
	out := make(map[int64]*types.UserGroup, len(ids))
	for _, id := range ids {
		if g, ok := s.groups[id]; ok {
			out[id] = g
		}
	}
	return out, nil
}

// userGroupServiceStub is declared in pullreq_state_test.go (same package) and reused here.

func groupMetadata(ids ...int64) *types.PullReqActivityMetadata {
	return &types.PullReqActivityMetadata{
		Mentions: &types.PullReqActivityMentionsMetadata{UserGroupIDs: ids},
	}
}

// ---------- processGroupMentions ----------

func TestProcessGroupMentions_NoMetadata(t *testing.T) {
	t.Parallel()

	svc := &Service{}
	groups, members, err := svc.processGroupMentions(context.Background(), nil, map[int64]bool{})
	require.NoError(t, err)
	require.Empty(t, groups)
	require.Empty(t, members)
}

func TestProcessGroupMentions_NoGroupIDs(t *testing.T) {
	t.Parallel()

	svc := &Service{}
	meta := &types.PullReqActivityMetadata{Mentions: &types.PullReqActivityMentionsMetadata{}}
	groups, members, err := svc.processGroupMentions(context.Background(), meta, map[int64]bool{})
	require.NoError(t, err)
	require.Empty(t, groups)
	require.Empty(t, members)
}

func TestProcessGroupMentions_ResourceNotFoundTolerated(t *testing.T) {
	t.Parallel()

	svc := &Service{
		userGroupStore: &userGroupStoreStub{err: gitnessstore.ErrResourceNotFound},
	}
	groups, members, err := svc.processGroupMentions(context.Background(), groupMetadata(6), map[int64]bool{})
	require.NoError(t, err)
	require.Empty(t, groups)
	require.Empty(t, members)
}

func TestProcessGroupMentions_StoreError(t *testing.T) {
	t.Parallel()

	svc := &Service{
		userGroupStore: &userGroupStoreStub{err: errors.New("db down")},
	}
	_, _, err := svc.processGroupMentions(context.Background(), groupMetadata(6), map[int64]bool{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to fetch mentioned user groups")
}

func TestProcessGroupMentions_MemberLookupError(t *testing.T) {
	t.Parallel()

	svc := &Service{
		userGroupStore:   &userGroupStoreStub{groups: map[int64]*types.UserGroup{6: {ID: 6, Name: "Platform"}}},
		userGroupService: &userGroupServiceStub{err: errors.New("usergroup svc down")},
	}
	_, _, err := svc.processGroupMentions(context.Background(), groupMetadata(6), map[int64]bool{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to resolve members of mentioned user groups")
}

func TestProcessGroupMentions_AllMembersAlreadySeen(t *testing.T) {
	t.Parallel()

	svc := &Service{
		userGroupStore:   &userGroupStoreStub{groups: map[int64]*types.UserGroup{6: {ID: 6, Name: "Platform"}}},
		userGroupService: &userGroupServiceStub{memberIDs: []int64{7}},
	}
	// member 7 is already seen (e.g. the commenter) — no new recipients, but the group info
	// is still returned so the token can be rendered in the email body.
	groups, members, err := svc.processGroupMentions(context.Background(), groupMetadata(6), map[int64]bool{7: true})
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Contains(t, groups, int64(6))
	require.Empty(t, members)
}

func TestProcessGroupMentions_PrincipalCacheError(t *testing.T) {
	t.Parallel()

	svc := &Service{
		userGroupStore:     &userGroupStoreStub{groups: map[int64]*types.UserGroup{6: {ID: 6, Name: "Platform"}}},
		userGroupService:   &userGroupServiceStub{memberIDs: []int64{7}},
		principalInfoCache: &principalInfoCacheMapStub{err: errors.New("cache down")},
	}
	_, _, err := svc.processGroupMentions(context.Background(), groupMetadata(6), map[int64]bool{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to fetch user group members")
}

func TestProcessGroupMentions_ResolvesMembersAndFiltersNonUsers(t *testing.T) {
	t.Parallel()

	user := &types.PrincipalInfo{ID: 7, Type: gitnessenum.PrincipalTypeUser, DisplayName: "Member"}
	sa := &types.PrincipalInfo{ID: 8, Type: gitnessenum.PrincipalTypeServiceAccount, DisplayName: "Bot"}

	svc := &Service{
		userGroupStore: &userGroupStoreStub{groups: map[int64]*types.UserGroup{
			6: {ID: 6, Identifier: "platform", Name: "Platform"},
		}},
		userGroupService: &userGroupServiceStub{memberIDs: []int64{7, 8, 9}},
		principalInfoCache: &principalInfoCacheMapStub{result: map[int64]*types.PrincipalInfo{
			7: user,
			8: sa,
			// 9 resolves to nothing — silently skipped.
		}},
	}

	seen := map[int64]bool{}
	groups, members, err := svc.processGroupMentions(context.Background(), groupMetadata(6), seen)
	require.NoError(t, err)

	require.Len(t, groups, 1)
	require.Equal(t, "Platform", groups[6].Name)

	// service account filtered out, missing principal skipped, only the user remains.
	require.Len(t, members, 1)
	require.Contains(t, members, int64(7))
	require.Equal(t, user.ID, members[7].ID)

	// members were marked seen so they aren't notified twice downstream.
	require.True(t, seen[7])
}

// ---------- processCommentCreatedEvent: group token replacement ----------

func TestProcessCommentCreatedEvent_GroupMentionTextReplacedAndMembersNotified(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, Type: gitnessenum.PrincipalTypeUser, DisplayName: "Author"}
	commenter := &types.PrincipalInfo{ID: 2, Type: gitnessenum.PrincipalTypeUser, DisplayName: "Alice"}
	member := &types.PrincipalInfo{ID: 7, Type: gitnessenum.PrincipalTypeUser, DisplayName: "Member"}

	activity := &types.PullReqActivity{
		ID:        99,
		Type:      gitnessenum.PullReqActivityTypeComment,
		CreatedBy: commenter.ID,
		Text:      "ping @[ug:6] please review",
		Metadata:  groupMetadata(6),
	}

	svc := buildFullSvc(author, commenter,
		&principalInfoCacheMapStub{result: map[int64]*types.PrincipalInfo{7: member}},
		&pullReqActivityStoreStub{activity: activity},
		&testNotificationClient{},
	)
	svc.userGroupStore = &userGroupStoreStub{groups: map[int64]*types.UserGroup{
		6: {ID: 6, Identifier: "platform", Name: "Platform"},
	}}
	svc.userGroupService = &userGroupServiceStub{memberIDs: []int64{7}}

	payload, mentions, _, _, err := svc.processCommentCreatedEvent(
		context.Background(), buildCommentCreatedEvent())
	require.NoError(t, err)

	// the group token is rendered as the group name in the email body.
	require.Contains(t, payload.Text, "Platform")
	require.NotContains(t, payload.Text, "@[ug:6]")

	// the group member is a mention recipient.
	require.Len(t, mentions, 1)
	require.Equal(t, member.ID, mentions[0].ID)
}

func TestProcessCommentCreatedEvent_GroupMentionFallsBackToIdentifier(t *testing.T) {
	t.Parallel()

	author := &types.PrincipalInfo{ID: 1, Type: gitnessenum.PrincipalTypeUser, DisplayName: "Author"}
	commenter := &types.PrincipalInfo{ID: 2, Type: gitnessenum.PrincipalTypeUser, DisplayName: "Alice"}

	activity := &types.PullReqActivity{
		ID:        99,
		Type:      gitnessenum.PullReqActivityTypeComment,
		CreatedBy: commenter.ID,
		Text:      "ping @[ug:6]",
		Metadata:  groupMetadata(6),
	}

	svc := buildFullSvc(author, commenter,
		&principalInfoCacheMapStub{result: map[int64]*types.PrincipalInfo{}},
		&pullReqActivityStoreStub{activity: activity},
		&testNotificationClient{},
	)
	// group has no Name — the identifier is used instead.
	svc.userGroupStore = &userGroupStoreStub{groups: map[int64]*types.UserGroup{
		6: {ID: 6, Identifier: "platform"},
	}}
	svc.userGroupService = &userGroupServiceStub{memberIDs: nil}

	payload, _, _, _, err := svc.processCommentCreatedEvent(
		context.Background(), buildCommentCreatedEvent())
	require.NoError(t, err)
	require.Contains(t, payload.Text, "platform")
	require.NotContains(t, payload.Text, "@[ug:6]")
}
