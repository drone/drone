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

package openapi

import (
	"testing"
)

// TestGenerate builds the full OpenAPI specification. It exercises every
// per-area registration helper (spaceOperations, repoOperations, ...), which
// is the only path that runs the package-level parameter registrations such as
// the repo language query parameter wired into the listRepos operation.
func TestGenerate(t *testing.T) {
	spec := NewOpenAPIService().Generate()
	if spec == nil {
		t.Fatal("Generate() returned a nil spec")
	}
	if _, ok := spec.Paths.MapOfPathItemValues["/spaces/{space_ref}/repos"]; !ok {
		t.Fatal("generated spec is missing the listRepos path")
	}
}
