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

package webhook

import (
	"context"
	"errors"
	"testing"

	gitnessstore "github.com/harness/gitness/app/store"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"
)

type pagedWebhookStore struct {
	gitnessstore.WebhookStore
	webhooks []*types.Webhook
	calls    int
	err      error
}

func (s *pagedWebhookStore) List(
	_ context.Context,
	_ []types.WebhookParentInfo,
	opts *types.WebhookFilter,
) ([]*types.Webhook, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	if opts.Sort != enum.WebhookAttrID || opts.Order != enum.OrderAsc {
		panic("listing must use a stable id ascending order for paging")
	}
	start := (opts.Page - 1) * opts.Size
	if start >= len(s.webhooks) {
		return nil, nil
	}
	end := min(start+opts.Size, len(s.webhooks))
	return s.webhooks[start:end], nil
}

func TestListWebhooksReadsEveryPage(t *testing.T) {
	tests := []struct {
		name      string
		count     int
		wantCalls int
	}{
		{name: "empty", count: 0, wantCalls: 1},
		{name: "partial page", count: 7, wantCalls: 1},
		{name: "exactly one page", count: listWebhooksPageSize, wantCalls: 2},
		{name: "more than the old default limit", count: 2*listWebhooksPageSize + 5, wantCalls: 3},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &pagedWebhookStore{}
			for i := range test.count {
				store.webhooks = append(store.webhooks, &types.Webhook{ID: int64(i + 1)})
			}
			executorStore := &GitnessWebhookExecutorStore{webhookStore: store}

			got, err := executorStore.ListWebhooks(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != test.count {
				t.Fatalf("want %d webhooks, got %d", test.count, len(got))
			}
			if store.calls != test.wantCalls {
				t.Fatalf("want %d list calls, got %d", test.wantCalls, store.calls)
			}
		})
	}
}

func TestListWebhooksReturnsListError(t *testing.T) {
	wantErr := errors.New("list failed")
	store := &pagedWebhookStore{err: wantErr}
	executorStore := &GitnessWebhookExecutorStore{webhookStore: store}

	got, err := executorStore.ListWebhooks(context.Background(), nil)
	if !errors.Is(err, wantErr) {
		t.Fatalf("want %v, got %v", wantErr, err)
	}
	if got != nil {
		t.Fatalf("want no webhooks on error, got %d", len(got))
	}
	if store.calls != 1 {
		t.Fatalf("want a single list call, got %d", store.calls)
	}
}
