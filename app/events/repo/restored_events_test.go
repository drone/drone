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

package events

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/harness/gitness/events"

	"github.com/stretchr/testify/require"
)

func TestRestoredEvent_RoundTrip(t *testing.T) {
	ctx := context.Background()
	h := infNewHarness(t)

	want := &RestoredPayload{}
	infFill(reflect.ValueOf(want).Elem())
	var got *RestoredPayload
	h.launch(ctx, t, func(r *Reader) error {
		return r.RegisterRestored(func(_ context.Context, e *events.Event[*RestoredPayload]) error {
			got = e.Payload
			return nil
		})
	})

	h.reporter.Restored(ctx, want)
	sent := h.producer.last(t)
	require.Equal(t, "events:repo:restored", sent.streamID)
	h.deliver(ctx, t, sent)
	require.Equal(t, want, got)
	require.Equal(t, "inf-value", got.RepoPath)

	before := h.producer.count()
	// a nil payload is never sent.
	h.reporter.Restored(ctx, nil)
	require.Equal(t, before, h.producer.count())

	// failures of the producer are handled.
	h.producer.err = errors.New("send failed")
	h.reporter.Restored(ctx, want)
	require.Equal(t, before, h.producer.count())
}

func TestDeletedEvent_CarriesRepoPath(t *testing.T) {
	ctx := context.Background()
	h := infNewHarness(t)

	want := &DeletedPayload{}
	infFill(reflect.ValueOf(want).Elem())
	want.RepoPath = "space/repo"
	var got *DeletedPayload
	h.launch(ctx, t, func(r *Reader) error {
		return r.RegisterDeleted(func(_ context.Context, e *events.Event[*DeletedPayload]) error {
			got = e.Payload
			return nil
		})
	})

	h.reporter.Deleted(ctx, want)
	h.deliver(ctx, t, h.producer.last(t))
	require.Equal(t, "space/repo", got.RepoPath)
}
