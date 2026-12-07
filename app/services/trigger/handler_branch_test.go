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

package trigger

import (
	"context"
	"testing"

	"github.com/harness/gitness/app/bootstrap"
	gitevents "github.com/harness/gitness/app/events/git"
	"github.com/harness/gitness/events"
	"github.com/harness/gitness/types/enum"

	"github.com/stretchr/testify/require"
)

// testPusherID is the principal that pushed in the tests below, it must differ from the system principal.
const testPusherID = int64(100)

func TestHookPrincipalID(t *testing.T) {
	sv5Bootstrap(t)
	systemID := bootstrap.NewSystemServiceSession().Principal.ID
	require.NotEqual(t, testPusherID, systemID)

	require.Equal(t, testPusherID, hookPrincipalID(testPusherID), "the principal of the event is used")
	require.Equal(t, systemID, hookPrincipalID(0), "an unattributed event falls back to the system principal")
}

// TestHandlersRecordPusherAsTriggeredBy makes sure the principal that pushed is attached to the execution,
// because the execution actor decides whether secret values are handed to the runner (CODE-6962).
func TestHandlersRecordPusherAsTriggeredBy(t *testing.T) {
	sv5Bootstrap(t)
	ctx := context.Background()
	systemID := bootstrap.NewSystemServiceSession().Principal.ID

	handlers := []struct {
		name   string
		action enum.TriggerAction
		run    func(s *Service, principalID int64) error
	}{
		{
			name:   "branch created",
			action: enum.TriggerActionBranchCreated,
			run: func(s *Service, principalID int64) error {
				return s.handleEventBranchCreated(ctx, &events.Event[*gitevents.BranchCreatedPayload]{
					Payload: &gitevents.BranchCreatedPayload{
						RepoID: 2, PrincipalID: principalID, Ref: "refs/heads/dev", SHA: "s1",
					},
				})
			},
		},
		{
			name:   "branch updated",
			action: enum.TriggerActionBranchUpdated,
			run: func(s *Service, principalID int64) error {
				return s.handleEventBranchUpdated(ctx, &events.Event[*gitevents.BranchUpdatedPayload]{
					Payload: &gitevents.BranchUpdatedPayload{
						RepoID: 2, PrincipalID: principalID, Ref: "refs/heads/dev", OldSHA: "o", NewSHA: "n",
					},
				})
			},
		},
		{
			name:   "tag created",
			action: enum.TriggerActionTagCreated,
			run: func(s *Service, principalID int64) error {
				return s.handleEventTagCreated(ctx, &events.Event[*gitevents.TagCreatedPayload]{
					Payload: &gitevents.TagCreatedPayload{
						RepoID: 2, PrincipalID: principalID, Ref: "refs/tags/v1", SHA: "t1",
					},
				})
			},
		},
		{
			name:   "tag updated",
			action: enum.TriggerActionTagUpdated,
			run: func(s *Service, principalID int64) error {
				return s.handleEventTagUpdated(ctx, &events.Event[*gitevents.TagUpdatedPayload]{
					Payload: &gitevents.TagUpdatedPayload{
						RepoID: 2, PrincipalID: principalID, Ref: "refs/tags/v1", OldSHA: "a", NewSHA: "b",
					},
				})
			},
		},
	}

	principals := []struct {
		name        string
		principalID int64
		want        int64
	}{
		{name: "pusher is recorded", principalID: testPusherID, want: testPusherID},
		{name: "unattributed event falls back to the system principal", principalID: 0, want: systemID},
	}

	for _, h := range handlers {
		for _, p := range principals {
			t.Run(h.name+"/"+p.name, func(t *testing.T) {
				svc, trig := sv5Service(h.action, nil, nil)

				require.NoError(t, h.run(svc, p.principalID))

				require.Len(t, trig.hooks, 1)
				require.Equal(t, h.action, trig.hooks[0].Action)
				require.Equal(t, p.want, trig.hooks[0].TriggeredBy)
			})
		}
	}
}
