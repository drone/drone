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

package importer

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type repoContextKey struct{}

func TestEnrichRepoContextLeavesTheContextUnchangedByDefault(t *testing.T) {
	ctx := context.WithValue(context.Background(), repoContextKey{}, "keep")

	got := EnrichRepoContext(ctx, "acc/org/proj/repo")

	require.Equal(t, "keep", got.Value(repoContextKey{}))
}

func TestEnrichRepoContextUsesTheInstalledEnricher(t *testing.T) {
	SetRepoContextEnricher(func(ctx context.Context, repoPath string) context.Context {
		return context.WithValue(ctx, repoContextKey{}, repoPath)
	})
	t.Cleanup(func() { SetRepoContextEnricher(nil) })

	got := EnrichRepoContext(context.Background(), "acc/org/proj/repo")

	require.Equal(t, "acc/org/proj/repo", got.Value(repoContextKey{}))
}

func TestEnrichRepoContextIgnoresAnEmptyPath(t *testing.T) {
	SetRepoContextEnricher(func(ctx context.Context, repoPath string) context.Context {
		return context.WithValue(ctx, repoContextKey{}, repoPath)
	})
	t.Cleanup(func() { SetRepoContextEnricher(nil) })

	got := EnrichRepoContext(context.Background(), "")

	require.Nil(t, got.Value(repoContextKey{}))
}
