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

package autolink

import (
	"context"
	"errors"
	"testing"

	"github.com/harness/gitness/app/store"
	"github.com/harness/gitness/audit"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"

	"github.com/stretchr/testify/require"
)

type auditCall struct {
	resource  audit.Resource
	action    audit.Action
	spacePath string
	event     audit.Event
}

type mockAuditService struct {
	calls []auditCall
	err   error
}

func (m *mockAuditService) Log(
	_ context.Context, _ types.Principal, r audit.Resource, a audit.Action, p string, opts ...audit.Option,
) error {
	ev := audit.Event{}
	for _, o := range opts {
		o.Apply(&ev)
	}
	m.calls = append(m.calls, auditCall{resource: r, action: a, spacePath: p, event: ev})
	return m.err
}

type auditSpaceStore struct{ store.SpaceStore }

func (auditSpaceStore) Find(_ context.Context, id int64) (*types.Space, error) {
	return &types.Space{ID: id, Identifier: "sp", Path: "root/sp"}, nil
}

type auditRepoStore struct{ store.RepoStore }

func (auditRepoStore) Find(_ context.Context, id int64) (*types.Repository, error) {
	return &types.Repository{ID: id, Identifier: "rp", Path: "root/sp/rp"}, nil
}

func newAuditSvc() (*Service, *fakeAutoLinkStore, *mockAuditService) {
	links := newFakeAutoLinkStore()
	m := &mockAuditService{}
	return NewService(nil, auditSpaceStore{}, auditRepoStore{}, links, m), links, m
}

func TestAudit_RepoScope(t *testing.T) {
	svc, _, m := newAuditSvc()
	ctx := t.Context()
	p := types.Principal{ID: 7}
	scope := Scope{RepoID: ptr(int64(5))}

	created, err := svc.Create(ctx, p, scope, &AutoLinkInput{
		Type: enum.AutoLinkTypeRegex, Pattern: `X-\d+`, TargetURL: "https://example.com/x",
	})
	require.NoError(t, err)
	require.Len(t, m.calls, 1)
	c := m.calls[0]
	require.Equal(t, audit.ActionCreated, c.action)
	require.Equal(t, audit.ResourceTypeRepositorySettings, c.resource.Type)
	require.Equal(t, "rp", c.resource.Identifier)
	require.Equal(t, "root/sp", c.spacePath)
	require.Equal(t, "autolink", c.resource.Data["settings_type"])
	require.Equal(t, "1", c.resource.Data["autolink_id"])
	require.Nil(t, c.event.DiffObject.OldObject)
	require.NotNil(t, c.event.DiffObject.NewObject)

	_, err = svc.Update(ctx, scope, created.ID, p, &AutoLinkUpdateInput{TargetURL: ptr("https://example.com/y")})
	require.NoError(t, err)
	require.Len(t, m.calls, 2)
	require.Equal(t, audit.ActionUpdated, m.calls[1].action)
	require.NotNil(t, m.calls[1].event.DiffObject.OldObject)
	require.NotNil(t, m.calls[1].event.DiffObject.NewObject)

	require.NoError(t, svc.Delete(ctx, p, scope, created.ID))
	require.Len(t, m.calls, 3)
	require.Equal(t, audit.ActionDeleted, m.calls[2].action)
	require.NotNil(t, m.calls[2].event.DiffObject.OldObject)
	require.Nil(t, m.calls[2].event.DiffObject.NewObject)
}

func TestAudit_SpaceScope(t *testing.T) {
	svc, _, m := newAuditSvc()
	_, err := svc.Create(t.Context(), types.Principal{ID: 1}, Scope{SpaceID: ptr(int64(3))}, &AutoLinkInput{
		Type: enum.AutoLinkTypeRegex, Pattern: `X-\d+`, TargetURL: "https://example.com/x",
	})
	require.NoError(t, err)
	require.Len(t, m.calls, 1)
	require.Equal(t, audit.ResourceTypeSpaceSettings, m.calls[0].resource.Type)
	require.Equal(t, "sp", m.calls[0].resource.Identifier)
	require.Equal(t, "root/sp", m.calls[0].spacePath)
}

func TestAudit_UpdateNoChangeSkipped(t *testing.T) {
	svc, _, m := newAuditSvc()
	ctx := t.Context()
	scope := Scope{RepoID: ptr(int64(5))}
	created, err := svc.Create(ctx, types.Principal{ID: 1}, scope, &AutoLinkInput{
		Type: enum.AutoLinkTypeRegex, Pattern: `X-\d+`, TargetURL: "https://example.com/x",
	})
	require.NoError(t, err)

	_, err = svc.Update(ctx, scope, created.ID, types.Principal{ID: 1},
		&AutoLinkUpdateInput{TargetURL: ptr("https://example.com/x")})
	require.NoError(t, err)
	require.Len(t, m.calls, 1) // only the create
}

func TestAudit_FailureIsBestEffort(t *testing.T) {
	svc, _, m := newAuditSvc()
	m.err = errors.New("audit down")
	_, err := svc.Create(t.Context(), types.Principal{ID: 1}, Scope{RepoID: ptr(int64(5))}, &AutoLinkInput{
		Type: enum.AutoLinkTypeRegex, Pattern: `X-\d+`, TargetURL: "https://example.com/x",
	})
	require.NoError(t, err)
	require.Len(t, m.calls, 1)
}
