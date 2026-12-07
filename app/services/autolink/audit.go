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
	"strconv"

	"github.com/harness/gitness/app/paths"
	"github.com/harness/gitness/audit"
	"github.com/harness/gitness/types"

	"github.com/rs/zerolog/log"
)

// logAudit is best-effort: failures are logged and never returned.
func (s *Service) logAudit(
	ctx context.Context,
	principal types.Principal,
	scope Scope,
	action audit.Action,
	oldLink, newLink *types.AutoLink,
) {
	if s.auditService == nil {
		return
	}

	rtype, identifier, spacePath, err := s.auditTarget(ctx, scope)
	if err != nil {
		log.Ctx(ctx).Warn().Err(err).Msg("failed to resolve scope for autolink audit log")
		return
	}

	id := int64(0)
	opts := []audit.Option{}
	if oldLink != nil {
		id = oldLink.ID
		opts = append(opts, audit.WithOldObject(oldLink))
	}
	if newLink != nil {
		id = newLink.ID
		opts = append(opts, audit.WithNewObject(newLink))
	}

	err = s.auditService.Log(ctx,
		principal,
		audit.NewResource(rtype, identifier,
			"settings_type", "autolink",
			"autolink_id", strconv.FormatInt(id, 10)),
		action,
		spacePath,
		opts...,
	)
	if err != nil {
		log.Ctx(ctx).Warn().Err(err).Msgf("failed to insert audit log for autolink %s operation", action)
	}
}

func (s *Service) auditTarget(
	ctx context.Context,
	scope Scope,
) (audit.ResourceType, string, string, error) {
	if scope.RepoID != nil {
		repo, err := s.repoStore.Find(ctx, *scope.RepoID)
		if err != nil {
			return "", "", "", err
		}
		return audit.ResourceTypeRepositorySettings, repo.Identifier, paths.Parent(repo.Path), nil
	}

	if scope.SpaceID == nil {
		return "", "", "", errors.New("autolink scope has neither repo nor space")
	}

	space, err := s.spaceStore.Find(ctx, *scope.SpaceID)
	if err != nil {
		return "", "", "", err
	}
	return audit.ResourceTypeSpaceSettings, space.Identifier, space.Path, nil
}
