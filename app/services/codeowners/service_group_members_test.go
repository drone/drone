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

package codeowners

import (
	"context"
	"errors"
	"testing"

	"github.com/harness/gitness/app/store"
	"github.com/harness/gitness/types"
)

// membersPrincipalStore serves FindManyByUID only.
type membersPrincipalStore struct {
	store.PrincipalStore
	byUID map[string]*types.Principal
	err   error
}

func (s *membersPrincipalStore) FindManyByUID(_ context.Context, uids []string) ([]*types.Principal, error) {
	if s.err != nil {
		return nil, s.err
	}
	var out []*types.Principal
	for _, uid := range uids {
		if p, ok := s.byUID[uid]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

type fixedGroupResolver struct{ group *types.UserGroup }

func (r *fixedGroupResolver) Resolve(context.Context, string) (*types.UserGroup, error) {
	return r.group, nil
}

func newGroupMembersService(principals store.PrincipalStore) *Service {
	return &Service{
		principalStore: principals,
		userGroupResolver: &fixedGroupResolver{group: &types.UserGroup{
			ID: 7, Identifier: "sec", Name: "Security", Users: []string{"alice", "bob", "ghost"},
		}},
	}
}

func TestResolveUserGroupCodeOwner_ReturnsGroupIDAndEveryMember(t *testing.T) {
	principals := &membersPrincipalStore{byUID: map[string]*types.Principal{
		"alice": {ID: 10, UID: "alice", Email: "alice@x.io"},
		"bob":   {ID: 11, UID: "bob", Email: "bob@x.io"},
	}}
	s := newGroupMembersService(principals)

	got, err := s.resolveUserGroupCodeOwner(t.Context(), "sec", nil)
	if err != nil {
		t.Fatal(err)
	}

	if got.ID != 7 || got.Identifier != "sec" {
		t.Errorf("unexpected group %+v", got)
	}
	if len(got.Members) != 2 || got.Members[0].ID != 10 || got.Members[1].ID != 11 {
		t.Errorf("members must be every resolvable user, unknown uids skipped: %+v", got.Members)
	}
	if len(got.Evaluations) != 0 {
		t.Errorf("Evaluations only lists members who reviewed, got %+v", got.Evaluations)
	}
}

func TestResolveUserGroupCodeOwner_KeepsReviewerEvaluationsAlongsideMembers(t *testing.T) {
	principals := &membersPrincipalStore{byUID: map[string]*types.Principal{
		"alice": {ID: 10, UID: "alice", Email: "alice@x.io"},
		"bob":   {ID: 11, UID: "bob", Email: "bob@x.io"},
	}}
	s := newGroupMembersService(principals)
	reviewers := []*types.PullReqReviewer{{Reviewer: types.PrincipalInfo{ID: 10, UID: "alice", Email: "alice@x.io"}}}

	got, err := s.resolveUserGroupCodeOwner(t.Context(), "sec", reviewers)
	if err != nil {
		t.Fatal(err)
	}

	if len(got.Members) != 2 {
		t.Errorf("reviewing must not shrink the member list: %+v", got.Members)
	}
	if len(got.Evaluations) != 1 || got.Evaluations[0].Owner.ID != 10 {
		t.Errorf("unexpected evaluations %+v", got.Evaluations)
	}
}

func TestResolveUserGroupCodeOwner_PrincipalLookupFailureIsAnError(t *testing.T) {
	s := newGroupMembersService(&membersPrincipalStore{err: errors.New("db down")})

	if _, err := s.resolveUserGroupCodeOwner(t.Context(), "sec", nil); err == nil {
		t.Fatal("expected an error")
	}
}
