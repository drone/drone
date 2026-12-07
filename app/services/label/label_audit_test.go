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

package label

import (
	"context"
	"errors"
	"testing"

	"github.com/harness/gitness/audit"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type svcAuditCall struct {
	principal types.Principal
	resource  audit.Resource
	action    audit.Action
	spacePath string
	event     audit.Event
}

type svcAuditService struct {
	calls []svcAuditCall
	err   error
}

func (a *svcAuditService) Log(
	_ context.Context,
	user types.Principal,
	resource audit.Resource,
	action audit.Action,
	spacePath string,
	options ...audit.Option,
) error {
	var ev audit.Event
	for _, o := range options {
		o.Apply(&ev)
	}
	a.calls = append(a.calls, svcAuditCall{user, resource, action, spacePath, ev})
	return a.err
}

var (
	auditPrincipal = types.Principal{ID: 5, UID: "alice"}
	auditRepo      = &types.RepositoryCore{ID: 1, Identifier: "repo1", Path: "acct/org/proj/repo1"}
	auditSpace     = &types.SpaceCore{ID: 10, Identifier: "proj", Path: "acct/org/proj"}
)

func TestAuditDefineRepo(t *testing.T) {
	env := svcNewEnv()
	l, err := env.svc.Define(context.Background(), 5, nil, svcInt(1),
		&types.DefineLabelInput{Key: "bug", Type: enum.LabelTypeStatic}, WithRepoAudit(auditPrincipal, auditRepo))
	require.NoError(t, err)
	require.Len(t, env.audit.calls, 1)
	c := env.audit.calls[0]
	assert.Equal(t, audit.ActionCreated, c.action)
	assert.Equal(t, audit.ResourceTypeRepositorySettings, c.resource.Type)
	assert.Equal(t, "repo1", c.resource.Identifier)
	assert.Equal(t, map[string]string{"settings_type": "label", "label_key": "bug"}, c.resource.Data)
	assert.Equal(t, "acct/org/proj", c.spacePath)
	assert.Equal(t, auditPrincipal, c.principal)
	assert.Nil(t, c.event.DiffObject.OldObject)
	assert.Equal(t, l, c.event.DiffObject.NewObject)
}

func TestAuditDefineSpace(t *testing.T) {
	env := svcNewEnv()
	_, err := env.svc.Define(context.Background(), 5, svcInt(10), nil,
		&types.DefineLabelInput{Key: "bug", Type: enum.LabelTypeStatic}, WithSpaceAudit(auditPrincipal, auditSpace))
	require.NoError(t, err)
	require.Len(t, env.audit.calls, 1)
	assert.Equal(t, audit.ResourceTypeSpaceSettings, env.audit.calls[0].resource.Type)
	assert.Equal(t, "proj", env.audit.calls[0].resource.Identifier)
	assert.Equal(t, "acct/org/proj", env.audit.calls[0].spacePath)
}

func TestAuditDefineNoOptionNoAudit(t *testing.T) {
	env := svcNewEnv()
	_, err := env.svc.Define(context.Background(), 5, nil, svcInt(1),
		&types.DefineLabelInput{Key: "bug", Type: enum.LabelTypeStatic})
	require.NoError(t, err)
	assert.Empty(t, env.audit.calls)
}

func TestAuditDefineFailureDoesNotFailRequest(t *testing.T) {
	env := svcNewEnv()
	env.audit.err = errors.New("audit down")
	_, err := env.svc.Define(context.Background(), 5, nil, svcInt(1),
		&types.DefineLabelInput{Key: "bug", Type: enum.LabelTypeStatic}, WithRepoAudit(auditPrincipal, auditRepo))
	require.NoError(t, err)
	assert.Len(t, env.audit.calls, 1)
}

func TestAuditUpdate(t *testing.T) {
	newKey := "new"
	env := svcNewEnv()
	env.labels.add(&types.Label{RepoID: svcInt(1), Key: "old", Color: enum.LabelColorRed})
	_, err := env.svc.Update(context.Background(), 5, nil, svcInt(1), "old",
		&types.UpdateLabelInput{Key: &newKey}, WithRepoAudit(auditPrincipal, auditRepo))
	require.NoError(t, err)
	require.Len(t, env.audit.calls, 1)
	c := env.audit.calls[0]
	assert.Equal(t, audit.ActionUpdated, c.action)
	assert.Equal(t, "old", auditLabelKey(t, c.event.DiffObject.OldObject))
	assert.Equal(t, "new", auditLabelKey(t, c.event.DiffObject.NewObject))
}

func TestAuditDeleteRepo(t *testing.T) {
	env := svcNewEnv()
	env.labels.add(&types.Label{RepoID: svcInt(1), Key: "bug"})
	require.NoError(t, env.svc.Delete(context.Background(), nil, svcInt(1), "bug",
		WithRepoAudit(auditPrincipal, auditRepo)))
	require.Len(t, env.audit.calls, 1)
	c := env.audit.calls[0]
	assert.Equal(t, audit.ActionDeleted, c.action)
	assert.Equal(t, audit.ResourceTypeRepositorySettings, c.resource.Type)
	assert.Equal(t, "bug", c.resource.Data["label_key"])
	assert.Equal(t, "bug", auditLabelKey(t, c.event.DiffObject.OldObject))
	assert.Nil(t, c.event.DiffObject.NewObject)
}

func TestAuditDeleteSpace(t *testing.T) {
	env := svcNewEnv()
	env.labels.add(&types.Label{SpaceID: svcInt(10), Key: "bug"})
	require.NoError(t, env.svc.Delete(context.Background(), svcInt(10), nil, "bug",
		WithSpaceAudit(auditPrincipal, auditSpace)))
	require.Len(t, env.audit.calls, 1)
	assert.Equal(t, audit.ResourceTypeSpaceSettings, env.audit.calls[0].resource.Type)
	assert.Equal(t, audit.ActionDeleted, env.audit.calls[0].action)
}

func TestAuditValueLifecycle(t *testing.T) {
	ctx := context.Background()
	env := svcNewEnv()
	l := env.labels.add(&types.Label{RepoID: svcInt(1), Key: "prio"})
	opt := WithRepoAudit(auditPrincipal, auditRepo)
	blue := enum.LabelColorBlue

	_, err := env.svc.DefineValue(ctx, 5, l.ID, &types.DefineValueInput{Value: "high", Color: enum.LabelColorRed}, opt)
	require.NoError(t, err)
	_, err = env.svc.UpdateValue(ctx, 5, l.ID, "high", &types.UpdateValueInput{Color: &blue}, opt)
	require.NoError(t, err)
	require.NoError(t, env.svc.DeleteValue(ctx, nil, svcInt(1), "prio", "high", opt))

	require.Len(t, env.audit.calls, 3)
	for i, a := range []audit.Action{audit.ActionCreated, audit.ActionUpdated, audit.ActionDeleted} {
		assert.Equal(t, a, env.audit.calls[i].action)
		assert.Equal(t, map[string]string{
			"settings_type": "label", "label_key": "prio", "label_value": "high",
		}, env.audit.calls[i].resource.Data)
	}
}

func TestAuditSaveCreates(t *testing.T) {
	env := svcNewEnv()
	_, err := env.svc.Save(context.Background(), 5, nil, svcInt(1), &types.SaveInput{
		Label: types.SaveLabelInput{
			ID:               99,
			DefineLabelInput: types.DefineLabelInput{Key: "bug", Type: enum.LabelTypeStatic},
		},
	}, WithRepoAudit(auditPrincipal, auditRepo))
	require.NoError(t, err)
	require.Len(t, env.audit.calls, 1)
	assert.Equal(t, audit.ActionCreated, env.audit.calls[0].action)
	assert.Equal(t, "bug", env.audit.calls[0].resource.Data["label_key"])
}

func TestAuditSaveUnchangedSkipped(t *testing.T) {
	env := svcNewEnv()
	in := &types.SaveInput{Label: types.SaveLabelInput{
		ID:               99,
		DefineLabelInput: types.DefineLabelInput{Key: "bug", Type: enum.LabelTypeStatic},
	}}
	out, err := env.svc.Save(context.Background(), 5, nil, svcInt(1), in, WithRepoAudit(auditPrincipal, auditRepo))
	require.NoError(t, err)
	require.Len(t, env.audit.calls, 1)

	in.Label.ID = out.ID
	_, err = env.svc.Save(context.Background(), 5, nil, svcInt(1), in, WithRepoAudit(auditPrincipal, auditRepo))
	require.NoError(t, err)
	assert.Len(t, env.audit.calls, 1, "no-op save must not emit an event")

	in.Label.Color = enum.LabelColorRed
	_, err = env.svc.Save(context.Background(), 5, nil, svcInt(1), in, WithRepoAudit(auditPrincipal, auditRepo))
	require.NoError(t, err)
	require.Len(t, env.audit.calls, 2)
	assert.Equal(t, audit.ActionUpdated, env.audit.calls[1].action)
}

func auditLabelKey(t *testing.T, obj any) string {
	t.Helper()
	l, ok := obj.(*types.Label)
	require.True(t, ok, "expected *types.Label, got %T", obj)
	return l.Key
}
