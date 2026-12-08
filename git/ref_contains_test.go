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

package git

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestListBranchesAndTagsContainsPointsAt verifies the Contains / PointsAt filters
// flow from ListBranches / ListCommitTags down into git for-each-ref.
//
// Repo layout (bare):
//
//	refs/heads/main -> c1
//	refs/heads/base -> c0   (c1's parent)
//	refs/tags/v1    -> c1
func TestListBranchesAndTagsContainsPointsAt(t *testing.T) {
	requireGit(t)

	s, root := newTestService(t)
	ctx := context.Background()

	const uid = "containsrefs"
	repoPath := getFullPathForRepo(root, uid)
	require.NoError(t, os.MkdirAll(repoPath, 0o700))
	runGit(t, repoPath, "init", "--bare", "-q")

	tree := runGit(t, repoPath, "hash-object", "-t", "tree", "-w", "/dev/null")
	commitTree := func(msg string, parents ...string) string {
		args := []string{"-c", "user.name=t", "-c", "user.email=t@t", "commit-tree", tree, "-m", msg}
		for _, p := range parents {
			args = append(args, "-p", p)
		}
		return runGit(t, repoPath, args...)
	}

	c0 := commitTree("c0")
	c1 := commitTree("c1", c0)
	runGit(t, repoPath, "update-ref", "refs/heads/main", c1)
	runGit(t, repoPath, "update-ref", "refs/heads/base", c0)
	runGit(t, repoPath, "update-ref", "refs/tags/v1", c1)

	branchNames := func(params *ListBranchesParams) []string {
		params.ReadParams = ReadParams{RepoUID: uid}
		out, err := s.ListBranches(ctx, params)
		require.NoError(t, err)
		names := make([]string, len(out.Branches))
		for i := range out.Branches {
			names[i] = out.Branches[i].Name
		}
		return names
	}
	tagNames := func(params *ListCommitTagsParams) []string {
		params.ReadParams = ReadParams{RepoUID: uid}
		out, err := s.ListCommitTags(ctx, params)
		require.NoError(t, err)
		names := make([]string, len(out.Tags))
		for i := range out.Tags {
			names[i] = out.Tags[i].Name
		}
		return names
	}

	t.Run("branches contains root commit", func(t *testing.T) {
		require.ElementsMatch(t, []string{"base", "main"}, branchNames(&ListBranchesParams{Contains: c0}))
	})
	t.Run("branches contains tip commit", func(t *testing.T) {
		require.Equal(t, []string{"main"}, branchNames(&ListBranchesParams{Contains: c1}))
	})
	t.Run("branches points at", func(t *testing.T) {
		require.Equal(t, []string{"base"}, branchNames(&ListBranchesParams{PointsAt: c0}))
		require.Equal(t, []string{"main"}, branchNames(&ListBranchesParams{PointsAt: c1}))
	})

	t.Run("tags contains root commit", func(t *testing.T) {
		require.Equal(t, []string{"v1"}, tagNames(&ListCommitTagsParams{Contains: c0}))
	})
	t.Run("tags points at", func(t *testing.T) {
		require.Empty(t, tagNames(&ListCommitTagsParams{PointsAt: c0}))
		require.Equal(t, []string{"v1"}, tagNames(&ListCommitTagsParams{PointsAt: c1}))
	})
}
