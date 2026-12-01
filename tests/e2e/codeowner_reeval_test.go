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

package e2e

// E2E coverage for CODE-6890 (re-evaluate code owner recommendations on each push).
//
// The server under test must run with GITNESS_PULLREQ_CODE_OWNER_REEVAL_ENABLED=true (strict mode).
// Enable with GITNESS_E2E_TEST_ENABLED=true, see reviewer_suggestions_test.go for the other settings.
// The re-evaluation runs asynchronously from the branch updated event, so assertions poll.

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type e2eCodeOwnerActivities struct {
	Type    string `json:"type"`
	Payload struct {
		CommitSHA string `json:"commit_sha"`
		Added     []struct {
			Owner struct {
				ID int64 `json:"id"`
			} `json:"owner"`
			Pattern string `json:"pattern"`
		} `json:"added"`
		Removed []struct {
			Owner struct {
				ID int64 `json:"id"`
			} `json:"owner"`
		} `json:"removed"`
	} `json:"payload"`
}

type e2eCodeOwnerFixture struct {
	client   *e2eClient
	repoRef  string
	prPath   string
	ownerID  int64
	ownerUID string
}

func setupCodeOwnerFixture(t *testing.T) *e2eCodeOwnerFixture {
	t.Helper()
	c := newE2EClient(t)

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	spaceRef := "e2e-co-space-" + suffix
	c.mustDo(http.MethodPost, "/spaces", map[string]any{"identifier": spaceRef}, http.StatusCreated, nil)
	t.Cleanup(func() { c.do(http.MethodDelete, "/spaces/"+spaceRef, nil) })

	uid := "e2e-co-owner-" + suffix
	email := uid + "@example.com"
	var owner struct {
		ID int64 `json:"id"`
	}
	c.mustDo(http.MethodPost, "/admin/users", map[string]any{
		"uid": uid, "email": email, "display_name": uid, "password": "Passw0rd!e2e-" + suffix,
	}, http.StatusCreated, &owner)
	t.Cleanup(func() { c.do(http.MethodDelete, "/admin/users/"+uid, nil) })

	repoID := "e2e-co-" + suffix
	repoRef := spaceRef + "/" + repoID
	c.mustDo(http.MethodPost, "/repos", map[string]any{
		"parent_ref": spaceRef, "identifier": repoID, "default_branch": "main", "readme": true,
	}, http.StatusCreated, nil)
	t.Cleanup(func() { c.do(http.MethodDelete, "/repos/"+repoRef, nil) })

	commit := func(branch, newBranch string, actions ...map[string]any) {
		body := map[string]any{"title": "change", "branch": branch, "actions": actions}
		if newBranch != "" {
			body["new_branch"] = newBranch
		}
		c.mustDo(http.MethodPost, "/repos/"+repoRef+"/+/commits", body, http.StatusOK, nil)
	}
	create := func(path, payload string) map[string]any {
		return map[string]any{"action": "CREATE", "path": path, "payload": payload, "encoding": "utf8"}
	}

	commit("main", "",
		create("CODEOWNERS", "package.json "+email+"\n"),
		create("package.json", "{}"),
	)
	commit("main", "feature", create("feature.txt", "hello"))

	var pr struct {
		Number int64 `json:"number"`
	}
	c.mustDo(http.MethodPost, "/repos/"+repoRef+"/+/pullreq", map[string]any{
		"title": "e2e code owner re-evaluation", "source_branch": "feature", "target_branch": "main",
	}, http.StatusCreated, &pr)

	return &e2eCodeOwnerFixture{
		client:   c,
		repoRef:  repoRef,
		prPath:   fmt.Sprintf("/repos/%s/+/pullreq/%d", repoRef, pr.Number),
		ownerID:  owner.ID,
		ownerUID: uid,
	}
}

func (f *e2eCodeOwnerFixture) push(action, path, payload string) {
	f.client.t.Helper()
	f.client.mustDo(http.MethodPost, "/repos/"+f.repoRef+"/+/commits", map[string]any{
		"title": action + " " + path, "branch": "feature",
		"actions": []map[string]any{{"action": action, "path": path, "payload": payload, "encoding": "utf8"}},
	}, http.StatusOK, nil)
}

func (f *e2eCodeOwnerFixture) activities() []e2eCodeOwnerActivities {
	f.client.t.Helper()
	var all []e2eCodeOwnerActivities
	f.client.mustDo(http.MethodGet, f.prPath+"/activities?type=code-owner-recommendations", nil, http.StatusOK, &all)
	var out []e2eCodeOwnerActivities
	for _, a := range all {
		if a.Type == "code-owner-recommendations" {
			out = append(out, a)
		}
	}
	return out
}

func (f *e2eCodeOwnerFixture) suggestions() *e2eListResponse {
	f.client.t.Helper()
	var out e2eListResponse
	f.client.mustDo(http.MethodGet, f.prPath+"/suggestions/reviewers", nil, http.StatusOK, &out)
	return &out
}

