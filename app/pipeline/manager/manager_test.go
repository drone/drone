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

package manager

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/harness/gitness/app/auth"
	"github.com/harness/gitness/app/store"
	gitness_store "github.com/harness/gitness/store"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"

	_ "unsafe" // for go:linkname
)

// bootstrapSystemServicePrincipal aliases the unexported package-level principal used by
// bootstrap.NewSystemServiceSession(), which secretsForExecution compares the execution actor against.
// It's seeded here so that the session lookup doesn't deref nil.
//
//go:linkname bootstrapSystemServicePrincipal github.com/harness/gitness/app/bootstrap.systemServicePrincipal
var bootstrapSystemServicePrincipal *types.Principal

const (
	testSystemPrincipalID = int64(1)
	testPusherID          = int64(100)
	testBlockedID         = int64(101)
	testUnknownID         = int64(999)
	testSpacePath         = "space1"
	testRepoPath          = "space1/repo1"
)

func init() {
	bootstrapSystemServicePrincipal = &types.Principal{
		ID:    testSystemPrincipalID,
		UID:   "harness-test",
		Email: "harness-test@local",
	}
}

// fakePrincipalStore only implements Find, all other methods panic via the embedded nil interface.
type fakePrincipalStore struct {
	store.PrincipalStore
	principals map[int64]*types.Principal
}

func (f *fakePrincipalStore) Find(_ context.Context, id int64) (*types.Principal, error) {
	principal, ok := f.principals[id]
	if !ok {
		return nil, gitness_store.ErrResourceNotFound
	}
	return principal, nil
}

// fakeAuthorizer records the permission checks it receives and answers them from a configured map.
// Check and CheckAll panic, because secretsForExecution is only expected to use CheckMany.
type fakeAuthorizer struct {
	// allowed holds the secret identifiers that are granted. Everything else is denied.
	allowed map[string]bool
	// err is returned by CheckMany if set.
	err error
	// truncate makes CheckMany return one result less than requested.
	truncate bool

	calls      int
	gotSession *auth.Session
	gotChecks  []types.PermissionCheck
}

func (f *fakeAuthorizer) Check(
	context.Context, *auth.Session, *types.Scope, *types.Resource, enum.Permission,
) (bool, error) {
	panic("unexpected call to Check")
}

func (f *fakeAuthorizer) CheckAll(context.Context, *auth.Session, ...types.PermissionCheck) (bool, error) {
	panic("unexpected call to CheckAll")
}

func (f *fakeAuthorizer) CheckMany(
	_ context.Context,
	session *auth.Session,
	permissionChecks ...types.PermissionCheck,
) ([]bool, error) {
	f.calls++
	f.gotSession = session
	f.gotChecks = permissionChecks

	if f.err != nil {
		return nil, f.err
	}

	result := make([]bool, len(permissionChecks))
	for i, check := range permissionChecks {
		result[i] = f.allowed[check.Resource.Identifier]
	}
	if f.truncate {
		result = result[:len(result)-1]
	}
	return result, nil
}

func testSecrets() []*types.Secret {
	return []*types.Secret{
		{ID: 1, Identifier: "token", SpaceID: 10, Data: "super-secret"},
		{ID: 2, Identifier: "password", SpaceID: 10, Data: "hunter2"},
	}
}

func testPrincipalStore() *fakePrincipalStore {
	return &fakePrincipalStore{principals: map[int64]*types.Principal{
		testPusherID:  {ID: testPusherID, UID: "pusher", Type: enum.PrincipalTypeUser},
		testBlockedID: {ID: testBlockedID, UID: "blocked", Type: enum.PrincipalTypeUser, Blocked: true},
	}}
}

func testManager(t *testing.T, authorizer *fakeAuthorizer) *Manager {
	t.Helper()

	return &Manager{Users: testPrincipalStore(), authorizer: authorizer}
}

func testRepo() *types.Repository {
	return &types.Repository{ID: 5, ParentID: 10, Path: testRepoPath, Identifier: "repo1"}
}

