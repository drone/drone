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

package pullreq

import (
	"context"
	"errors"
	"fmt"

	apiauth "github.com/harness/gitness/app/api/auth"
	"github.com/harness/gitness/app/auth"
	"github.com/harness/gitness/app/auth/authz"
	"github.com/harness/gitness/app/store"
	gitness_store "github.com/harness/gitness/store"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"
)

// authzCodeOwnerAccess checks the review permission of a principal with the authorizer, the same way
// the suggestion API does.
type authzCodeOwnerAccess struct {
	authorizer     authz.Authorizer
	principalStore store.PrincipalStore
}

// NewAuthzCodeOwnerAccess returns the access checker backed by the authorizer.
func NewAuthzCodeOwnerAccess(authorizer authz.Authorizer, principalStore store.PrincipalStore) CodeOwnerAccessChecker {
	return &authzCodeOwnerAccess{authorizer: authorizer, principalStore: principalStore}
}

func (a *authzCodeOwnerAccess) CanReview(
	ctx context.Context, repo *types.RepositoryCore, principalID int64,
) (bool, error) {
	principal, err := a.principalStore.Find(ctx, principalID)
	if errors.Is(err, gitness_store.ErrResourceNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to find principal: %w", err)
	}

	err = apiauth.CheckRepo(ctx, a.authorizer, &auth.Session{Principal: *principal}, repo, enum.PermissionRepoReview)
	if err != nil && !apiauth.IsNoAccess(err) {
		return false, fmt.Errorf("failed to check review access: %w", err)
	}
	return err == nil, nil
}

// noopCodeOwnerContextEnricher leaves the context as it is.
type noopCodeOwnerContextEnricher struct{}

// NewNoopCodeOwnerContextEnricher returns the enricher for hosts whose owner resolution needs nothing from
// the request.
func NewNoopCodeOwnerContextEnricher() CodeOwnerContextEnricher {
	return noopCodeOwnerContextEnricher{}
}

func (noopCodeOwnerContextEnricher) Enrich(ctx context.Context, _ *types.RepositoryCore) (context.Context, error) {
	return ctx, nil
}
