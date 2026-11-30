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
	"net/http"

	"github.com/harness/gitness/app/api/controller/pullreq"
	"github.com/harness/gitness/app/api/request"
	"github.com/harness/gitness/app/api/usererror"
	"github.com/harness/gitness/app/services/label"
	pullreqservice "github.com/harness/gitness/app/services/pullreq"
	"github.com/harness/gitness/git"
	gittypes "github.com/harness/gitness/git/api"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"

	"github.com/gotidy/ptr"
	"github.com/swaggest/openapi-go/openapi3"
)

type createPullReqRequest struct {
	repoRequest
	pullreq.CreateInput
}

type listPullReqRequest struct {
	repoRequest
}

type pullReqRequest struct {
	repoRequest
	ID int64 `path:"pullreq_number"`
}

type getPullReqRequest struct {
	pullReqRequest
}

type getPullReqByBranchesRequest struct {
	repoRequest
	SourceBranch string `path:"source_branch"`
	TargetBranch string `path:"target_branch"`
}

type updatePullReqRequest struct {
	pullReqRequest
	pullreq.UpdateInput
}

type statePullReqRequest struct {
	pullReqRequest
	pullreq.StateInput
}

type listPullReqActivitiesRequest struct {
	pullReqRequest
}

type userGroupReviewerAddRequest struct {
	pullReqRequest
	pullreq.UserGroupReviewerAddInput
}

type userGroupReviewerDeleteRequest struct {
	pullReqRequest
	ID int64 `path:"user_group_id"`
}

type mergePullReq struct {
	pullReqRequest
	pullreq.MergeInput
}

type commentCreatePullReqRequest struct {
	pullReqRequest
	pullreq.CommentCreateInput
}

type commentApplySuggestionstRequest struct {
	pullReqRequest
	pullreq.CommentApplySuggestionsInput
}

type pullReqCommentRequest struct {
	pullReqRequest
	ID int64 `path:"pullreq_comment_id"`
}

type commentUpdatePullReqRequest struct {
	pullReqCommentRequest
	pullreq.CommentUpdateInput
}

type commentDeletePullReqRequest struct {
	pullReqCommentRequest
}

type commentStatusPullReqRequest struct {
	pullReqCommentRequest
	pullreq.CommentStatusInput
}

type pullReqCommentReactionRequest struct {
	pullReqCommentRequest
	Emoji string `path:"pullreq_reaction_emoji"`
}

// OpenapiCreateReactionResponse is the response body for creating a PR comment reaction.
type OpenapiCreateReactionResponse = types.PullReqCommentReaction

type reviewerListPullReqRequest struct {
	pullReqRequest
}

type watchPullReqRequest struct {
	pullReqRequest
}

type watcherListPullReqRequest struct {
	pullReqRequest
}

type reviewerDeletePullReqRequest struct {
	pullReqRequest
	PullReqReviewerID int64 `path:"pullreq_reviewer_id"`
}

type reviewerAddPullReqRequest struct {
	pullReqRequest
	pullreq.ReviewerAddInput
}

type reviewSubmitPullReqRequest struct {
	pullreq.ReviewSubmitInput
	pullReqRequest
}

type fileViewAddPullReqRequest struct {
	pullReqRequest
	pullreq.FileViewAddInput
}

type fileViewListPullReqRequest struct {
	pullReqRequest
}

type fileViewDeletePullReqRequest struct {
	pullReqRequest
	Path string `path:"file_path"`
}

type pullReqViewCreateRequest struct {
	pullReqRequest
	pullreq.PullReqViewCreateInput
}

type getRawPRDiffRequest struct {
	pullReqRequest
	Path             []string `query:"path" description:"provide path for diff operation"`
	IgnoreWhitespace bool     `query:"ignore_whitespace" required:"false" default:"false"`
}

type postRawPRDiffRequest struct {
	pullReqRequest
	gittypes.FileDiffRequests
	IgnoreWhitespace bool `query:"ignore_whitespace" required:"false" default:"false"`
}

type getPullReqChecksRequest struct {
	pullReqRequest
}

type pullReqAssignLabelInput struct {
	pullReqRequest
	types.PullReqLabelAssignInput
}

type pullReqSuggestReviewersBatchRequest struct {
	pullReqRequest
	pullreqservice.ReviewerSuggestBatchInput
}

type pullReqSuggestedReviewerRequest struct {
	pullReqRequest
	PrincipalID int64 `path:"principal_id"`
}

type pullReqSuggestLabelsBatchRequest struct {
	pullReqRequest
	label.CreatePullReqLabelSuggestionsRequest
}

type pullReqSuggestedLabelRequest struct {
	pullReqRequest
	LabelID int64 `path:"label_id"`
}

type pullReqApplySuggestedLabelRequest struct {
	pullReqRequest
	LabelID int64 `path:"label_id"`
}

var queryParameterQueryPullRequest = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamQuery,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("The substring by which the pull requests are filtered."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type: ptrSchemaType(openapi3.SchemaTypeString),
			},
		},
	},
}

var queryParameterSourceRepoRefPullRequest = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamSourceRepoRef,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("Source repository ref of the pull requests."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type: ptrSchemaType(openapi3.SchemaTypeString),
			},
		},
	},
}

var queryParameterSourceBranchPullRequest = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamSourceBranch,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("Source branch of the pull requests."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type: ptrSchemaType(openapi3.SchemaTypeString),
			},
		},
	},
}

var queryParameterTargetBranchPullRequest = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamTargetBranch,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("Target branch of the pull requests."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type: ptrSchemaType(openapi3.SchemaTypeString),
			},
		},
	},
}

var queryParameterCreatedByPullRequest = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamCreatedBy,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("List of principal IDs who created pull requests."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type: ptrSchemaType(openapi3.SchemaTypeArray),
				Items: &openapi3.SchemaOrRef{
					Schema: &openapi3.Schema{
						Type: ptrSchemaType(openapi3.SchemaTypeInteger),
					},
				},
			},
		},
		// making it look like created_by=1&created_by=2
		Style:   ptr.String(string(openapi3.EncodingStyleForm)),
		Explode: ptr.Bool(true),
	},
}

var queryParameterStatePullRequest = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamState,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("The state of the pull requests to include in the result."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type: ptrSchemaType(openapi3.SchemaTypeArray),
				Items: &openapi3.SchemaOrRef{
					Schema: &openapi3.Schema{
						Type:    ptrSchemaType(openapi3.SchemaTypeString),
						Default: ptrptr(string(enum.PullReqStateOpen)),
						Enum:    enum.PullReqState("").Enum(),
					},
				},
			},
		},
		Style:   ptr.String(string(openapi3.EncodingStyleForm)),
		Explode: ptr.Bool(true),
	},
}

var queryParameterSortPullRequest = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamSort,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("The data by which the pull requests are sorted."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type:    ptrSchemaType(openapi3.SchemaTypeString),
				Default: ptrptr(enum.PullReqSortNumber),
				Enum:    enum.PullReqSort("").Enum(),
			},
		},
	},
}

var queryParameterKindPullRequestActivity = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamKind,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("The kind of the pull request activity to include in the result."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type: ptrSchemaType(openapi3.SchemaTypeArray),
				Items: &openapi3.SchemaOrRef{
					Schema: &openapi3.Schema{
						Type: ptrSchemaType(openapi3.SchemaTypeString),
						Enum: enum.PullReqActivityKind("").Enum(),
					},
				},
			},
		},
	},
}

