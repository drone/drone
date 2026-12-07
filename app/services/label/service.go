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

package label

import (
	"github.com/harness/gitness/app/services/refcache"
	"github.com/harness/gitness/app/store"
	"github.com/harness/gitness/audit"
	"github.com/harness/gitness/store/database/dbtx"
)

type Service struct {
	tx                          dbtx.Transactor
	spaceStore                  store.SpaceStore
	labelStore                  store.LabelStore
	labelValueStore             store.LabelValueStore
	pullReqLabelAssignmentStore store.PullReqLabelAssignmentStore
	pullreqLabelSuggestionStore store.PullReqLabelSuggestionStore
	principalInfoCache          store.PrincipalInfoCache
	spaceFinder                 refcache.SpaceFinder
	auditService                audit.Service
}

func New(
	tx dbtx.Transactor,
	spaceStore store.SpaceStore,
	labelStore store.LabelStore,
	labelValueStore store.LabelValueStore,
	pullReqLabelAssignmentStore store.PullReqLabelAssignmentStore,
	pullreqLabelSuggestionStore store.PullReqLabelSuggestionStore,
	principalInfoCache store.PrincipalInfoCache,
	spaceFinder refcache.SpaceFinder,
	auditService audit.Service,
) *Service {
	return &Service{
		tx:                          tx,
		spaceStore:                  spaceStore,
		labelStore:                  labelStore,
		labelValueStore:             labelValueStore,
		pullReqLabelAssignmentStore: pullReqLabelAssignmentStore,
		pullreqLabelSuggestionStore: pullreqLabelSuggestionStore,
		principalInfoCache:          principalInfoCache,
		spaceFinder:                 spaceFinder,
		auditService:                auditService,
	}
}
