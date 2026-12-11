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
	"sync/atomic"
)

// RepoContextEnricher attaches host-specific request state to a background git call.
// Import and sync jobs run on the scheduler context, which does not carry the call
// that enqueued them. Hosts that route git by the account on the request install an
// enricher so those jobs still present the repository's account.
type RepoContextEnricher func(ctx context.Context, repoPath string) context.Context

// enrichRepoContext holds the installed enricher. The open-source default leaves the
// context unchanged.
var enrichRepoContext atomic.Value

func init() {
	SetRepoContextEnricher(nil)
}

// SetRepoContextEnricher installs the enricher used by background import and sync jobs.
// A nil enricher restores the default, which leaves the context unchanged.
// The last call wins. Call it once at process start.
func SetRepoContextEnricher(enrich RepoContextEnricher) {
	if enrich == nil {
		enrich = func(ctx context.Context, _ string) context.Context { return ctx }
	}
	enrichRepoContext.Store(enrich)
}

// EnrichRepoContext applies the installed enricher. An empty path leaves the context unchanged.
func EnrichRepoContext(ctx context.Context, repoPath string) context.Context {
	if repoPath == "" {
		return ctx
	}
	enrich, _ := enrichRepoContext.Load().(RepoContextEnricher)
	if enrich == nil {
		return ctx
	}
	return enrich(ctx, repoPath)
}
