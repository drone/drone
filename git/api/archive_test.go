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
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/harness/gitness/errors"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestArchive_UnknownTreeish asserts that archiving a missing revision returns NotFound.
func TestArchive_UnknownTreeish(t *testing.T) {
	requireGit(t)

	emptyRepoPath := t.TempDir()
	out, err := exec.CommandContext(t.Context(), "git", "init", "--initial-branch", "main", emptyRepoPath).
		CombinedOutput()
	require.NoErrorf(t, err, "git init failed: %s", out)

	repoPath := initRepoWithCommit(t)

	tests := []struct {
		name     string
		repoPath string
		treeish  string
	}{
		{name: "HEAD in empty repo", repoPath: emptyRepoPath, treeish: "HEAD"},
		{name: "branch in empty repo", repoPath: emptyRepoPath, treeish: "refs/heads/main"},
		{name: "unknown branch", repoPath: repoPath, treeish: "refs/heads/does-not-exist"},
		{name: "unknown short name", repoPath: repoPath, treeish: "does-not-exist"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params := ArchiveParams{Format: ArchiveFormatTar, Treeish: tt.treeish}
			err := (&Git{}).Archive(t.Context(), tt.repoPath, params, &bytes.Buffer{})
			require.Error(t, err)
			assert.True(t, errors.IsNotFound(err), "expected not found, got: %v", err)
		})
	}
}

func TestArchive_ExistingTreeish(t *testing.T) {
	requireGit(t)

	repoPath := initRepoWithCommit(t)
	_, err := os.Stat(repoPath)
	require.NoError(t, err)

	buf := &bytes.Buffer{}
	params := ArchiveParams{Format: ArchiveFormatTar, Treeish: "HEAD"}
	require.NoError(t, (&Git{}).Archive(t.Context(), repoPath, params, buf))
	assert.NotZero(t, buf.Len())
}

// TestArchive_ClientErrors asserts that client-caused git failures are typed 4xx errors rather than internal errors.
func TestArchive_ClientErrors(t *testing.T) {
	requireGit(t)

	repoPath := initRepoWithCommit(t)
	blob := runGit(t, repoPath, "rev-parse", "HEAD:a.txt")
	runGit(t, repoPath, "tag", "-a", "-m", "x", "blobtag", blob)

	tests := []struct {
		name    string
		treeish string
		paths   []string
		check   func(error) bool
	}{
		{name: "blob sha", treeish: blob, check: errors.IsInvalidArgument},
		{name: "tag pointing to blob", treeish: "blobtag", check: errors.IsInvalidArgument},
		{name: "missing object sha", treeish: strings.Repeat("0", 40), check: errors.IsNotFound},
		{name: "path not in tree", treeish: "HEAD", paths: []string{"nope"}, check: errors.IsNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params := ArchiveParams{Format: ArchiveFormatTar, Treeish: tt.treeish, Paths: tt.paths}
			err := (&Git{}).Archive(t.Context(), repoPath, params, &bytes.Buffer{})
			require.Error(t, err)
			assert.True(t, tt.check(err), "unexpected error type: %v", err)
		})
	}
}

// TestArchive_MissingTreeObjectStaysInternal asserts that a repository missing the tree of an otherwise
// valid commit keeps returning an internal error. Git reports it with the same "not a tree object"
// message as an unarchivable treeish, but classifying it as a 4xx would stop githa from failing over
// to another replica and would hide the corruption from 5xx alerting.
func TestArchive_MissingTreeObjectStaysInternal(t *testing.T) {
	requireGit(t)

	repoPath := initRepoWithCommit(t)
	treeSHA := runGit(t, repoPath, "rev-parse", "HEAD^{tree}")
	treeObject := filepath.Join(repoPath, ".git", "objects", treeSHA[:2], treeSHA[2:])
	require.NoError(t, os.Remove(treeObject), "the tree object has to be loose for this test to corrupt it")

	params := ArchiveParams{Format: ArchiveFormatTar, Treeish: "HEAD"}
	err := (&Git{}).Archive(t.Context(), repoPath, params, &bytes.Buffer{})
	require.Error(t, err)
	assert.False(t, errors.IsInvalidArgument(err), "corruption must not be reported as bad request: %v", err)
	assert.False(t, errors.IsNotFound(err), "corruption must not be reported as not found: %v", err)
}