func (f *e2eCodeOwnerFixture) reviewerCount() int {
	f.client.t.Helper()
	var reviewers []struct {
		Reviewer struct {
			ID int64 `json:"id"`
		} `json:"reviewer"`
	}
	f.client.mustDo(http.MethodGet, f.prPath+"/reviewers", nil, http.StatusOK, &reviewers)
	return len(reviewers)
}

func TestE2ECodeOwnerReeval_RecommendsAndWithdrawsOnPush(t *testing.T) {
	f := setupCodeOwnerFixture(t)

	require.Empty(t, f.suggestions().Suggestions, "nothing owned is touched yet")
	reviewersBefore := f.reviewerCount()

	// Touch an owned file: the owner is recommended as required, once.
	f.push("UPDATE", "package.json", `{"name":"x"}`)
	require.Eventually(t, func() bool { return len(f.suggestions().Suggestions) == 1 },
		15*time.Second, 300*time.Millisecond, "owner should be recommended after the push")

	got := f.suggestions().Suggestions[0]
	assert.Equal(t, f.ownerID, got.Reviewer.ID)
	assert.Equal(t, "required", got.Kind)
	assert.Contains(t, got.Reason, "package.json")
	assert.NotEmpty(t, got.CommitSHA)

	acts := f.activities()
	require.Len(t, acts, 1, "one activity per push")
	require.Len(t, acts[0].Payload.Added, 1)
	assert.Equal(t, f.ownerID, acts[0].Payload.Added[0].Owner.ID)
	assert.Equal(t, "package.json", acts[0].Payload.Added[0].Pattern)
	assert.Empty(t, acts[0].Payload.Removed)

	assert.Equal(t, reviewersBefore, f.reviewerCount(), "nobody is auto-requested")

	// A push that doesn't change the owners adds no activity and keeps the recommendation.
	f.push("CREATE", "other.txt", "x")
	time.Sleep(2 * time.Second)
	assert.Len(t, f.suggestions().Suggestions, 1)
	assert.Len(t, f.activities(), 1)

	// Reverting the owned file removes the recommendation and records it.
	f.push("UPDATE", "package.json", `{}`)
	require.Eventually(t, func() bool { return len(f.suggestions().Suggestions) == 0 },
		15*time.Second, 300*time.Millisecond, "owner should be withdrawn once the file is unchanged")

	acts = f.activities()
	require.Len(t, acts, 2)
	require.Len(t, acts[1].Payload.Removed, 1)
	assert.Equal(t, f.ownerID, acts[1].Payload.Removed[0].Owner.ID)
	assert.Equal(t, reviewersBefore, f.reviewerCount(), "nobody is auto-requested")
}

// A manual suggestion for the same person is theirs: the re-evaluation must not overwrite or delete it.
func TestE2ECodeOwnerReeval_LeavesManualSuggestionsAlone(t *testing.T) {
	f := setupCodeOwnerFixture(t)

	f.client.mustDo(http.MethodPost, f.prPath+"/suggestions/reviewers/batch",
		map[string]any{"reviewer_ids": []int64{f.ownerID}}, http.StatusOK, nil)

	f.push("UPDATE", "package.json", `{"name":"x"}`)
	time.Sleep(3 * time.Second)

	list := f.suggestions()
	require.Len(t, list.Suggestions, 1)
	assert.Equal(t, "optional", list.Suggestions[0].Kind, "the manual row stays as it was")
	assert.Empty(t, f.activities(), "the owner was already suggested, so nothing is new")

	// The owner no longer applies: the manual row must survive.
	f.push("UPDATE", "package.json", `{}`)
	time.Sleep(3 * time.Second)
	assert.Len(t, f.suggestions().Suggestions, 1)
}

// A dismissed recommendation stays dismissed while the owner applies and comes back once the owner
// stopped applying and applies again.
func TestE2ECodeOwnerReeval_DismissedRecommendationStaysDismissed(t *testing.T) {
	f := setupCodeOwnerFixture(t)
	ownerPath := fmt.Sprintf("%s/suggestions/reviewers/%d", f.prPath, f.ownerID)

	f.push("UPDATE", "package.json", `{"name":"x"}`)
	require.Eventually(t, func() bool { return len(f.suggestions().Suggestions) == 1 },
		15*time.Second, 300*time.Millisecond, "owner should be recommended after the push")

	f.client.mustDo(http.MethodDelete, ownerPath, nil, http.StatusNoContent, nil)
	require.Empty(t, f.suggestions().Suggestions)

	// Another push while the owner still applies must not bring the recommendation back.
	f.push("CREATE", "other.txt", "x")
	time.Sleep(3 * time.Second)
	assert.Empty(t, f.suggestions().Suggestions, "dismissed recommendation must not return")
	assert.Len(t, f.activities(), 1, "no new activity for a dismissed owner")

	// Once the owner stops applying and applies again, the recommendation is back.
	f.push("UPDATE", "package.json", `{}`)
	time.Sleep(3 * time.Second)
	f.push("UPDATE", "package.json", `{"name":"y"}`)
	require.Eventually(t, func() bool { return len(f.suggestions().Suggestions) == 1 },
		15*time.Second, 300*time.Millisecond, "owner should be recommended again")
}
