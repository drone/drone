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
	"errors"
	"fmt"

	"github.com/harness/gitness/git/sha"
	"github.com/harness/gitness/types/enum"
)

var (
	// jsonRawMessageNullBytes represents the byte array that's equivalent to a nil json.RawMessage.
	jsonRawMessageNullBytes = []byte("null")

	// ErrNoPayload is returned in case the activity doesn't have any payload set.
	ErrNoPayload = errors.New("activity has no payload")
)

// PullReqActivityPayload is an interface used to identify PR activity payload types.
// The approach is inspired by what protobuf is doing for oneof.
type PullReqActivityPayload interface {
	// ActivityType returns the pr activity type the payload is meant for.
	// NOTE: this allows us to do easy payload type verification without any kind of reflection.
	ActivityType() enum.PullReqActivityType
}

// activityPayloadFactoryMethod is an alias for a function that creates a new PullReqActivityPayload.
// NOTE: this is used to create new instances for activities on the fly (to avoid reflection)
// NOTE: we could add new() to PullReqActivityPayload interface, but it shouldn't be the payloads' responsibility.
type activityPayloadFactoryMethod func() PullReqActivityPayload

// allPullReqActivityPayloads is a map that contains the payload factory methods for all activity types with payload.
var allPullReqActivityPayloads = func(
	factoryMethods []activityPayloadFactoryMethod,
) map[enum.PullReqActivityType]activityPayloadFactoryMethod {
	payloadMap := make(map[enum.PullReqActivityType]activityPayloadFactoryMethod)
	for _, factoryMethod := range factoryMethods {
		payloadMap[factoryMethod().ActivityType()] = factoryMethod
	}
	return payloadMap
}([]activityPayloadFactoryMethod{
	func() PullReqActivityPayload { return PullRequestActivityPayloadComment{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadCodeComment{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadMerge{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadStateChange{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadTitleChange{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadReviewSubmit{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadReviewerAdd{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadUserGroupReviewerAdd{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadReviewerDelete{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadUserGroupReviewerDelete{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadReviewerReRequest{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadBranchUpdate{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadBranchDelete{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadBranchRestore{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadBranchChangeTarget{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadTargetBranchDeleted{} },
	func() PullReqActivityPayload { return &PullRequestActivityLabel{} },
	func() PullReqActivityPayload { return &PullRequestActivityLabels{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadNonUniqueMergeBase{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadAutoMergeDisabled{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadAutoMergeDisabledBranchUpdate{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadMergeQueueAdd{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadMergeQueueRemove{} },
	func() PullReqActivityPayload { return &PullRequestActivityPayloadCodeOwnerRecommendations{} },
})

// newPayloadForActivity returns a new payload instance for the requested activity type.
func newPayloadForActivity(t enum.PullReqActivityType) (PullReqActivityPayload, error) {
	payloadFactoryMethod, ok := allPullReqActivityPayloads[t]
	if !ok {
		return nil, fmt.Errorf("pr activity type '%s' doesn't have a payload", t)
	}

	return payloadFactoryMethod(), nil
}

type PullRequestActivityPayloadComment struct{}

func (a PullRequestActivityPayloadComment) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeComment
}

type PullRequestActivityPayloadCodeComment struct {
	Title        string   `json:"title"`
	Lines        []string `json:"lines"`
	LineStartNew bool     `json:"line_start_new"`
	LineEndNew   bool     `json:"line_end_new"`
}

func (a *PullRequestActivityPayloadCodeComment) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeCodeComment
}

type PullRequestActivityPayloadMerge struct {
	MergeMethod   enum.MergeMethod `json:"merge_method"`
	MergeSHA      string           `json:"merge_sha"`
	TargetSHA     string           `json:"target_sha"`
	SourceSHA     string           `json:"source_sha"`
	RulesBypassed bool             `json:"rules_bypassed,omitempty"`
	BypassMessage string           `json:"bypass_message,omitempty"`
}

func (a *PullRequestActivityPayloadMerge) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeMerge
}

type PullRequestActivityPayloadStateChange struct {
	Old      enum.PullReqState `json:"old"`
	New      enum.PullReqState `json:"new"`
	OldDraft bool              `json:"old_draft"`
	NewDraft bool              `json:"new_draft"`
}

func (a *PullRequestActivityPayloadStateChange) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeStateChange
}

type PullRequestActivityPayloadTitleChange struct {
	Old string `json:"old"`
	New string `json:"new"`
}

func (a *PullRequestActivityPayloadTitleChange) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeTitleChange
}

type PullRequestActivityPayloadReviewSubmit struct {
	CommitSHA string                     `json:"commit_sha"`
	Decision  enum.PullReqReviewDecision `json:"decision"`
}

func (a *PullRequestActivityPayloadReviewSubmit) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeReviewSubmit
}

type PullRequestActivityPayloadReviewerAdd struct {
	PrincipalID  int64                    `json:"principal_id,omitempty"`
	PrincipalIDs []int64                  `json:"principal_ids,omitempty"`
	ReviewerType enum.PullReqReviewerType `json:"reviewer_type"`
}

func (a *PullRequestActivityPayloadReviewerAdd) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeReviewerAdd
}

type PullRequestActivityPayloadUserGroupReviewerAdd struct {
	UserGroupIDs []int64                  `json:"user_group_ids,omitempty"`
	ReviewerType enum.PullReqReviewerType `json:"reviewer_type"`
}

func (a *PullRequestActivityPayloadUserGroupReviewerAdd) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeUserGroupReviewerAdd
}

type PullRequestActivityPayloadReviewerDelete struct {
	CommitSHA   string                     `json:"commit_sha"`
	Decision    enum.PullReqReviewDecision `json:"decision"`
	PrincipalID int64                      `json:"principal_id"`
}

func (a *PullRequestActivityPayloadReviewerDelete) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeReviewerDelete
}

type PullRequestActivityPayloadUserGroupReviewerDelete struct {
	UserGroupIDs []int64 `json:"user_group_ids"`
}

func (a *PullRequestActivityPayloadUserGroupReviewerDelete) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeUserGroupReviewerDelete
}

// PullRequestActivityPayloadReviewerReRequest records that the review of a reviewer was re-requested.
// Decision and CommitSHA describe the review that was re-requested, not the new state.
//
// An approval or a plain review is reset to pending. A change request is kept and keeps blocking the merge:
// the reviewer is only notified, which is why an entry with the decision changes requested did not change any state.
// SourceSHA is the head commit of the pull request when it was re-requested.
type PullRequestActivityPayloadReviewerReRequest struct {
	CommitSHA   string                     `json:"commit_sha"`
	Decision    enum.PullReqReviewDecision `json:"decision"`
	PrincipalID int64                      `json:"principal_id"`
	SourceSHA   string                     `json:"source_sha,omitempty"`
}

func (a *PullRequestActivityPayloadReviewerReRequest) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeReviewerReRequest
}

type PullRequestActivityPayloadBranchUpdate struct {
	Old    string `json:"old"`
	New    string `json:"new"`
	Forced bool   `json:"forced"`

	CommitTitle string `json:"commit_title"`
}

func (a *PullRequestActivityPayloadBranchUpdate) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeBranchUpdate
}

type PullRequestActivityPayloadBranchDelete struct {
	SHA string `json:"sha"`
}

func (a *PullRequestActivityPayloadBranchDelete) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeBranchDelete
}

type PullRequestActivityPayloadBranchRestore struct {
	SHA string `json:"sha"`
}

func (a *PullRequestActivityPayloadBranchRestore) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeBranchRestore
}

type PullRequestActivityPayloadBranchChangeTarget struct {
	Old string `json:"old"`
	New string `json:"new"`
}

func (a *PullRequestActivityPayloadBranchChangeTarget) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeTargetBranchChange
}

type PullRequestActivityPayloadTargetBranchDeleted struct {
	OldTargetBranch string `json:"old_target_branch"`
	NewTargetBranch string `json:"new_target_branch"`
	OldMergeBaseSHA string `json:"old_merge_base_sha"`
	NewMergeBaseSHA string `json:"new_merge_base_sha"`
}

func (a *PullRequestActivityPayloadTargetBranchDeleted) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeTargetBranchDeleted
}

type PullRequestActivityLabelBase struct {
	Label         string           `json:"label"`
	LabelColor    enum.LabelColor  `json:"label_color"`
	LabelScope    int64            `json:"label_scope"`
	Value         *string          `json:"value,omitempty"`
	ValueColor    *enum.LabelColor `json:"value_color,omitempty"`
	OldValue      *string          `json:"old_value,omitempty"`
	OldValueColor *enum.LabelColor `json:"old_value_color,omitempty"`
}

type PullRequestActivityLabel struct {
	PullRequestActivityLabelBase
	Type enum.PullReqLabelActivityType `json:"type"`
}

func (a *PullRequestActivityLabel) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeLabelModify
}

type PullRequestActivityLabels struct {
	Type   enum.PullReqLabelActivityType   `json:"type"`
	Labels []*PullRequestActivityLabelBase `json:"labels"`
}

func (a *PullRequestActivityLabels) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeLabelModify
}

type PullRequestActivityPayloadNonUniqueMergeBase struct {
	TargetSHA sha.SHA `json:"target_sha"`
	SourceSHA sha.SHA `json:"source_sha"`
}

func (a *PullRequestActivityPayloadNonUniqueMergeBase) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeNonUniqueMergeBase
}

type PullRequestActivityPayloadAutoMergeDisabled struct {
	MergeMethod enum.MergeMethod `json:"merge_method"`
}

func (a *PullRequestActivityPayloadAutoMergeDisabled) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeAutoMergeUnsupportedMergeMethod
}

