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

package repo

import (
	"context"
	"errors"
	"testing"

	"github.com/harness/gitness/audit"
	"github.com/harness/gitness/types"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

type recordedAudit struct {
	user      types.Principal
	resource  audit.Resource
	action    audit.Action
	spacePath string
	event     audit.Event
}

// recordingAudit records Log calls and optionally fails them.
type recordingAudit struct {
	calls []recordedAudit
	err   error
}

func (r *recordingAudit) Log(
	_ context.Context, user types.Principal, res audit.Resource, a audit.Action, sp string, opts ...audit.Option,
) error {
	var ev audit.Event
	for _, o := range opts {
		o.Apply(&ev)
	}
	r.calls = append(r.calls, recordedAudit{user, res, a, sp, ev})

	return r.err
}

func TestCrpAudit_Move(t *testing.T) {
	e := crpNewEnv(t)
	rec := &recordingAudit{}
	e.c.auditService = rec

	out, err := e.c.Move(context.Background(), crpSession(), crpRepoRef, &MoveInput{Identifier: crpStrPtr("renamed")})
	require.NoError(t, err)

	require.Len(t, rec.calls, 1)
	c := rec.calls[0]
	assert.Equal(t, audit.ActionMoved, c.action)
	assert.Equal(t, audit.ResourceTypeRepository, c.resource.Type)
	assert.Equal(t, "renamed", c.resource.Identifier)
	assert.Equal(t, out.Path, c.resource.Data[audit.RepoPath])
	assert.EqualValues(t, 42, c.user.ID)
	oldObj, ok := c.event.DiffObject.OldObject.(audit.RepositoryObject)
	require.True(t, ok)
	newObj, ok := c.event.DiffObject.NewObject.(audit.RepositoryObject)
	require.True(t, ok)
	assert.Equal(t, crpRepoPath, oldObj.Path)
	assert.Equal(t, out.Path, newObj.Path)
}

func TestCrpAudit_MoveNoChangeSkipsAudit(t *testing.T) {
	e := crpNewEnv(t)
	rec := &recordingAudit{}
	e.c.auditService = rec

	_, err := e.c.Move(context.Background(), crpSession(), crpRepoRef, &MoveInput{Identifier: crpStrPtr("repo")})
	require.NoError(t, err)
	assert.Empty(t, rec.calls)
}

func TestCrpAudit_MoveAuditFailureIsBestEffort(t *testing.T) {
	e := crpNewEnv(t)
	e.c.auditService = &recordingAudit{err: errors.New("boom")}

	_, err := e.c.Move(context.Background(), crpSession(), crpRepoRef, &MoveInput{Identifier: crpStrPtr("renamed")})
	require.NoError(t, err)
}

func TestCrpAudit_Restore(t *testing.T) {
	e := crpNewEnv(t)
	e.repoStore.repos[crpRepoID] = crpDeletedRepo()
	rec := &recordingAudit{err: errors.New("boom")}
	e.c.auditService = rec

	out, err := e.c.Restore(context.Background(), crpSession(), crpRepoRef, 12345, &RestoreInput{})
	require.NoError(t, err, "audit failure must not fail the request")

	require.Len(t, rec.calls, 1)
	c := rec.calls[0]
	assert.Equal(t, audit.ActionRestored, c.action)
	assert.Equal(t, audit.ResourceTypeRepository, c.resource.Type)
	assert.Equal(t, "gone", c.resource.Identifier)
	oldObj, ok := c.event.DiffObject.OldObject.(audit.RepositoryObject)
	require.True(t, ok)
	newObj, ok := c.event.DiffObject.NewObject.(audit.RepositoryObject)
	require.True(t, ok)
	assert.NotNil(t, oldObj.Deleted)
	assert.Nil(t, newObj.Deleted)
	assert.Equal(t, out.Path, newObj.Path)
}

func TestCrpAudit_Purge(t *testing.T) {
	t.Run("uses the session principal", func(t *testing.T) {
		e := crpNewEnv(t)
		e.repoStore.repos[crpRepoID] = crpDeletedRepo()
		e.git.On("DeleteRepository", mock.Anything, mock.Anything).Return(nil)
		rec := &recordingAudit{}
		e.c.auditService = rec

		require.NoError(t, e.c.Purge(context.Background(), crpSession(), crpRepoRef, 12345))

		require.Len(t, rec.calls, 1)
		c := rec.calls[0]
		assert.Equal(t, audit.ActionPurged, c.action)
		assert.Equal(t, audit.ResourceTypeRepository, c.resource.Type)
		assert.Equal(t, "gone", c.resource.Identifier)
		assert.EqualValues(t, 42, c.user.ID)
		oldObj, ok := c.event.DiffObject.OldObject.(audit.RepositoryObject)
		require.True(t, ok)
		assert.Equal(t, "space/gone", oldObj.Path)
		assert.Nil(t, c.event.DiffObject.NewObject)
	})
}
