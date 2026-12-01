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

package codeowners

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/harness/gitness/app/services/usergroup"
	"github.com/harness/gitness/app/store"
	"github.com/harness/gitness/git"
	gitness_store "github.com/harness/gitness/store"
	"github.com/harness/gitness/types"
)

// diffStubGit serves the CODEOWNERS file and a fixed diff.
type diffStubGit struct {
	stubGit
	files []string
}

func (s *diffStubGit) DiffFileNames(_ context.Context, _ *git.DiffParams) (git.DiffFileNamesOutput, error) {
	return git.DiffFileNamesOutput{Files: s.files}, nil
}

type erroringGroupResolver struct{ err error }

func (r *erroringGroupResolver) Resolve(context.Context, string) (*types.UserGroup, error) {
	return nil, r.err
}

// erroringPrincipalStore fails every email lookup.
type erroringPrincipalStore struct {
	store.PrincipalStore
	err error
}

func (s *erroringPrincipalStore) FindByEmail(_ context.Context, _ string) (*types.Principal, error) {
	return nil, s.err
}

func newEvaluateService(content string, principals store.PrincipalStore, resolver usergroup.Resolver) *Service {
	return &Service{
		git: &diffStubGit{
			stubGit: stubGit{
				treeNode: &git.GetTreeNodeOutput{
					Node: git.TreeNode{Mode: git.TreeNodeModeFile, SHA: "sha", Path: "CODEOWNERS"},
				},
				blob: &git.GetBlobOutput{
					Size:    int64(len(content)),
					Content: io.NopCloser(strings.NewReader(content)),
				},
			},
			files: []string{"main.go"},
		},
		config:            Config{FilePaths: []string{"CODEOWNERS"}},
		principalStore:    principals,
		userGroupResolver: resolver,
	}
}

func evaluate(t *testing.T, s *Service) *Evaluation {
	t.Helper()
	eval, err := s.Evaluate(
		context.Background(),
		&types.RepositoryCore{GitUID: "uid", DefaultBranch: "main"},
		&types.PullReq{TargetBranch: "main", MergeBaseSHA: "base", SourceSHA: "head"},
		nil,
	)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	return eval
}

// A code owner that could not be resolved for a transient reason must not look like "no owner".
func TestService_Evaluate_ReportsAnIncompleteEvaluation(t *testing.T) {
	tests := []struct {
		name       string
		content    string
		principals store.PrincipalStore
		resolver   usergroup.Resolver
		want       bool
	}{
		{
			name:       "user group resolution fails",
			content:    "* @sec",
			principals: &erroringPrincipalStore{},
			resolver:   &erroringGroupResolver{err: errors.New("no harness context")},
			want:       true,
		},
		{
			name:       "user lookup fails",
			content:    "* alice@x.io",
			principals: &erroringPrincipalStore{err: errors.New("db down")},
			resolver:   &erroringGroupResolver{},
			want:       true,
		},
		{
			name:       "unknown user group is simply not an owner",
			content:    "* @sec",
			principals: &erroringPrincipalStore{},
			resolver:   &erroringGroupResolver{err: usergroup.ErrNotFound},
			want:       false,
		},
		{
			name:       "unknown user is simply not an owner",
			content:    "* alice@x.io",
			principals: &erroringPrincipalStore{err: gitness_store.ErrResourceNotFound},
			resolver:   &erroringGroupResolver{},
			want:       false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := evaluate(t, newEvaluateService(tt.content, tt.principals, tt.resolver))

			if got.Incomplete != tt.want {
				t.Errorf("Evaluation.Incomplete = %v, want %v", got.Incomplete, tt.want)
			}
			if len(got.EvaluationEntries) != 0 {
				t.Errorf("no owner could be resolved, got entries %+v", got.EvaluationEntries)
			}
		})
	}
}