var queryParameterTypePullRequestActivity = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamType,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("The type of the pull request activity to include in the result."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type: ptrSchemaType(openapi3.SchemaTypeArray),
				Items: &openapi3.SchemaOrRef{
					Schema: &openapi3.Schema{
						Type: ptrSchemaType(openapi3.SchemaTypeString),
						Enum: enum.PullReqActivityType("").Enum(),
					},
				},
			},
		},
	},
}

var queryParameterBeforePullRequestActivity = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamBefore,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("The result should contain only entries created before this timestamp (unix millis)."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type:    ptrSchemaType(openapi3.SchemaTypeInteger),
				Minimum: ptr.Float64(0),
			},
		},
	},
}

var QueryParameterAssignable = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamAssignable,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("The result should contain all labels assignable to the pullreq."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type:    ptrSchemaType(openapi3.SchemaTypeBoolean),
				Default: ptrptr(false),
			},
		},
	},
}

var QueryParameterLabelID = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamLabelID,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("List of label ids used to filter pull requests."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type: ptrSchemaType(openapi3.SchemaTypeArray),
				Items: &openapi3.SchemaOrRef{
					Schema: &openapi3.Schema{
						Type: ptrSchemaType(openapi3.SchemaTypeInteger),
					},
				},
			},
		},
		// making it look like label_id=1&label_id=2
		Style:   ptr.String(string(openapi3.EncodingStyleForm)),
		Explode: ptr.Bool(true),
	},
}

var QueryParameterValueID = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamValueID,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("List of label value ids used to filter pull requests."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type: ptrSchemaType(openapi3.SchemaTypeArray),
				Items: &openapi3.SchemaOrRef{
					Schema: &openapi3.Schema{
						Type: ptrSchemaType(openapi3.SchemaTypeInteger),
					},
				},
			},
		},
		// making it look like value_id=1&value_id=2
		Style:   ptr.String(string(openapi3.EncodingStyleForm)),
		Explode: ptr.Bool(true),
	},
}

var queryParameterExcludeDescription = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamExcludeDescription,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("By providing this parameter the description would be excluded from the response."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type:    ptrSchemaType(openapi3.SchemaTypeBoolean),
				Default: ptrptr(false),
			},
		},
	},
}

var queryParameterAuthorID = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamAuthorID,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("Return only pull requests where this user is the author."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type: ptrSchemaType(openapi3.SchemaTypeInteger),
			},
		},
	},
}

var queryParameterCommenterID = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamCommenterID,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("Return only pull requests where this user has created at least one comment."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type: ptrSchemaType(openapi3.SchemaTypeInteger),
			},
		},
	},
}

var queryParameterReviewerID = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamReviewerID,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("Return only pull requests where this user has been added as a reviewer."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type: ptrSchemaType(openapi3.SchemaTypeInteger),
			},
		},
	},
}

var queryParameterReviewDecision = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name: request.QueryParamReviewDecision,
		In:   openapi3.ParameterInQuery,
		Description: ptr.String("Require only this review decision of the reviewer. " +
			"Requires " + request.QueryParamReviewerID + " parameter."),
		Required: ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type: ptrSchemaType(openapi3.SchemaTypeArray),
				Items: &openapi3.SchemaOrRef{
					Schema: &openapi3.Schema{
						Type: ptrSchemaType(openapi3.SchemaTypeString),
						Enum: enum.PullReqReviewDecision("").Enum(),
					},
				},
			},
		},
		Style:   ptr.String(string(openapi3.EncodingStyleForm)),
		Explode: ptr.Bool(true),
	},
}

var queryParameterMentionedID = openapi3.ParameterOrRef{
	Parameter: &openapi3.Parameter{
		Name:        request.QueryParamMentionedID,
		In:          openapi3.ParameterInQuery,
		Description: ptr.String("Return only pull requests where this user has been mentioned."),
		Required:    ptr.Bool(false),
		Schema: &openapi3.SchemaOrRef{
			Schema: &openapi3.Schema{
				Type: ptrSchemaType(openapi3.SchemaTypeInteger),
			},
		},
	},
}

