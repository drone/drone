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

package types_test

import (
	"encoding/json"
	"testing"

	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"
)

// The payload factory registration is what lets the PR timeline decode this activity type.
func TestCodeOwnerRecommendationsPayloadIsRegistered(t *testing.T) {
	t.Parallel()

	if _, ok := enum.PullReqActivityTypeCodeOwnerRecommendations.Sanitize(); !ok {
		t.Fatal("activity type is not registered in the enum list")
	}

	in := &types.PullRequestActivityPayloadCodeOwnerRecommendations{
		CommitSHA: "abc",
		Added: []types.CodeOwnerRecommendationChange{
			{Owner: types.PrincipalInfo{ID: 5, UID: "sec"}, Pattern: "package.json", Kind: enum.ReviewerSuggestionKindRequired},
		},
		Removed: []types.CodeOwnerRecommendationChange{
			{Owner: types.PrincipalInfo{ID: 6, UID: "docs"}, Pattern: "*.md"},
		},
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}

	activity := &types.PullReqActivity{
		Type:       enum.PullReqActivityTypeCodeOwnerRecommendations,
		Kind:       enum.PullReqActivityKindSystem,
		PayloadRaw: raw,
	}
	payload, err := activity.GetPayload()
	if err != nil {
		t.Fatalf("payload is not registered in allPullReqActivityPayloads: %v", err)
	}
	got, ok := payload.(*types.PullRequestActivityPayloadCodeOwnerRecommendations)
	if !ok {
		t.Fatalf("unexpected payload type %T", payload)
	}
	if got.CommitSHA != "abc" || len(got.Added) != 1 || len(got.Removed) != 1 ||
		got.Added[0].Owner.UID != "sec" || got.Added[0].Pattern != "package.json" ||
		got.Removed[0].Owner.UID != "docs" {
		t.Errorf("round-trip mismatch: %+v", got)
	}
	if got.ActivityType() != enum.PullReqActivityTypeCodeOwnerRecommendations {
		t.Errorf("unexpected ActivityType %q", got.ActivityType())
	}
}