// PullRequestActivityPayloadAutoMergeDisabledBranchUpdate records the push that turned auto-merge off,
// so the timeline can point at the exact revision change that invalidated the auto-merge intent.
type PullRequestActivityPayloadAutoMergeDisabledBranchUpdate struct {
	Old string `json:"old"`
	New string `json:"new"`
}

func (a *PullRequestActivityPayloadAutoMergeDisabledBranchUpdate) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeAutoMergeDisabledBranchUpdate
}

type PullRequestActivityPayloadMergeQueueAdd struct {
	MergeMethod enum.MergeMethod `json:"merge_method"`
}

func (a *PullRequestActivityPayloadMergeQueueAdd) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeMergeQueueAdd
}

type PullRequestActivityPayloadMergeQueueRemove struct {
	Reason          enum.MergeQueueRemovalReason `json:"reason"`
	CheckLink       string                       `json:"check_link,omitempty"`
	MergeQueueCheck string                       `json:"merge_queue_check,omitempty"`
	MergeCommitSHA  string                       `json:"merge_commit_sha,omitempty"`
}

func (a *PullRequestActivityPayloadMergeQueueRemove) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeMergeQueueRemove
}

// CodeOwnerRecommendationChange is one code owner whose recommendation was added or removed by a push.
type CodeOwnerRecommendationChange struct {
	Owner PrincipalInfo `json:"owner"`
	// UserGroup is the identifier of the user group the owner was resolved from, if any.
	UserGroup string `json:"user_group,omitempty"`
	// Pattern is the CODEOWNERS pattern that matched the changed files.
	Pattern string                      `json:"pattern,omitempty"`
	Kind    enum.ReviewerSuggestionKind `json:"kind,omitempty"`
}

// PullRequestActivityPayloadCodeOwnerRecommendations records which code owners a push started or stopped
// recommending. There is one entry per push.
type PullRequestActivityPayloadCodeOwnerRecommendations struct {
	CommitSHA string                          `json:"commit_sha"`
	Added     []CodeOwnerRecommendationChange `json:"added,omitempty"`
	Removed   []CodeOwnerRecommendationChange `json:"removed,omitempty"`
}

func (a *PullRequestActivityPayloadCodeOwnerRecommendations) ActivityType() enum.PullReqActivityType {
	return enum.PullReqActivityTypeCodeOwnerRecommendations
}