//nolint:funlen
func pullReqOperations(reflector *openapi3.Reflector) {
	createPullReq := openapi3.Operation{}
	createPullReq.WithTags("pullreq")
	createPullReq.WithMapOfAnything(map[string]any{"operationId": "createPullReq"})
	_ = reflector.SetRequest(&createPullReq, new(createPullReqRequest), http.MethodPost)
	_ = reflector.SetJSONResponse(&createPullReq, new(types.PullReq), http.StatusCreated)
	_ = reflector.SetJSONResponse(&createPullReq, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&createPullReq, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&createPullReq, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&createPullReq, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodPost, "/repos/{repo_ref}/pullreq", createPullReq)

	listPullReq := openapi3.Operation{}
	listPullReq.WithTags("pullreq")
	listPullReq.WithMapOfAnything(map[string]any{"operationId": "listPullReq"})
	listPullReq.WithParameters(
		queryParameterStatePullRequest, queryParameterSourceRepoRefPullRequest,
		queryParameterSourceBranchPullRequest, queryParameterTargetBranchPullRequest,
		queryParameterQueryPullRequest, queryParameterCreatedByPullRequest,
		queryParameterOrder, queryParameterSortPullRequest,
		queryParameterCreatedLt, queryParameterCreatedGt, queryParameterUpdatedLt, queryParameterUpdatedGt,
		queryParameterExcludeDescription,
		QueryParameterPage, QueryParameterLimit,
		QueryParameterLabelID, QueryParameterValueID,
		queryParameterAuthorID, queryParameterCommenterID, queryParameterMentionedID,
		queryParameterReviewerID, queryParameterReviewDecision,
		queryParamIncludeGitStats, queryParameterIncludeChecks, queryParameterIncludeRules)
	_ = reflector.SetRequest(&listPullReq, new(listPullReqRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&listPullReq, new([]types.PullReq), http.StatusOK)
	_ = reflector.SetJSONResponse(&listPullReq, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&listPullReq, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&listPullReq, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&listPullReq, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodGet, "/repos/{repo_ref}/pullreq", listPullReq)

	getPullReq := openapi3.Operation{}
	getPullReq.WithTags("pullreq")
	getPullReq.WithMapOfAnything(map[string]any{"operationId": "getPullReq"})
	getPullReq.WithParameters(queryParameterIncludeChecks, queryParameterIncludeRules)
	_ = reflector.SetRequest(&getPullReq, new(getPullReqRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&getPullReq, new(types.PullReq), http.StatusOK)
	_ = reflector.SetJSONResponse(&getPullReq, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&getPullReq, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&getPullReq, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&getPullReq, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodGet, "/repos/{repo_ref}/pullreq/{pullreq_number}", getPullReq)

	getPullReqByBranches := openapi3.Operation{}
	getPullReqByBranches.WithTags("pullreq")
	getPullReqByBranches.WithMapOfAnything(map[string]any{"operationId": "getPullReqByBranches"})
	getPullReqByBranches.WithParameters(queryParameterIncludeChecks, queryParameterIncludeRules)
	_ = reflector.SetRequest(&getPullReqByBranches, new(getPullReqByBranchesRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&getPullReqByBranches, new(types.PullReq), http.StatusOK)
	_ = reflector.SetJSONResponse(&getPullReqByBranches, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&getPullReqByBranches, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&getPullReqByBranches, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&getPullReqByBranches, new(usererror.Error), http.StatusNotFound)
	_ = reflector.SetJSONResponse(&getPullReqByBranches, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.Spec.AddOperation(http.MethodGet,
		"/repos/{repo_ref}/pullreq/{target_branch}...{source_branch}", getPullReqByBranches)

	putPullReq := openapi3.Operation{}
	putPullReq.WithTags("pullreq")
	putPullReq.WithMapOfAnything(map[string]any{"operationId": "updatePullReq"})
	_ = reflector.SetRequest(&putPullReq, new(updatePullReqRequest), http.MethodPatch)
	_ = reflector.SetJSONResponse(&putPullReq, new(types.PullReq), http.StatusOK)
	_ = reflector.SetJSONResponse(&putPullReq, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&putPullReq, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&putPullReq, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&putPullReq, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodPatch, "/repos/{repo_ref}/pullreq/{pullreq_number}", putPullReq)

	statePullReq := openapi3.Operation{}
	statePullReq.WithTags("pullreq")
	statePullReq.WithMapOfAnything(map[string]any{"operationId": "statePullReq"})
	_ = reflector.SetRequest(&statePullReq, new(statePullReqRequest), http.MethodPatch)
	_ = reflector.SetJSONResponse(&statePullReq, new(types.PullReq), http.StatusOK)
	_ = reflector.SetJSONResponse(&statePullReq, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&statePullReq, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&statePullReq, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&statePullReq, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&statePullReq, new(usererror.Error), http.StatusConflict)
	_ = reflector.Spec.AddOperation(http.MethodPost, "/repos/{repo_ref}/pullreq/{pullreq_number}/state", statePullReq)

	listPullReqActivities := openapi3.Operation{}
	listPullReqActivities.WithTags("pullreq")
	listPullReqActivities.WithMapOfAnything(map[string]any{"operationId": "listPullReqActivities"})
	listPullReqActivities.WithParameters(
		queryParameterKindPullRequestActivity, queryParameterTypePullRequestActivity,
		queryParameterAfter, queryParameterBeforePullRequestActivity, QueryParameterLimit)
	_ = reflector.SetRequest(&listPullReqActivities, new(listPullReqActivitiesRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&listPullReqActivities, new([]types.PullReqActivity), http.StatusOK)
	_ = reflector.SetJSONResponse(&listPullReqActivities, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&listPullReqActivities, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&listPullReqActivities, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&listPullReqActivities, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodGet,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/activities", listPullReqActivities)

	commentCreatePullReq := openapi3.Operation{}
	commentCreatePullReq.WithTags("pullreq")
	commentCreatePullReq.WithMapOfAnything(map[string]any{"operationId": "commentCreatePullReq"})
	_ = reflector.SetRequest(&commentCreatePullReq, new(commentCreatePullReqRequest), http.MethodPost)
	_ = reflector.SetJSONResponse(&commentCreatePullReq, new(types.PullReqActivity), http.StatusOK)
	_ = reflector.SetJSONResponse(&commentCreatePullReq, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&commentCreatePullReq, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&commentCreatePullReq, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&commentCreatePullReq, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodPost,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/comments", commentCreatePullReq)

	commentUpdatePullReq := openapi3.Operation{}
	commentUpdatePullReq.WithTags("pullreq")
	commentUpdatePullReq.WithMapOfAnything(map[string]any{"operationId": "commentUpdatePullReq"})
	_ = reflector.SetRequest(&commentUpdatePullReq, new(commentUpdatePullReqRequest), http.MethodPatch)
	_ = reflector.SetJSONResponse(&commentUpdatePullReq, new(types.PullReqActivity), http.StatusOK)
	_ = reflector.SetJSONResponse(&commentUpdatePullReq, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&commentUpdatePullReq, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&commentUpdatePullReq, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&commentUpdatePullReq, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodPatch,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/comments/{pullreq_comment_id}", commentUpdatePullReq)

	commentDeletePullReq := openapi3.Operation{}
	commentDeletePullReq.WithTags("pullreq")
	commentDeletePullReq.WithMapOfAnything(map[string]any{"operationId": "commentDeletePullReq"})
	_ = reflector.SetRequest(&commentDeletePullReq, new(commentDeletePullReqRequest), http.MethodDelete)
	_ = reflector.SetJSONResponse(&commentDeletePullReq, nil, http.StatusNoContent)
	_ = reflector.SetJSONResponse(&commentDeletePullReq, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&commentDeletePullReq, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&commentDeletePullReq, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&commentDeletePullReq, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodDelete,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/comments/{pullreq_comment_id}", commentDeletePullReq)

	commentStatusPullReq := openapi3.Operation{}
	commentStatusPullReq.WithTags("pullreq")
	commentStatusPullReq.WithMapOfAnything(map[string]any{"operationId": "commentStatusPullReq"})
	_ = reflector.SetRequest(&commentStatusPullReq, new(commentStatusPullReqRequest), http.MethodPut)
	_ = reflector.SetJSONResponse(&commentStatusPullReq, new(types.PullReqActivity), http.StatusOK)
	_ = reflector.SetJSONResponse(&commentStatusPullReq, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&commentStatusPullReq, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&commentStatusPullReq, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&commentStatusPullReq, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodPut,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/comments/{pullreq_comment_id}/status", commentStatusPullReq)

	commentReactionCreate := openapi3.Operation{}
	commentReactionCreate.WithTags("pullreq")
	commentReactionCreate.WithMapOfAnything(map[string]any{"operationId": "commentReactionCreatePullReq"})
	_ = reflector.SetRequest(&commentReactionCreate, new(pullReqCommentReactionRequest), http.MethodPost)
	_ = reflector.SetJSONResponse(&commentReactionCreate, new(OpenapiCreateReactionResponse), http.StatusCreated)
	_ = reflector.SetJSONResponse(&commentReactionCreate, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&commentReactionCreate, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&commentReactionCreate, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&commentReactionCreate, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&commentReactionCreate, new(usererror.Error), http.StatusNotFound)
	_ = reflector.Spec.AddOperation(http.MethodPost,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/comments/{pullreq_comment_id}/reactions/{pullreq_reaction_emoji}",
		commentReactionCreate)

	commentReactionDelete := openapi3.Operation{}
	commentReactionDelete.WithTags("pullreq")
	commentReactionDelete.WithMapOfAnything(map[string]any{"operationId": "commentReactionDeletePullReq"})
	_ = reflector.SetRequest(&commentReactionDelete, new(pullReqCommentReactionRequest), http.MethodDelete)
	_ = reflector.SetJSONResponse(&commentReactionDelete, nil, http.StatusNoContent)
	_ = reflector.SetJSONResponse(&commentReactionDelete, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&commentReactionDelete, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&commentReactionDelete, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&commentReactionDelete, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&commentReactionDelete, new(usererror.Error), http.StatusNotFound)
	_ = reflector.Spec.AddOperation(http.MethodDelete,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/comments/{pullreq_comment_id}/reactions/{pullreq_reaction_emoji}",
		commentReactionDelete)

	commentApplySuggestions := openapi3.Operation{}
	commentApplySuggestions.WithTags("pullreq")
	commentApplySuggestions.WithMapOfAnything(map[string]any{"operationId": "commentApplySuggestions"})
	_ = reflector.SetRequest(&commentApplySuggestions, new(commentApplySuggestionstRequest), http.MethodPost)
	_ = reflector.SetJSONResponse(&commentApplySuggestions, new(pullreq.CommentApplySuggestionsOutput), http.StatusOK)
	_ = reflector.SetJSONResponse(&commentApplySuggestions, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&commentApplySuggestions, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&commentApplySuggestions, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&commentApplySuggestions, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&commentApplySuggestions, new(types.RulesViolations), http.StatusUnprocessableEntity)
	_ = reflector.Spec.AddOperation(http.MethodPost,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/comments/apply-suggestions", commentApplySuggestions)

	reviewerAdd := openapi3.Operation{}
	reviewerAdd.WithTags("pullreq")
	reviewerAdd.WithDescription("Adds a reviewer to the pull request. If the reviewer already submitted a review, " +
		"the review is re-requested: an approval or a plain review is reset to pending, a change request is kept " +
		"and the reviewer is only notified.")
	reviewerAdd.WithMapOfAnything(map[string]any{"operationId": "reviewerAddPullReq"})
	_ = reflector.SetRequest(&reviewerAdd, new(reviewerAddPullReqRequest), http.MethodPut)
	_ = reflector.SetJSONResponse(&reviewerAdd, new(types.PullReqReviewer), http.StatusOK)
	_ = reflector.SetJSONResponse(&reviewerAdd, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&reviewerAdd, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&reviewerAdd, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&reviewerAdd, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodPut,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/reviewers", reviewerAdd)

	reviewerList := openapi3.Operation{}
	reviewerList.WithTags("pullreq")
	reviewerList.WithMapOfAnything(map[string]any{"operationId": "reviewerListPullReq"})
	_ = reflector.SetRequest(&reviewerList, new(reviewerListPullReqRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&reviewerList, new([]*types.PullReqReviewer), http.StatusOK)
	_ = reflector.SetJSONResponse(&reviewerList, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&reviewerList, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&reviewerList, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&reviewerList, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodGet,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/reviewers", reviewerList)

	reviewerDelete := openapi3.Operation{}
	reviewerDelete.WithTags("pullreq")
	reviewerDelete.WithMapOfAnything(map[string]any{"operationId": "reviewerDeletePullReq"})
	_ = reflector.SetRequest(&reviewerDelete, new(reviewerDeletePullReqRequest), http.MethodDelete)
	_ = reflector.SetJSONResponse(&reviewerDelete, nil, http.StatusNoContent)
	_ = reflector.SetJSONResponse(&reviewerDelete, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&reviewerDelete, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&reviewerDelete, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&reviewerDelete, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodDelete,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/reviewers/{pullreq_reviewer_id}", reviewerDelete)

	watch := openapi3.Operation{}
	watch.WithTags("pullreq")
	watch.WithMapOfAnything(map[string]any{"operationId": "watchPullReq"})
	_ = reflector.SetRequest(&watch, new(watchPullReqRequest), http.MethodPut)
	_ = reflector.SetJSONResponse(&watch, nil, http.StatusNoContent)
	_ = reflector.SetJSONResponse(&watch, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&watch, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&watch, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&watch, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&watch, new(usererror.Error), http.StatusNotFound)
	_ = reflector.Spec.AddOperation(http.MethodPut,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/watch", watch)

	unwatch := openapi3.Operation{}
	unwatch.WithTags("pullreq")
	unwatch.WithMapOfAnything(map[string]any{"operationId": "unwatchPullReq"})
	_ = reflector.SetRequest(&unwatch, new(watchPullReqRequest), http.MethodDelete)
	_ = reflector.SetJSONResponse(&unwatch, nil, http.StatusNoContent)
	_ = reflector.SetJSONResponse(&unwatch, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&unwatch, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&unwatch, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&unwatch, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&unwatch, new(usererror.Error), http.StatusNotFound)
	_ = reflector.Spec.AddOperation(http.MethodDelete,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/watch", unwatch)

	watcherList := openapi3.Operation{}
	watcherList.WithTags("pullreq")
	watcherList.WithMapOfAnything(map[string]any{"operationId": "watcherListPullReq"})
	_ = reflector.SetRequest(&watcherList, new(watcherListPullReqRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&watcherList, new([]*types.PullReqWatcher), http.StatusOK)
	_ = reflector.SetJSONResponse(&watcherList, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&watcherList, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&watcherList, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&watcherList, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&watcherList, new(usererror.Error), http.StatusNotFound)
	_ = reflector.Spec.AddOperation(http.MethodGet,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/watchers", watcherList)

	reviewSubmit := openapi3.Operation{}
	reviewSubmit.WithTags("pullreq")
	reviewSubmit.WithMapOfAnything(map[string]any{"operationId": "reviewSubmitPullReq"})
	_ = reflector.SetRequest(&reviewSubmit, new(reviewSubmitPullReqRequest), http.MethodPost)
	_ = reflector.SetJSONResponse(&reviewSubmit, nil, http.StatusNoContent)
	_ = reflector.SetJSONResponse(&reviewSubmit, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&reviewSubmit, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&reviewSubmit, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&reviewSubmit, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodPost,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/reviews", reviewSubmit)

	userGroupReviewerAdd := openapi3.Operation{}
	userGroupReviewerAdd.WithTags("pullreq")
	userGroupReviewerAdd.WithMapOfAnything(map[string]any{"operationId": "userGroupReviewerAddPullReq"})
	_ = reflector.SetRequest(&userGroupReviewerAdd, new(userGroupReviewerAddRequest), http.MethodPut)
	_ = reflector.SetJSONResponse(&userGroupReviewerAdd, new(types.UserGroupReviewer), http.StatusOK)
	_ = reflector.SetJSONResponse(&userGroupReviewerAdd, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&userGroupReviewerAdd, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&userGroupReviewerAdd, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&userGroupReviewerAdd, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodPut,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/reviewers/usergroups", userGroupReviewerAdd)

	userGroupReviewerDelete := openapi3.Operation{}
	userGroupReviewerDelete.WithTags("pullreq")
	userGroupReviewerDelete.WithMapOfAnything(map[string]any{"operationId": "userGroupReviewerDeletePullReq"})
	_ = reflector.SetRequest(&userGroupReviewerDelete, new(userGroupReviewerDeleteRequest), http.MethodDelete)
	_ = reflector.SetJSONResponse(&userGroupReviewerDelete, nil, http.StatusNoContent)
	_ = reflector.SetJSONResponse(&userGroupReviewerDelete, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&userGroupReviewerDelete, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&userGroupReviewerDelete, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&userGroupReviewerDelete, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodDelete,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/reviewers/usergroups/{user_group_id}", userGroupReviewerDelete)

	combinedReviewerList := openapi3.Operation{}
	combinedReviewerList.WithTags("pullreq")
	combinedReviewerList.WithMapOfAnything(map[string]any{"operationId": "reviewerCombinedListPullReq"})
	_ = reflector.SetRequest(&combinedReviewerList, new(pullReqRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&combinedReviewerList, new(pullreq.CombinedListResponse), http.StatusOK)
	_ = reflector.SetJSONResponse(&combinedReviewerList, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&combinedReviewerList, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&combinedReviewerList, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&combinedReviewerList, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodGet,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/reviewers/combined", combinedReviewerList)

	mergePullReqOp := openapi3.Operation{}
	mergePullReqOp.WithTags("pullreq")
	mergePullReqOp.WithMapOfAnything(map[string]any{"operationId": "mergePullReqOp"})
	_ = reflector.SetRequest(&mergePullReqOp, new(mergePullReq), http.MethodPost)
	_ = reflector.SetJSONResponse(&mergePullReqOp, new(types.MergeResponse), http.StatusOK)
	_ = reflector.SetJSONResponse(&mergePullReqOp, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&mergePullReqOp, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&mergePullReqOp, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&mergePullReqOp, new(usererror.Error), http.StatusNotFound)
	_ = reflector.SetJSONResponse(&mergePullReqOp, new(usererror.Error), http.StatusMethodNotAllowed)
	_ = reflector.SetJSONResponse(&mergePullReqOp, new(usererror.Error), http.StatusConflict)
	_ = reflector.SetJSONResponse(&mergePullReqOp, new(types.MergeViolations), http.StatusUnprocessableEntity)
	_ = reflector.Spec.AddOperation(http.MethodPost,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/merge", mergePullReqOp)

	revertPullReqOp := openapi3.Operation{}
	revertPullReqOp.WithTags("pullreq")
	revertPullReqOp.WithMapOfAnything(map[string]any{"operationId": "revertPullReqOp"})
	_ = reflector.SetRequest(&revertPullReqOp, &struct {
		pullReqRequest
		pullreq.RevertInput
	}{}, http.MethodPost)
	_ = reflector.SetJSONResponse(&revertPullReqOp, new(types.RevertResponse), http.StatusOK)
	_ = reflector.SetJSONResponse(&revertPullReqOp, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&revertPullReqOp, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&revertPullReqOp, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&revertPullReqOp, new(usererror.Error), http.StatusNotFound)
	_ = reflector.SetJSONResponse(&revertPullReqOp, new(usererror.Error), http.StatusMethodNotAllowed)
	_ = reflector.SetJSONResponse(&revertPullReqOp, new(usererror.Error), http.StatusConflict)
	_ = reflector.Spec.AddOperation(http.MethodPost,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/revert", revertPullReqOp)

	opListCommits := openapi3.Operation{}
	opListCommits.WithTags("pullreq")
	opListCommits.WithMapOfAnything(map[string]any{"operationId": "listPullReqCommits"})
	opListCommits.WithParameters(QueryParameterPage, QueryParameterLimit)
	_ = reflector.SetRequest(&opListCommits, new(pullReqRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&opListCommits, []types.Commit{}, http.StatusOK)
	_ = reflector.SetJSONResponse(&opListCommits, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opListCommits, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opListCommits, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&opListCommits, new(usererror.Error), http.StatusNotFound)
	_ = reflector.Spec.AddOperation(http.MethodGet, "/repos/{repo_ref}/pullreq/{pullreq_number}/commits", opListCommits)

	opMetaData := openapi3.Operation{}
	opMetaData.WithTags("pullreq")
	opMetaData.WithMapOfAnything(map[string]any{"operationId": "pullReqMetaData"})
	_ = reflector.SetRequest(&opMetaData, new(pullReqRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&opMetaData, new(types.PullReqStats), http.StatusOK)
	_ = reflector.SetJSONResponse(&opMetaData, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opMetaData, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opMetaData, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&opMetaData, new(usererror.Error), http.StatusNotFound)
	_ = reflector.Spec.AddOperation(http.MethodGet, "/repos/{repo_ref}/pullreq/{pullreq_number}/metadata", opMetaData)

	opRestoreBranch := openapi3.Operation{}
	opRestoreBranch.WithTags("pullreq")
	opRestoreBranch.WithMapOfAnything(map[string]any{"operationId": "restorePullReqSourceBranch"})
	_ = reflector.SetRequest(&opRestoreBranch, struct {
		pullReqRequest
		pullreq.RestoreBranchInput
	}{}, http.MethodPost)
	_ = reflector.SetJSONResponse(&opRestoreBranch, new(types.CreateBranchOutput), http.StatusOK)
	_ = reflector.SetJSONResponse(&opRestoreBranch, new(types.CreateBranchOutput), http.StatusCreated)
	_ = reflector.SetJSONResponse(&opRestoreBranch, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opRestoreBranch, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opRestoreBranch, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opRestoreBranch, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&opRestoreBranch, new(usererror.Error), http.StatusConflict)
	_ = reflector.SetJSONResponse(&opRestoreBranch, new(types.RulesViolations), http.StatusUnprocessableEntity)
	_ = reflector.Spec.AddOperation(http.MethodPost, "/repos/{repo_ref}/pullreq/{pullreq_number}/branch", opRestoreBranch)

	opDeleteBranch := openapi3.Operation{}
	opDeleteBranch.WithTags("pullreq")
	opDeleteBranch.WithMapOfAnything(map[string]any{"operationId": "deletePullReqSourceBranch"})
	opDeleteBranch.WithParameters(queryParameterBypassRules, queryParameterDryRunRules)
	_ = reflector.SetRequest(&opDeleteBranch, new(pullReqRequest), http.MethodDelete)
	_ = reflector.SetJSONResponse(&opDeleteBranch, new(types.DeleteBranchOutput), http.StatusOK)
	_ = reflector.SetJSONResponse(&opDeleteBranch, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opDeleteBranch, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opDeleteBranch, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&opDeleteBranch, new(usererror.Error), http.StatusNotFound)
	_ = reflector.SetJSONResponse(&opDeleteBranch, new(usererror.Error), http.StatusConflict)
	_ = reflector.SetJSONResponse(&opDeleteBranch, new(types.RulesViolations), http.StatusUnprocessableEntity)
	_ = reflector.Spec.AddOperation(http.MethodDelete, "/repos/{repo_ref}/pullreq/{pullreq_number}/branch", opDeleteBranch)

	opChangeTargetBranch := openapi3.Operation{}
	opChangeTargetBranch.WithTags("pullreq")
	opChangeTargetBranch.WithMapOfAnything(map[string]any{"operationId": "changeTargetBranch"})
	_ = reflector.SetRequest(&opChangeTargetBranch, struct {
		pullReqRequest
		pullreq.ChangeTargetBranchInput
	}{}, http.MethodPut)
	_ = reflector.SetJSONResponse(&opChangeTargetBranch, new(types.PullReq), http.StatusOK)
	_ = reflector.SetJSONResponse(&opChangeTargetBranch, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opChangeTargetBranch, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opChangeTargetBranch, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opChangeTargetBranch, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodPut,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/target-branch", opChangeTargetBranch)

	fileViewAdd := openapi3.Operation{}
	fileViewAdd.WithTags("pullreq")
	fileViewAdd.WithMapOfAnything(map[string]any{"operationId": "fileViewAddPullReq"})
	_ = reflector.SetRequest(&fileViewAdd, new(fileViewAddPullReqRequest), http.MethodPut)
	_ = reflector.SetJSONResponse(&fileViewAdd, new(types.PullReqFileView), http.StatusOK)
	_ = reflector.SetJSONResponse(&fileViewAdd, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&fileViewAdd, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&fileViewAdd, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&fileViewAdd, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodPut,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/file-views", fileViewAdd)

	fileViewList := openapi3.Operation{}
	fileViewList.WithTags("pullreq")
	fileViewList.WithMapOfAnything(map[string]any{"operationId": "fileViewListPullReq"})
	_ = reflector.SetRequest(&fileViewList, new(fileViewListPullReqRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&fileViewList, []types.PullReqFileView{}, http.StatusOK)
	_ = reflector.SetJSONResponse(&fileViewList, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&fileViewList, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&fileViewList, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&fileViewList, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodGet,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/file-views", fileViewList)

	fileViewDelete := openapi3.Operation{}
	fileViewDelete.WithTags("pullreq")
	fileViewDelete.WithMapOfAnything(map[string]any{"operationId": "fileViewDeletePullReq"})
	_ = reflector.SetRequest(&fileViewDelete, new(fileViewDeletePullReqRequest), http.MethodDelete)
	_ = reflector.SetJSONResponse(&fileViewDelete, nil, http.StatusNoContent)
	_ = reflector.SetJSONResponse(&fileViewDelete, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&fileViewDelete, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&fileViewDelete, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&fileViewDelete, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodDelete,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/file-views/{file_path}", fileViewDelete)

	pullReqViewGet := openapi3.Operation{}
	pullReqViewGet.WithTags("pullreq")
	pullReqViewGet.WithMapOfAnything(map[string]any{"operationId": "pullReqViewGet"})
	_ = reflector.SetRequest(&pullReqViewGet, new(pullReqRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&pullReqViewGet, new(pullreq.PullReqViewResponse), http.StatusOK)
	_ = reflector.SetJSONResponse(&pullReqViewGet, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&pullReqViewGet, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&pullReqViewGet, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&pullReqViewGet, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodGet,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/view", pullReqViewGet)

	pullReqViewCreate := openapi3.Operation{}
	pullReqViewCreate.WithTags("pullreq")
	pullReqViewCreate.WithMapOfAnything(map[string]any{"operationId": "pullReqViewCreate"})
	_ = reflector.SetRequest(&pullReqViewCreate, new(pullReqViewCreateRequest), http.MethodPut)
	_ = reflector.SetJSONResponse(&pullReqViewCreate, nil, http.StatusNoContent)
	_ = reflector.SetJSONResponse(&pullReqViewCreate, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&pullReqViewCreate, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&pullReqViewCreate, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&pullReqViewCreate, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodPut,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/view", pullReqViewCreate)

	codeOwners := openapi3.Operation{}
	codeOwners.WithTags("pullreq")
	codeOwners.WithMapOfAnything(map[string]any{"operationId": "codeownersPullReq"})
	_ = reflector.SetRequest(&codeOwners, new(pullReqRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&codeOwners, types.CodeOwnerEvaluation{}, http.StatusOK)
	_ = reflector.SetJSONResponse(&codeOwners, new(usererror.Error), http.StatusUnprocessableEntity)
	_ = reflector.SetJSONResponse(&codeOwners, new(usererror.Error), http.StatusNotFound)
	_ = reflector.SetJSONResponse(&codeOwners, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&codeOwners, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&codeOwners, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&codeOwners, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodGet,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/codeowners", codeOwners)

	opDiff := openapi3.Operation{}
	opDiff.WithTags("pullreq")
	opDiff.WithMapOfAnything(map[string]any{"operationId": "diffPullReq"})
	panicOnErr(reflector.SetRequest(&opDiff, new(getRawPRDiffRequest), http.MethodGet))
	panicOnErr(reflector.SetStringResponse(&opDiff, http.StatusOK, "text/plain"))
	panicOnErr(reflector.SetJSONResponse(&opDiff, new([]git.FileDiff), http.StatusOK))
	panicOnErr(reflector.SetJSONResponse(&opDiff, new(usererror.Error), http.StatusInternalServerError))
	panicOnErr(reflector.SetJSONResponse(&opDiff, new(usererror.Error), http.StatusUnauthorized))
	panicOnErr(reflector.SetJSONResponse(&opDiff, new(usererror.Error), http.StatusForbidden))
	panicOnErr(reflector.SetJSONResponse(&opDiff, new(usererror.Error), http.StatusNotFound))
	panicOnErr(reflector.Spec.AddOperation(http.MethodGet, "/repos/{repo_ref}/pullreq/{pullreq_number}/diff", opDiff))

	opPostDiff := openapi3.Operation{}
	opPostDiff.WithTags("pullreq")
	opPostDiff.WithMapOfAnything(map[string]any{"operationId": "diffPullReqPost"})
	panicOnErr(reflector.SetRequest(&opPostDiff, new(postRawPRDiffRequest), http.MethodPost))
	panicOnErr(reflector.SetStringResponse(&opPostDiff, http.StatusOK, "text/plain"))
	panicOnErr(reflector.SetJSONResponse(&opPostDiff, new([]git.FileDiff), http.StatusOK))
	panicOnErr(reflector.SetJSONResponse(&opPostDiff, new(usererror.Error), http.StatusInternalServerError))
	panicOnErr(reflector.SetJSONResponse(&opPostDiff, new(usererror.Error), http.StatusUnauthorized))
	panicOnErr(reflector.SetJSONResponse(&opPostDiff, new(usererror.Error), http.StatusForbidden))
	panicOnErr(reflector.SetJSONResponse(&opPostDiff, new(usererror.Error), http.StatusNotFound))
	panicOnErr(reflector.Spec.AddOperation(http.MethodPost, "/repos/{repo_ref}/pullreq/{pullreq_number}/diff", opPostDiff))

	opChecks := openapi3.Operation{}
	opChecks.WithTags("pullreq")
	opChecks.WithMapOfAnything(map[string]any{"operationId": "checksPullReq"})
	_ = reflector.SetRequest(&opChecks, new(getPullReqChecksRequest), http.MethodGet)
	panicOnErr(reflector.SetJSONResponse(&opChecks, new(types.PullReqChecks), http.StatusOK))
	panicOnErr(reflector.SetJSONResponse(&opChecks, new(usererror.Error), http.StatusInternalServerError))
	panicOnErr(reflector.SetJSONResponse(&opChecks, new(usererror.Error), http.StatusUnauthorized))
	panicOnErr(reflector.SetJSONResponse(&opChecks, new(usererror.Error), http.StatusForbidden))
	panicOnErr(reflector.SetJSONResponse(&opChecks, new(usererror.Error), http.StatusNotFound))
	panicOnErr(reflector.Spec.AddOperation(http.MethodGet, "/repos/{repo_ref}/pullreq/{pullreq_number}/checks", opChecks))

	opAssignLabel := openapi3.Operation{}
	opAssignLabel.WithTags("pullreq")
	opAssignLabel.WithMapOfAnything(map[string]any{"operationId": "assignLabel"})
	_ = reflector.SetRequest(&opAssignLabel, new(pullReqAssignLabelInput), http.MethodPut)
	_ = reflector.SetJSONResponse(&opAssignLabel, new(types.PullReqLabel), http.StatusOK)
	_ = reflector.SetJSONResponse(&opAssignLabel, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opAssignLabel, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opAssignLabel, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opAssignLabel, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodPut,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/labels", opAssignLabel)

	opListLabels := openapi3.Operation{}
	opListLabels.WithTags("pullreq")
	opListLabels.WithMapOfAnything(map[string]any{"operationId": "listLabels"})
	opListLabels.WithParameters(
		QueryParameterPage, QueryParameterLimit, QueryParameterAssignable, QueryParameterQueryLabel)
	_ = reflector.SetRequest(&opListLabels, new(pullReqRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&opListLabels, new(types.ScopesLabels), http.StatusOK)
	_ = reflector.SetJSONResponse(&opListLabels, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opListLabels, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opListLabels, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opListLabels, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodGet,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/labels", opListLabels)

	opUnassignLabel := openapi3.Operation{}
	opUnassignLabel.WithTags("pullreq")
	opUnassignLabel.WithMapOfAnything(map[string]any{"operationId": "unassignLabel"})
	_ = reflector.SetRequest(&opUnassignLabel, struct {
		pullReqRequest
		LabelID int64 `path:"label_id"`
	}{}, http.MethodDelete)
	_ = reflector.SetJSONResponse(&opUnassignLabel, nil, http.StatusNoContent)
	_ = reflector.SetJSONResponse(&opUnassignLabel, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opUnassignLabel, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opUnassignLabel, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opUnassignLabel, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodDelete,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/labels/{label_id}", opUnassignLabel)

	opPRCandidates := openapi3.Operation{}
	opPRCandidates.WithTags("pullreq")
	opPRCandidates.WithMapOfAnything(map[string]any{"operationId": "prCandidates"})
	opPRCandidates.WithParameters(QueryParameterLimit)
	_ = reflector.SetRequest(&opPRCandidates, new(repoRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&opPRCandidates, new([]types.BranchTable), http.StatusOK)
	_ = reflector.SetJSONResponse(&opPRCandidates, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opPRCandidates, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opPRCandidates, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opPRCandidates, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodGet,
		"/repos/{repo_ref}/pullreq/candidates", opPRCandidates)

	opAutoMergeEnable := openapi3.Operation{}
	opAutoMergeEnable.WithTags("pullreq")
	opAutoMergeEnable.WithMapOfAnything(map[string]any{"operationId": "prAutoMergeEnable"})
	_ = reflector.SetRequest(&opAutoMergeEnable, new(struct {
		pullReqRequest
		pullreq.AutoMergeEnableInput
	}), http.MethodPut)
	_ = reflector.SetJSONResponse(&opAutoMergeEnable, new(types.AutoMergeResponse), http.StatusOK)
	_ = reflector.SetJSONResponse(&opAutoMergeEnable, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opAutoMergeEnable, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opAutoMergeEnable, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opAutoMergeEnable, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodPut,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/automerge", opAutoMergeEnable)

	opAutoMergeDisable := openapi3.Operation{}
	opAutoMergeDisable.WithTags("pullreq")
	opAutoMergeDisable.WithMapOfAnything(map[string]any{"operationId": "prAutoMergeDisable"})
	_ = reflector.SetRequest(&opAutoMergeDisable, new(pullReqRequest), http.MethodDelete)
	_ = reflector.SetJSONResponse(&opAutoMergeDisable, nil, http.StatusNoContent)
	_ = reflector.SetJSONResponse(&opAutoMergeDisable, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opAutoMergeDisable, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opAutoMergeDisable, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opAutoMergeDisable, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodDelete,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/automerge", opAutoMergeDisable)

	opAutoMergeGet := openapi3.Operation{}
	opAutoMergeGet.WithTags("pullreq")
	opAutoMergeGet.WithMapOfAnything(map[string]any{"operationId": "prAutoMergeGet"})
	_ = reflector.SetRequest(&opAutoMergeGet, new(pullReqRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&opAutoMergeGet, new(types.AutoMergeResponse), http.StatusOK)
	_ = reflector.SetJSONResponse(&opAutoMergeGet, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opAutoMergeGet, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opAutoMergeGet, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opAutoMergeGet, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodGet,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/automerge", opAutoMergeGet)

	opMergeQueueGet := openapi3.Operation{}
	opMergeQueueGet.WithTags("pullreq")
	opMergeQueueGet.WithMapOfAnything(map[string]any{"operationId": "prMergeQueueGet"})
	_ = reflector.SetRequest(&opMergeQueueGet, new(pullReqRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&opMergeQueueGet, new(types.MergeQueueInfo), http.StatusOK)
	_ = reflector.SetJSONResponse(&opMergeQueueGet, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opMergeQueueGet, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opMergeQueueGet, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opMergeQueueGet, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodGet,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/mergequeue", opMergeQueueGet)

	opMergeQueueEnable := openapi3.Operation{}
	opMergeQueueEnable.WithTags("pullreq")
	opMergeQueueEnable.WithMapOfAnything(map[string]any{"operationId": "prMergeQueueEnable"})
	_ = reflector.SetRequest(&opMergeQueueEnable, new(struct {
		pullReqRequest
		pullreq.MergeQueueEnableInput
	}), http.MethodPut)
	_ = reflector.SetJSONResponse(&opMergeQueueEnable, new(types.MergeQueueInfo), http.StatusOK)
	_ = reflector.SetJSONResponse(&opMergeQueueEnable, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opMergeQueueEnable, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opMergeQueueEnable, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opMergeQueueEnable, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodPut,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/mergequeue", opMergeQueueEnable)

	opMergeQueueRemove := openapi3.Operation{}
	opMergeQueueRemove.WithTags("pullreq")
	opMergeQueueRemove.WithMapOfAnything(map[string]any{"operationId": "prMergeQueueRemove"})
	_ = reflector.SetRequest(&opMergeQueueRemove, new(pullReqRequest), http.MethodDelete)
	_ = reflector.SetJSONResponse(&opMergeQueueRemove, nil, http.StatusNoContent)
	_ = reflector.SetJSONResponse(&opMergeQueueRemove, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opMergeQueueRemove, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opMergeQueueRemove, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opMergeQueueRemove, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodDelete,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/mergequeue", opMergeQueueRemove)

	opMergeQueuePrioritize := openapi3.Operation{}
	opMergeQueuePrioritize.WithTags("pullreq")
	opMergeQueuePrioritize.WithMapOfAnything(map[string]any{"operationId": "prMergeQueuePrioritize"})
	_ = reflector.SetRequest(&opMergeQueuePrioritize, new(pullReqRequest), http.MethodPost)
	_ = reflector.SetJSONResponse(&opMergeQueuePrioritize, nil, http.StatusNoContent)
	_ = reflector.SetJSONResponse(&opMergeQueuePrioritize, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opMergeQueuePrioritize, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opMergeQueuePrioritize, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opMergeQueuePrioritize, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodPost,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/mergequeue/prioritize", opMergeQueuePrioritize)

	opListSuggestedReviewers := openapi3.Operation{}
	opListSuggestedReviewers.WithTags("pullreq")
	opListSuggestedReviewers.WithMapOfAnything(map[string]any{"operationId": "listSuggestedReviewers"})
	opListSuggestedReviewers.WithParameters(QueryParameterPage, QueryParameterLimit)
	_ = reflector.SetRequest(&opListSuggestedReviewers, new(pullReqRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&opListSuggestedReviewers, new(types.ListReviewerSuggestionsOutput), http.StatusOK)
	_ = reflector.SetJSONResponse(&opListSuggestedReviewers, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opListSuggestedReviewers, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opListSuggestedReviewers, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opListSuggestedReviewers, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodGet,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/suggestions/reviewers", opListSuggestedReviewers)

	opSuggestReviewersBatch := openapi3.Operation{}
	opSuggestReviewersBatch.WithTags("pullreq")
	opSuggestReviewersBatch.WithMapOfAnything(map[string]any{"operationId": "suggestReviewersBatch"})
	_ = reflector.SetRequest(&opSuggestReviewersBatch, new(pullReqSuggestReviewersBatchRequest), http.MethodPost)
	_ = reflector.SetJSONResponse(&opSuggestReviewersBatch, new(pullreqservice.ReviewerSuggestBatchOutput), http.StatusOK)
	_ = reflector.SetJSONResponse(&opSuggestReviewersBatch, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opSuggestReviewersBatch, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opSuggestReviewersBatch, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opSuggestReviewersBatch, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&opSuggestReviewersBatch, new(usererror.Error), http.StatusNotFound)
	_ = reflector.Spec.AddOperation(http.MethodPost,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/suggestions/reviewers/batch", opSuggestReviewersBatch)

	opRemoveSuggestedReviewer := openapi3.Operation{}
	opRemoveSuggestedReviewer.WithTags("pullreq")
	opRemoveSuggestedReviewer.WithMapOfAnything(map[string]any{"operationId": "removeSuggestedReviewer"})
	_ = reflector.SetRequest(&opRemoveSuggestedReviewer, new(pullReqSuggestedReviewerRequest), http.MethodDelete)
	_ = reflector.SetJSONResponse(&opRemoveSuggestedReviewer, nil, http.StatusNoContent)
	_ = reflector.SetJSONResponse(&opRemoveSuggestedReviewer, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opRemoveSuggestedReviewer, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opRemoveSuggestedReviewer, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opRemoveSuggestedReviewer, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&opRemoveSuggestedReviewer, new(usererror.Error), http.StatusNotFound)
	_ = reflector.Spec.AddOperation(http.MethodDelete,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/suggestions/reviewers/{principal_id}", opRemoveSuggestedReviewer)

	opApplySuggestedReviewer := openapi3.Operation{}
	opApplySuggestedReviewer.WithTags("pullreq")
	opApplySuggestedReviewer.WithMapOfAnything(map[string]any{"operationId": "applySuggestedReviewer"})
	_ = reflector.SetRequest(&opApplySuggestedReviewer, new(pullReqSuggestedReviewerRequest), http.MethodPost)
	_ = reflector.SetJSONResponse(&opApplySuggestedReviewer, new(types.PullReqReviewer), http.StatusOK)
	_ = reflector.SetJSONResponse(&opApplySuggestedReviewer, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opApplySuggestedReviewer, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opApplySuggestedReviewer, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opApplySuggestedReviewer, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&opApplySuggestedReviewer, new(usererror.Error), http.StatusNotFound)
	_ = reflector.Spec.AddOperation(http.MethodPost,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/suggestions/reviewers/{principal_id}/apply", opApplySuggestedReviewer)

	opListSuggestedLabels := openapi3.Operation{}
	opListSuggestedLabels.WithTags("pullreq")
	opListSuggestedLabels.WithMapOfAnything(map[string]any{"operationId": "listSuggestedLabels"})
	opListSuggestedLabels.WithParameters(QueryParameterPage, QueryParameterLimit)
	_ = reflector.SetRequest(&opListSuggestedLabels, new(pullReqRequest), http.MethodGet)
	_ = reflector.SetJSONResponse(&opListSuggestedLabels, new([]*types.PullReqLabelSuggestionResponse), http.StatusOK)
	_ = reflector.SetJSONResponse(&opListSuggestedLabels, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opListSuggestedLabels, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opListSuggestedLabels, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opListSuggestedLabels, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodGet,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/suggestions/labels", opListSuggestedLabels)

	opSuggestLabelsBatch := openapi3.Operation{}
	opSuggestLabelsBatch.WithTags("pullreq")
	opSuggestLabelsBatch.WithMapOfAnything(map[string]any{"operationId": "suggestLabelsBatch"})
	_ = reflector.SetRequest(&opSuggestLabelsBatch, new(pullReqSuggestLabelsBatchRequest), http.MethodPost)
	_ = reflector.SetJSONResponse(&opSuggestLabelsBatch, nil, http.StatusOK)
	_ = reflector.SetJSONResponse(&opSuggestLabelsBatch, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opSuggestLabelsBatch, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opSuggestLabelsBatch, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opSuggestLabelsBatch, new(usererror.Error), http.StatusForbidden)
	_ = reflector.Spec.AddOperation(http.MethodPost,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/suggestions/labels/batch", opSuggestLabelsBatch)

	opRemoveSuggestedLabel := openapi3.Operation{}
	opRemoveSuggestedLabel.WithTags("pullreq")
	opRemoveSuggestedLabel.WithMapOfAnything(map[string]any{"operationId": "removeSuggestedLabel"})
	_ = reflector.SetRequest(&opRemoveSuggestedLabel, new(pullReqSuggestedLabelRequest), http.MethodDelete)
	_ = reflector.SetJSONResponse(&opRemoveSuggestedLabel, nil, http.StatusNoContent)
	_ = reflector.SetJSONResponse(&opRemoveSuggestedLabel, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opRemoveSuggestedLabel, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opRemoveSuggestedLabel, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opRemoveSuggestedLabel, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&opRemoveSuggestedLabel, new(usererror.Error), http.StatusNotFound)
	_ = reflector.Spec.AddOperation(http.MethodDelete,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/suggestions/labels/{label_id}", opRemoveSuggestedLabel)

	opApplySuggestedLabel := openapi3.Operation{}
	opApplySuggestedLabel.WithTags("pullreq")
	opApplySuggestedLabel.WithMapOfAnything(map[string]any{"operationId": "applySuggestedLabel"})
	_ = reflector.SetRequest(&opApplySuggestedLabel, new(pullReqApplySuggestedLabelRequest), http.MethodPost)
	_ = reflector.SetJSONResponse(&opApplySuggestedLabel, new(types.PullReqLabel), http.StatusOK)
	_ = reflector.SetJSONResponse(&opApplySuggestedLabel, new(usererror.Error), http.StatusBadRequest)
	_ = reflector.SetJSONResponse(&opApplySuggestedLabel, new(usererror.Error), http.StatusInternalServerError)
	_ = reflector.SetJSONResponse(&opApplySuggestedLabel, new(usererror.Error), http.StatusUnauthorized)
	_ = reflector.SetJSONResponse(&opApplySuggestedLabel, new(usererror.Error), http.StatusForbidden)
	_ = reflector.SetJSONResponse(&opApplySuggestedLabel, new(usererror.Error), http.StatusNotFound)
	_ = reflector.Spec.AddOperation(http.MethodPost,
		"/repos/{repo_ref}/pullreq/{pullreq_number}/suggestions/labels/{label_id}/apply", opApplySuggestedLabel)
}
