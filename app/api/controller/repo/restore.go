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
	"database/sql"
	"fmt"

	apiauth "github.com/harness/gitness/app/api/auth"
	"github.com/harness/gitness/app/api/controller/limiter"
	"github.com/harness/gitness/app/api/usererror"
	"github.com/harness/gitness/app/auth"
	repoevents "github.com/harness/gitness/app/events/repo"
	"github.com/harness/gitness/app/paths"
	"github.com/harness/gitness/audit"
	"github.com/harness/gitness/errors"
	"github.com/harness/gitness/store"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"

	"github.com/rs/zerolog/log"
)

type RestoreInput struct {
	NewIdentifier *string `json:"new_identifier,omitempty"`
	NewParentRef  *string `json:"new_parent_ref,omitempty"`
}

func (c *Controller) Restore(
	ctx context.Context,
	session *auth.Session,
	repoRef string,
	deletedAt int64,
	in *RestoreInput,
) (*RepositoryOutput, error) {
	repo, err := c.repoFinder.FindDeletedByRef(ctx, repoRef, deletedAt)
	if err != nil {
		return nil, fmt.Errorf("failed to find repository: %w", err)
	}

	if err = apiauth.CheckRepo(ctx, c.authorizer, session, repo.Core(), enum.PermissionRepoCreate); err != nil {
		return nil, fmt.Errorf("access check failed: %w", err)
	}

	if err = c.repoCheck.LifecycleRestriction(ctx, session, repo.Core()); err != nil {
		return nil, err
	}

	if repo.Deleted == nil {
		return nil, usererror.BadRequest("Cannot restore a repo that hasn't been deleted")
	}

	parentID := repo.ParentID
	if in.NewParentRef != nil {
		space, err := c.spaceStore.FindByRef(ctx, *in.NewParentRef)
		if errors.Is(err, store.ErrResourceNotFound) {
			return nil, usererror.BadRequest("The provided new parent ref wasn't found.")
		}
		if err != nil {
			return nil, fmt.Errorf("failed to find the parent ref '%s': %w", *in.NewParentRef, err)
		}

		parentID = space.ID
	}

	out, err := c.RestoreNoAuth(ctx, session, repo, in.NewIdentifier, parentID)
	if err != nil {
		return nil, err
	}

	err = c.auditService.Log(ctx,
		session.Principal,
		audit.NewResource(audit.ResourceTypeRepository, out.Identifier),
		audit.ActionRestored,
		paths.Parent(out.Path),
		audit.WithOldObject(audit.RepositoryObject{Repository: *repo}),
		audit.WithNewObject(audit.RepositoryObject{Repository: out.Repository, IsPublic: out.IsPublic}),
	)
	if err != nil {
		log.Ctx(ctx).Warn().Msgf("failed to insert audit log for restore repository operation: %s", err)
	}

	return out, nil
}

func (c *Controller) RestoreNoAuth(
	ctx context.Context,
	session *auth.Session,
	repo *types.Repository,
	newIdentifier *string,
	newParentID int64,
) (*RepositoryOutput, error) {
	repo, err := c.RestoreNoEventNoAuth(ctx, repo, newIdentifier, newParentID)
	if err != nil {
		return nil, err
	}

	c.ReportRestored(ctx, session, repo)

	// Repos restored as private since public access data has been deleted upon deletion.
	repoOutput, err := GetRepoOutputWithAccess(ctx, c.repoFinder, false, repo)
	if err != nil {
		return nil, fmt.Errorf("failed to get repo output: %w", err)
	}

	return repoOutput, nil
}

// RestoreNoEventNoAuth restores the repository without reporting the restored event. A caller that restores inside
// its own transaction must call ReportRestored only after that transaction commits, because events cannot be rolled
// back.
func (c *Controller) RestoreNoEventNoAuth(
	ctx context.Context,
	repo *types.Repository,
	newIdentifier *string,
	newParentID int64,
) (*types.Repository, error) {
	var err error
	err = c.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := c.resourceLimiter.RepoCount(ctx, newParentID, 1); err != nil {
			return fmt.Errorf("resource limit exceeded: %w", limiter.ErrMaxNumReposReached)
		}

		// A restore brings the repository's storage back, so a space that is over an
		// enforced storage limit takes no restore either.
		if err := limiter.RejectIfStorageOverLimit(ctx, c.resourceLimiter, newParentID); err != nil {
			return err
		}

		repo, err = c.repoStore.Restore(ctx, repo, newIdentifier, &newParentID)
		if err != nil {
			return fmt.Errorf("failed to restore the repo: %w", err)
		}

		return nil
	}, sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return nil, fmt.Errorf("failed to restore the repo: %w", err)
	}

	return repo, nil
}

// ReportRestored reports the restored event for a repository whose restore has been committed.
func (c *Controller) ReportRestored(ctx context.Context, session *auth.Session, repo *types.Repository) {
	c.eventReporter.Restored(ctx, &repoevents.RestoredPayload{
		Base:          eventBase(repo.Core(), &session.Principal),
		RepoPath:      repo.Path,
		DefaultBranch: repo.DefaultBranch,
		IsEmpty:       repo.IsEmpty,
	})
}
