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

package label

import (
	"context"

	"github.com/harness/gitness/app/paths"
	"github.com/harness/gitness/audit"
	"github.com/harness/gitness/types"

	"github.com/rs/zerolog/log"
)

// AuditOption configures how a label mutation is audited. Without one, nothing is audited.
type AuditOption func(*auditScope)

type auditScope struct {
	principal    types.Principal
	resourceType audit.ResourceType
	identifier   string
	spacePath    string
}

// WithRepoAudit audits the mutation as a repository settings change.
func WithRepoAudit(principal types.Principal, repo *types.RepositoryCore) AuditOption {
	return func(a *auditScope) {
		*a = auditScope{
			principal:    principal,
			resourceType: audit.ResourceTypeRepositorySettings,
			identifier:   repo.Identifier,
			spacePath:    paths.Parent(repo.Path),
		}
	}
}

// WithSpaceAudit audits the mutation as a space settings change.
func WithSpaceAudit(principal types.Principal, space *types.SpaceCore) AuditOption {
	return func(a *auditScope) {
		*a = auditScope{
			principal:    principal,
			resourceType: audit.ResourceTypeSpaceSettings,
			identifier:   space.Identifier,
			spacePath:    space.Path,
		}
	}
}

// logAudit is best-effort: failures are logged and never returned.
func (s *Service) logAudit(
	ctx context.Context,
	opts []AuditOption,
	action audit.Action,
	labelKey, value string,
	oldObj, newObj any,
) {
	if s.auditService == nil || len(opts) == 0 {
		return
	}
	var scope auditScope
	for _, o := range opts {
		o(&scope)
	}
	if scope.identifier == "" {
		return
	}

	kv := []string{"settings_type", "label", "label_key", labelKey}
	if value != "" {
		kv = append(kv, "label_value", value)
	}
	auditOpts := []audit.Option{}
	if oldObj != nil {
		auditOpts = append(auditOpts, audit.WithOldObject(oldObj))
	}
	if newObj != nil {
		auditOpts = append(auditOpts, audit.WithNewObject(newObj))
	}

	err := s.auditService.Log(ctx,
		scope.principal,
		audit.NewResource(scope.resourceType, scope.identifier, kv...),
		action,
		scope.spacePath,
		auditOpts...,
	)
	if err != nil {
		log.Ctx(ctx).Warn().Err(err).
			Str("label.key", labelKey).
			Msg("failed to insert audit log for label operation")
	}
}