func TestSecretsForExecution(t *testing.T) {
	tests := []struct {
		name       string
		execution  *types.Execution
		authorizer *fakeAuthorizer
		// wantData maps secret identifier to whether its raw value must be present.
		wantData       map[string]bool
		wantAuthzCalls int
	}{
		{
			name: "fork pull request strips secret values without authorization check",
			execution: &types.Execution{
				Event: enum.TriggerEventPullRequest, Fork: "attacker/fork", CreatedBy: testPusherID,
			},
			authorizer:     &fakeAuthorizer{allowed: map[string]bool{"token": true, "password": true}},
			wantData:       map[string]bool{"token": false, "password": false},
			wantAuthzCalls: 0,
		},
		{
			name:           "same-repo pull request strips secret values without authorization check",
			execution:      &types.Execution{Event: enum.TriggerEventPullRequest, CreatedBy: testPusherID},
			authorizer:     &fakeAuthorizer{allowed: map[string]bool{"token": true, "password": true}},
			wantData:       map[string]bool{"token": false, "password": false},
			wantAuthzCalls: 0,
		},
		{
			name:           "push by actor with secret_access keeps secret values",
			execution:      &types.Execution{Event: enum.TriggerEventPush, CreatedBy: testPusherID},
			authorizer:     &fakeAuthorizer{allowed: map[string]bool{"token": true, "password": true}},
			wantData:       map[string]bool{"token": true, "password": true},
			wantAuthzCalls: 1,
		},
		{
			// Regression test for CODE-6962: a contributor without secret_access must not receive values.
			name:           "push by actor without secret_access strips secret values",
			execution:      &types.Execution{Event: enum.TriggerEventPush, CreatedBy: testPusherID},
			authorizer:     &fakeAuthorizer{},
			wantData:       map[string]bool{"token": false, "password": false},
			wantAuthzCalls: 1,
		},
		{
			name:           "tag by actor without secret_access strips secret values",
			execution:      &types.Execution{Event: enum.TriggerEventTag, CreatedBy: testPusherID},
			authorizer:     &fakeAuthorizer{},
			wantData:       map[string]bool{"token": false, "password": false},
			wantAuthzCalls: 1,
		},
		{
			name:           "tag by actor with secret_access keeps secret values",
			execution:      &types.Execution{Event: enum.TriggerEventTag, CreatedBy: testPusherID},
			authorizer:     &fakeAuthorizer{allowed: map[string]bool{"token": true, "password": true}},
			wantData:       map[string]bool{"token": true, "password": true},
			wantAuthzCalls: 1,
		},
		{
			name:           "push keeps only the values of secrets the actor may access",
			execution:      &types.Execution{Event: enum.TriggerEventPush, CreatedBy: testPusherID},
			authorizer:     &fakeAuthorizer{allowed: map[string]bool{"token": true}},
			wantData:       map[string]bool{"token": true, "password": false},
			wantAuthzCalls: 1,
		},
		{
			name:           "push attributed to the system principal strips secret values (queued before the fix)",
			execution:      &types.Execution{Event: enum.TriggerEventPush, CreatedBy: testSystemPrincipalID},
			authorizer:     &fakeAuthorizer{allowed: map[string]bool{"token": true, "password": true}},
			wantData:       map[string]bool{"token": false, "password": false},
			wantAuthzCalls: 0,
		},
		{
			name:           "push without actor strips secret values",
			execution:      &types.Execution{Event: enum.TriggerEventPush, CreatedBy: 0},
			authorizer:     &fakeAuthorizer{allowed: map[string]bool{"token": true, "password": true}},
			wantData:       map[string]bool{"token": false, "password": false},
			wantAuthzCalls: 0,
		},
		{
			name:           "push by unknown actor strips secret values",
			execution:      &types.Execution{Event: enum.TriggerEventPush, CreatedBy: testUnknownID},
			authorizer:     &fakeAuthorizer{allowed: map[string]bool{"token": true, "password": true}},
			wantData:       map[string]bool{"token": false, "password": false},
			wantAuthzCalls: 0,
		},
		{
			name:           "push by blocked actor strips secret values",
			execution:      &types.Execution{Event: enum.TriggerEventPush, CreatedBy: testBlockedID},
			authorizer:     &fakeAuthorizer{allowed: map[string]bool{"token": true, "password": true}},
			wantData:       map[string]bool{"token": false, "password": false},
			wantAuthzCalls: 0,
		},
		{
			name:           "authorization error fails closed",
			execution:      &types.Execution{Event: enum.TriggerEventPush, CreatedBy: testPusherID},
			authorizer:     &fakeAuthorizer{err: errors.New("authz backend down")},
			wantData:       map[string]bool{"token": false, "password": false},
			wantAuthzCalls: 1,
		},
		{
			name:           "authorization result of unexpected length fails closed",
			execution:      &types.Execution{Event: enum.TriggerEventPush, CreatedBy: testPusherID},
			authorizer:     &fakeAuthorizer{allowed: map[string]bool{"token": true, "password": true}, truncate: true},
			wantData:       map[string]bool{"token": false, "password": false},
			wantAuthzCalls: 1,
		},
		{
			name:           "manual run by actor with secret_access keeps secret values",
			execution:      &types.Execution{Event: enum.TriggerEventManual, CreatedBy: testPusherID},
			authorizer:     &fakeAuthorizer{allowed: map[string]bool{"token": true, "password": true}},
			wantData:       map[string]bool{"token": true, "password": true},
			wantAuthzCalls: 1,
		},
		{
			name:           "manual run by actor without secret_access strips secret values",
			execution:      &types.Execution{Event: enum.TriggerEventManual, CreatedBy: testPusherID},
			authorizer:     &fakeAuthorizer{},
			wantData:       map[string]bool{"token": false, "password": false},
			wantAuthzCalls: 1,
		},
		{
			name:           "nil execution keeps the secrets untouched",
			execution:      nil,
			authorizer:     &fakeAuthorizer{},
			wantData:       map[string]bool{"token": true, "password": true},
			wantAuthzCalls: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := testManager(t, tt.authorizer)
			in := testSecrets()

			got := m.secretsForExecution(context.Background(), testRepo(), tt.execution, in)

			if len(got) != len(in) {
				t.Fatalf("expected %d secrets, got %d", len(in), len(got))
			}
			for i, s := range got {
				// Identifiers and order must always survive so expression lookups resolve.
				if s.Identifier != in[i].Identifier {
					t.Errorf("secret %d: expected identifier %q, got %q", i, in[i].Identifier, s.Identifier)
				}
				wantData, ok := tt.wantData[s.Identifier]
				if !ok {
					t.Fatalf("test case misses an expectation for secret %q", s.Identifier)
				}
				if hasData := s.Data != ""; hasData != wantData {
					t.Errorf("secret %q: expected data present=%v, got data=%q", s.Identifier, wantData, s.Data)
				}
			}

			// The input must never be mutated, it is shared with the caller.
			for i, s := range testSecrets() {
				if in[i].Data != s.Data {
					t.Errorf("input secret %q was mutated: %q", s.Identifier, in[i].Data)
				}
			}

			if tt.authorizer.calls != tt.wantAuthzCalls {
				t.Errorf("expected %d authorization calls, got %d", tt.wantAuthzCalls, tt.authorizer.calls)
			}
		})
	}
}

