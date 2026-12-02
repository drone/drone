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

package database_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestWebhookParentListUsesIndexes checks that the paged parent filter the webhook executor runs on every push is
// served by the parent indexes instead of a scan of the whole table.
func TestWebhookParentListUsesIndexes(t *testing.T) {
	db, teardown := setupDB(t)
	defer teardown()

	var steps []struct {
		ID      int    `db:"id"`
		Parent  int    `db:"parent"`
		NotUsed int    `db:"notused"`
		Detail  string `db:"detail"`
	}
	err := db.SelectContext(t.Context(), &steps, `EXPLAIN QUERY PLAN
		SELECT webhook_id FROM webhooks
		WHERE (webhook_repo_id = ? OR webhook_space_id = ? OR webhook_space_id = ?)
		ORDER BY webhook_id ASC LIMIT 100 OFFSET 100`, 1, 2, 3)
	require.NoError(t, err)

	plan := make([]string, 0, len(steps))
	for _, step := range steps {
		plan = append(plan, step.Detail)
	}

	joined := strings.Join(plan, "\n")
	require.Contains(t, joined, "webhooks_repo_id_webhook_id", "plan:\n%s", joined)
	require.Contains(t, joined, "webhooks_space_id_webhook_id", "plan:\n%s", joined)
}
