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
	"testing"

	"github.com/harness/gitness/types"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfigCodeOwnerSettings(t *testing.T) {
	tests := []struct {
		name        string
		enabled     bool
		mode        string
		wantEnabled bool
		wantMode    CodeOwnerMode
	}{
		{"disabled by default", false, "strict", false, CodeOwnerModeStrict},
		{"strict", true, "strict", true, CodeOwnerModeStrict},
		{"adaptive", true, "adaptive", true, CodeOwnerModeAdaptive},
		{"mode is case and space insensitive", true, "  Adaptive ", true, CodeOwnerModeAdaptive},
		{"empty mode is strict", true, "", true, CodeOwnerModeStrict},
		{"unknown mode is strict, the safe side", true, "yolo", true, CodeOwnerModeStrict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &types.Config{}
			cfg.PullReq.CodeOwnerReevalEnabled = tt.enabled
			cfg.PullReq.CodeOwnerReevalMode = tt.mode
			p := &configCodeOwnerSettings{config: cfg, actorID: func() (int64, error) { return 77, nil }}

			got, err := p.CodeOwnerSettings(t.Context(), &types.RepositoryCore{}, &types.PullReq{})

			require.NoError(t, err)
			assert.Equal(t, tt.wantEnabled, got.Enabled)
			assert.Equal(t, tt.wantMode, got.Mode)
			if tt.wantEnabled {
				assert.Equal(t, int64(77), got.ActorID)
			}
		})
	}
}

func TestConfigCodeOwnerSettings_DisabledDoesNotNeedAnActor(t *testing.T) {
	cfg := &types.Config{}
	p := &configCodeOwnerSettings{config: cfg, actorID: func() (int64, error) { panic("actor must not be resolved") }}

	got, err := p.CodeOwnerSettings(t.Context(), &types.RepositoryCore{}, &types.PullReq{})

	require.NoError(t, err)
	assert.False(t, got.Enabled)
}

// The system service principal is only set up after the event readers are launched, so an early
// push must not panic the handler.
func TestConfigCodeOwnerSettings_UnavailableActorIsAnError(t *testing.T) {
	config := &types.Config{}
	config.PullReq.CodeOwnerReevalEnabled = true
	provider := &configCodeOwnerSettings{
		config:  config,
		actorID: func() (int64, error) { return 0, errors.New("system service principal is not available yet") },
	}

	_, err := provider.CodeOwnerSettings(context.Background(), nil, nil)

	require.Error(t, err)
}
