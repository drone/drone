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

package api

import (
	"testing"

	"github.com/harness/gitness/errors"

	"github.com/stretchr/testify/require"
)

// TestWalkReferencesContainsAndPointsAt verifies that the Contains and PointsAt
// options translate into `git for-each-ref --contains` / `--points-at` and filter
// the walked references accordingly.
//
// Repo layout:
//
//	main:  c0 ── c2        (tag v1 at c2)
//	feat:  c0 ── c1
func TestWalkReferencesContainsAndPointsAt(t *testing.T) {
	requireGit(t)
	g := &Git{}

	repo := initRepoWithCommit(t) // c0 on main
	c0 := runGit(t, repo, "rev-parse", "HEAD")

	runGit(t, repo, "checkout", "-q", "-b", "feat")
	c1 := commitFile(t, repo, "b.txt", "b\n", "feat commit")

	runGit(t, repo, "checkout", "-q", "main")
	c2 := commitFile(t, repo, "c.txt", "c\n", "main commit")
	runGit(t, repo, "tag", "v1") // lightweight tag pointing at c2

	collect := func(opts *WalkReferencesOptions) []string {
		var names []string
		err := g.WalkReferences(t.Context(), repo, func(e WalkReferencesEntry) error {
			names = append(names, e[GitReferenceFieldRefName])
			return nil
		}, opts)
		require.NoError(t, err)
		return names
	}

	heads := []string{"refs/heads"}
	tags := []string{"refs/tags"}

	t.Run("contains root commit lists all branches", func(t *testing.T) {
		require.Equal(t,
			[]string{"refs/heads/feat", "refs/heads/main"},
			collect(&WalkReferencesOptions{Patterns: heads, Contains: c0}))
	})
	t.Run("contains feature-only commit lists only feature branch", func(t *testing.T) {
		require.Equal(t,
			[]string{"refs/heads/feat"},
			collect(&WalkReferencesOptions{Patterns: heads, Contains: c1}))
	})
	t.Run("contains main-tip commit excludes feature branch", func(t *testing.T) {
		require.Equal(t,
			[]string{"refs/heads/main"},
			collect(&WalkReferencesOptions{Patterns: heads, Contains: c2}))
	})
	t.Run("contains on tags", func(t *testing.T) {
		require.Equal(t,
			[]string{"refs/tags/v1"},
			collect(&WalkReferencesOptions{Patterns: tags, Contains: c0}))
		require.Empty(t,
			collect(&WalkReferencesOptions{Patterns: tags, Contains: c1}))
	})

	t.Run("points-at tip commit matches branch", func(t *testing.T) {
		require.Equal(t,
			[]string{"refs/heads/main"},
			collect(&WalkReferencesOptions{Patterns: heads, PointsAt: c2}))
		require.Equal(t,
			[]string{"refs/heads/feat"},
			collect(&WalkReferencesOptions{Patterns: heads, PointsAt: c1}))
	})
	t.Run("points-at non-tip commit matches nothing", func(t *testing.T) {
		require.Empty(t,
			collect(&WalkReferencesOptions{Patterns: heads, PointsAt: c0}))
	})
	t.Run("points-at on tags", func(t *testing.T) {
		require.Equal(t,
			[]string{"refs/tags/v1"},
			collect(&WalkReferencesOptions{Patterns: tags, PointsAt: c2}))
		require.Empty(t,
			collect(&WalkReferencesOptions{Patterns: tags, PointsAt: c0}))
	})

	// A symbolic revision (branch/tag name) is accepted and resolved to its commit
	// before filtering, so it yields the same result as passing that commit SHA.
	// This also guards the validate-vs-filter consistency: the resolved object is
	// exactly the object handed to git for-each-ref.
	t.Run("symbolic revision resolves to its commit", func(t *testing.T) {
		require.Equal(t,
			collect(&WalkReferencesOptions{Patterns: heads, Contains: c2}),
			collect(&WalkReferencesOptions{Patterns: heads, Contains: "main"}))
		require.Equal(t,
			collect(&WalkReferencesOptions{Patterns: heads, PointsAt: c1}),
			collect(&WalkReferencesOptions{Patterns: heads, PointsAt: "feat"}))
	})

	// An unknown or malformed revision must be rejected up-front with
	// InvalidArgument rather than silently matching nothing.
	walkErr := func(opts *WalkReferencesOptions) error {
		return g.WalkReferences(t.Context(), repo, func(WalkReferencesEntry) error { return nil }, opts)
	}
	t.Run("non-existent commit is rejected", func(t *testing.T) {
		err := walkErr(&WalkReferencesOptions{
			Patterns: heads,
			Contains: "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef",
		})
		require.Error(t, err)
		require.True(t, errors.IsInvalidArgument(err), "want InvalidArgument, got %v", err)
	})
	t.Run("malformed sha is rejected", func(t *testing.T) {
		err := walkErr(&WalkReferencesOptions{Patterns: heads, PointsAt: "not-a-sha"})
		require.Error(t, err)
		require.True(t, errors.IsInvalidArgument(err), "want InvalidArgument, got %v", err)
	})
	// A dash-prefixed value fails in the command builder (rejected as a flag),
	// NOT with git's "ambiguous argument" error, so it exercises the non-ambiguous
	// ResolveRev path which must still map to InvalidArgument (not Internal/5xx).
	t.Run("dash-prefixed value is rejected as InvalidArgument", func(t *testing.T) {
		err := walkErr(&WalkReferencesOptions{Patterns: heads, Contains: "-x"})
		require.Error(t, err)
		require.True(t, errors.IsInvalidArgument(err), "want InvalidArgument, got %v", err)
	})
}
