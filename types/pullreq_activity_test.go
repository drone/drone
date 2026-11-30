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

package types

import (
	"reflect"
	"slices"
	"testing"

	"github.com/harness/gitness/types/enum"
)

func TestPullReqActivity_ReviewComment(t *testing.T) {
	resolved := int64(1)
	activity := func(
		actType enum.PullReqActivityType,
		kind enum.PullReqActivityKind,
		f func(act *PullReqActivity),
	) PullReqActivity {
		act := PullReqActivity{Type: actType, Kind: kind}
		if actType == enum.PullReqActivityTypeCodeComment {
			act.CodeComment = &CodeCommentFields{}
		}
		if f != nil {
			f(&act)
		}
		return act
	}

	tests := []struct {
		name          string
		act           PullReqActivity
		wantBlocking  bool
		wantReplyable bool
		wantCode      bool
	}{
		{
			name:          "comment",
			act:           activity(enum.PullReqActivityTypeComment, enum.PullReqActivityKindComment, nil),
			wantBlocking:  true,
			wantReplyable: true,
		},
		{
			name:          "code comment",
			act:           activity(enum.PullReqActivityTypeCodeComment, enum.PullReqActivityKindChangeComment, nil),
			wantBlocking:  true,
			wantReplyable: true,
			wantCode:      true,
		},
		{
			name: "review comment",
			act:  activity(enum.PullReqActivityTypeComment, enum.PullReqActivityKindReviewComment, nil),
		},
		{
			name:     "review comment on code",
			act:      activity(enum.PullReqActivityTypeCodeComment, enum.PullReqActivityKindReviewComment, nil),
			wantCode: true,
		},
		{
			name: "resolved comment",
			act: activity(enum.PullReqActivityTypeComment, enum.PullReqActivityKindComment,
				func(act *PullReqActivity) { act.Resolved = &resolved }),
			wantReplyable: true,
		},
		{
			name: "reply",
			act: activity(enum.PullReqActivityTypeComment, enum.PullReqActivityKindComment,
				func(act *PullReqActivity) { act.SubOrder = 1 }),
		},
		{
			name: "system",
			act:  activity(enum.PullReqActivityTypeTitleChange, enum.PullReqActivityKindSystem, nil),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.act.IsBlocking(); got != test.wantBlocking {
				t.Errorf("IsBlocking() = %v, want %v", got, test.wantBlocking)
			}
			if got := test.act.IsReplyable(); got != test.wantReplyable {
				t.Errorf("IsReplyable() = %v, want %v", got, test.wantReplyable)
			}
			if got := test.act.IsValidCodeComment(); got != test.wantCode {
				t.Errorf("IsValidCodeComment() = %v, want %v", got, test.wantCode)
			}
		})
	}
}

func TestPullReqActivity_ReviewerReRequestPayloads(t *testing.T) {
	tests := []struct {
		name     string
		actType  enum.PullReqActivityType
		payload  PullReqActivityPayload
		wantJSON string
	}{
		{
			name:    "reviewer re-request",
			actType: enum.PullReqActivityTypeReviewerReRequest,
			payload: &PullRequestActivityPayloadReviewerReRequest{
				CommitSHA:   "abc123",
				Decision:    enum.PullReqReviewDecisionApproved,
				PrincipalID: 7,
			},
			wantJSON: `{"commit_sha":"abc123","decision":"approved","principal_id":7}`,
		},
		{
			name:    "reviewer re-request of a change request",
			actType: enum.PullReqActivityTypeReviewerReRequest,
			payload: &PullRequestActivityPayloadReviewerReRequest{
				CommitSHA:   "abc123",
				Decision:    enum.PullReqReviewDecisionChangeReq,
				PrincipalID: 7,
				SourceSHA:   "def456",
			},
			wantJSON: `{"commit_sha":"abc123","decision":"changereq","principal_id":7,"source_sha":"def456"}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.payload.ActivityType(); got != test.actType {
				t.Fatalf("ActivityType() = %q, want %q", got, test.actType)
			}

			act := PullReqActivity{Type: test.actType}
			if err := act.SetPayload(test.payload); err != nil {
				t.Fatalf("SetPayload: %v", err)
			}
			if got := string(act.PayloadRaw); got != test.wantJSON {
				t.Errorf("stored payload = %s, want %s", got, test.wantJSON)
			}

			// The payload must be registered, or reading the activity back fails.
			got, err := act.GetPayload()
			if err != nil {
				t.Fatalf("GetPayload: %v", err)
			}
			if !reflect.DeepEqual(got, test.payload) {
				t.Errorf("GetPayload() = %+v, want %+v", got, test.payload)
			}
		})
	}
}

func TestPullReqActivity_ReviewerReRequestPayloadTypeMismatch(t *testing.T) {
	// A re-request payload must not be accepted on an activity of another type, and the other way round.
	act := PullReqActivity{Type: enum.PullReqActivityTypeReviewerAdd}
	if err := act.SetPayload(&PullRequestActivityPayloadReviewerReRequest{}); err == nil {
		t.Error("SetPayload accepted a re-request payload on a reviewer-add activity")
	}

	act = PullReqActivity{Type: enum.PullReqActivityTypeReviewerReRequest}
	if err := act.SetPayload(&PullRequestActivityPayloadReviewerAdd{}); err == nil {
		t.Error("SetPayload accepted a reviewer-add payload on a re-request activity")
	}
}

func TestPullReqActivityTypes_IncludeReReview(t *testing.T) {
	all, _ := enum.GetAllPullReqActivityTypes()

	if !slices.Contains(all, enum.PullReqActivityTypeReviewerReRequest) {
		t.Errorf("activity type %q is missing from GetAllPullReqActivityTypes()", enum.PullReqActivityTypeReviewerReRequest)
	}

	if got := enum.PullReqActivityTypeReviewerReRequest; got != "reviewer-re-request" {
		t.Errorf("reviewer re-request type = %q, want %q", got, "reviewer-re-request")
	}
}