func TestSecretsForExecutionChecksSecretAccessOfActorInParentSpace(t *testing.T) {
	authorizer := &fakeAuthorizer{allowed: map[string]bool{"token": true}}
	m := testManager(t, authorizer)

	m.secretsForExecution(
		context.Background(),
		testRepo(),
		&types.Execution{Event: enum.TriggerEventPush, CreatedBy: testPusherID},
		testSecrets(),
	)

	if authorizer.calls != 1 {
		t.Fatalf("expected exactly one CheckMany call, got %d", authorizer.calls)
	}
	if authorizer.gotSession == nil || authorizer.gotSession.Principal.ID != testPusherID {
		t.Fatalf("expected the check to be evaluated for principal %d, got %+v", testPusherID, authorizer.gotSession)
	}

	wantIdentifiers := []string{"token", "password"}
	if len(authorizer.gotChecks) != len(wantIdentifiers) {
		t.Fatalf("expected %d permission checks, got %d", len(wantIdentifiers), len(authorizer.gotChecks))
	}
	for i, check := range authorizer.gotChecks {
		if check.Scope.SpacePath != testSpacePath {
			t.Errorf("check %d: expected scope %q, got %q", i, testSpacePath, check.Scope.SpacePath)
		}
		if check.Resource.Type != enum.ResourceTypeSecret {
			t.Errorf("check %d: expected resource type %q, got %q", i, enum.ResourceTypeSecret, check.Resource.Type)
		}
		if check.Resource.Identifier != wantIdentifiers[i] {
			t.Errorf("check %d: expected identifier %q, got %q", i, wantIdentifiers[i], check.Resource.Identifier)
		}
		if check.Permission != enum.PermissionSecretAccess {
			t.Errorf("check %d: expected permission %q, got %q", i, enum.PermissionSecretAccess, check.Permission)
		}
	}
}

