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
	"fmt"

	"github.com/harness/gitness/app/auth"
	labelsvc "github.com/harness/gitness/app/services/label"
	"github.com/harness/gitness/types/enum"
)

// DeleteLabelValue deletes a label value for the specified repository.
func (c *Controller) DeleteLabelValue(
	ctx context.Context,
	session *auth.Session,
	repoRef string,
	key string,
	value string,
) error {
	repo, err := c.getRepoCheckAccess(ctx, session, repoRef, enum.PermissionRepoEdit)
	if err != nil {
		return fmt.Errorf("failed to acquire access to repo: %w", err)
	}

	if err := c.labelSvc.DeleteValue(
		ctx, nil, &repo.ID, key, value,
		labelsvc.WithRepoAudit(session.Principal, repo),
	); err != nil {
		return fmt.Errorf("failed to delete repo label value: %w", err)
	}

	return nil
}
