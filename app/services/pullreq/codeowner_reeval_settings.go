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

package pullreq

import (
	"context"
	"errors"
	"strings"

	"github.com/harness/gitness/app/bootstrap"
	"github.com/harness/gitness/types"
)

// configCodeOwnerSettings reads the settings from the server config. It stands in for the per repository
// reviewer recommendations toggle and the code owners mode of the branch rule until those exist.
type configCodeOwnerSettings struct {
	config  *types.Config
	actorID func() (int64, error)
}

// NewConfigCodeOwnerSettings returns the settings provider backed by the server config. The recommendations are
// recorded as the system service principal.
func NewConfigCodeOwnerSettings(config *types.Config) CodeOwnerSettingsProvider {
	return &configCodeOwnerSettings{
		config:  config,
		actorID: systemServiceActorID,
	}
}

// systemServiceActorID returns the principal the recommendations are recorded as. The system service is set
// up after the event readers are launched, so a push that arrives in between has no actor yet.
func systemServiceActorID() (int64, error) {
	principal, ok := bootstrap.SystemServicePrincipal()
	if !ok {
		return 0, errors.New("system service principal is not set up yet")
	}
	return principal.ID, nil
}

func (p *configCodeOwnerSettings) CodeOwnerSettings(
	context.Context, *types.RepositoryCore, *types.PullReq,
) (CodeOwnerRecommendationSettings, error) {
	if !p.config.PullReq.CodeOwnerReevalEnabled {
		return CodeOwnerRecommendationSettings{Mode: CodeOwnerModeStrict}, nil
	}

	mode := CodeOwnerModeStrict
	if strings.EqualFold(strings.TrimSpace(p.config.PullReq.CodeOwnerReevalMode), string(CodeOwnerModeAdaptive)) {
		mode = CodeOwnerModeAdaptive
	}

	actorID, err := p.actorID()
	if err != nil {
		return CodeOwnerRecommendationSettings{}, err
	}

	return CodeOwnerRecommendationSettings{Enabled: true, Mode: mode, ActorID: actorID}, nil
}