func TestSecretsForExecutionWithoutSecrets(t *testing.T) {
	for _, secrets := range [][]*types.Secret{nil, {}} {
		authorizer := &fakeAuthorizer{}
		m := testManager(t, authorizer)

		got := m.secretsForExecution(
			context.Background(),
			testRepo(),
			&types.Execution{Event: enum.TriggerEventPush, CreatedBy: testPusherID},
			secrets,
		)

		if len(got) != 0 {
			t.Fatalf("expected no secrets, got %d", len(got))
		}
		if authorizer.calls != 0 {
			t.Fatalf("expected no authorization calls, got %d", authorizer.calls)
		}
	}
}

func TestSecretsForExecutionPullRequestWithoutSecrets(t *testing.T) {
	m := testManager(t, &fakeAuthorizer{})

	got := m.secretsForExecution(
		context.Background(), testRepo(), &types.Execution{Event: enum.TriggerEventPullRequest}, nil,
	)
	if len(got) != 0 {
		t.Fatalf("expected no secrets, got %d", len(got))
	}
}

func TestSecretsForExecutionRepoWithoutPath(t *testing.T) {
	authorizer := &fakeAuthorizer{allowed: map[string]bool{"token": true, "password": true}}
	m := testManager(t, authorizer)

	got := m.secretsForExecution(
		context.Background(),
		&types.Repository{ID: 5, ParentID: 10, Path: ""},
		&types.Execution{Event: enum.TriggerEventPush, CreatedBy: testPusherID},
		testSecrets(),
	)

	for _, s := range got {
		if s.Data != "" {
			t.Errorf("secret %q: expected data to be withheld, got %q", s.Identifier, s.Data)
		}
	}
	if authorizer.calls != 0 {
		t.Errorf("expected no authorization calls, got %d", authorizer.calls)
	}
}

// TestSecretAccessIsNotPartOfContributorRole documents the premise of CODE-6962: contributors can push
// (which triggers executions) but must not be able to read secret values, while executors can.
func TestSecretAccessIsNotPartOfContributorRole(t *testing.T) {
	has := func(role enum.MembershipRole, permission enum.Permission) bool {
		return slices.Contains(role.Permissions(), permission)
	}

	if !has(enum.MembershipRoleContributor, enum.PermissionRepoPush) {
		t.Error("contributor is expected to be able to push")
	}
	if has(enum.MembershipRoleContributor, enum.PermissionSecretAccess) {
		t.Error("contributor must not have secret_access")
	}
	if has(enum.MembershipRoleContributor, enum.PermissionPipelineExecute) {
		t.Error("contributor must not have pipeline_execute")
	}
	if !has(enum.MembershipRoleExecutor, enum.PermissionSecretAccess) {
		t.Error("executor is expected to have secret_access")
	}
}

func TestWithholdSecretValues(t *testing.T) {
	in := testSecrets()

	t.Run("nil allowed withholds everything", func(t *testing.T) {
		for _, s := range withholdSecretValues(in, nil) {
			if s.Data != "" || s.Identifier == "" {
				t.Errorf("unexpected secret %+v", s)
			}
		}
	})

	t.Run("allowed secrets are kept", func(t *testing.T) {
		got := withholdSecretValues(in, []bool{false, true})
		if got[0].Data != "" || got[1].Data != "hunter2" {
			t.Errorf("unexpected data: %q, %q", got[0].Data, got[1].Data)
		}
	})

	t.Run("input is not mutated", func(t *testing.T) {
		if in[0].Data != "super-secret" || in[1].Data != "hunter2" {
			t.Errorf("input was mutated: %q, %q", in[0].Data, in[1].Data)
		}
	})
}
