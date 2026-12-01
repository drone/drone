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

package database

import (
	"context"
	"time"

	"github.com/harness/gitness/app/store"
	gitness_store "github.com/harness/gitness/store"
	"github.com/harness/gitness/store/database"
	"github.com/harness/gitness/store/database/dbtx"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"

	"github.com/Masterminds/squirrel"
	"github.com/guregu/null"
	"github.com/jmoiron/sqlx"
)

var _ store.PullReqReviewerSuggestionStore = (*pullReqReviewerSuggestionStore)(nil)

func NewPullReqReviewerSuggestionStore(db *sqlx.DB) store.PullReqReviewerSuggestionStore {
	return &pullReqReviewerSuggestionStore{db: db}
}

type pullReqReviewerSuggestionStore struct {
	db *sqlx.DB
}

type pullReqReviewerSuggestion struct {
	PullReqID   int64 `db:"pullreq_reviewer_suggestion_pullreq_id"`
	CreatedBy   int64 `db:"pullreq_reviewer_suggestion_created_by"`
	PrincipalID int64 `db:"pullreq_reviewer_suggestion_principal_id"`
	Created     int64 `db:"pullreq_reviewer_suggestion_created"`

	Reason      null.String `db:"pullreq_reviewer_suggestion_reason"`
	Kind        string      `db:"pullreq_reviewer_suggestion_kind"`
	Rank        null.Int    `db:"pullreq_reviewer_suggestion_rank"`
	UserGroupID null.Int    `db:"pullreq_reviewer_suggestion_user_group_id"`
	CommitSHA   null.String `db:"pullreq_reviewer_suggestion_commit_sha"`
	Source      null.String `db:"pullreq_reviewer_suggestion_source"`
	Stale       bool        `db:"pullreq_reviewer_suggestion_stale"`
	Dismissed   bool        `db:"pullreq_reviewer_suggestion_dismissed"`
}

const pullReqReviewerSuggestionColumns = `
	pullreq_reviewer_suggestion_pullreq_id
	,pullreq_reviewer_suggestion_created_by
	,pullreq_reviewer_suggestion_principal_id
	,pullreq_reviewer_suggestion_created
	,pullreq_reviewer_suggestion_reason
	,pullreq_reviewer_suggestion_kind
	,pullreq_reviewer_suggestion_rank
	,pullreq_reviewer_suggestion_user_group_id
	,pullreq_reviewer_suggestion_commit_sha
	,pullreq_reviewer_suggestion_source
	,pullreq_reviewer_suggestion_stale
	,pullreq_reviewer_suggestion_dismissed`

// suggestionUpdateColumns overwrites a stored suggestion with the one that conflicts with it. A written
// suggestion is never dismissed.
const suggestionUpdateColumns = `
		pullreq_reviewer_suggestion_reason = EXCLUDED.pullreq_reviewer_suggestion_reason
		,pullreq_reviewer_suggestion_kind = EXCLUDED.pullreq_reviewer_suggestion_kind
		,pullreq_reviewer_suggestion_rank = EXCLUDED.pullreq_reviewer_suggestion_rank
		,pullreq_reviewer_suggestion_user_group_id = EXCLUDED.pullreq_reviewer_suggestion_user_group_id
		,pullreq_reviewer_suggestion_commit_sha = EXCLUDED.pullreq_reviewer_suggestion_commit_sha
		,pullreq_reviewer_suggestion_source = EXCLUDED.pullreq_reviewer_suggestion_source
		,pullreq_reviewer_suggestion_stale = EXCLUDED.pullreq_reviewer_suggestion_stale
		,pullreq_reviewer_suggestion_dismissed = FALSE`

// Find returns reviewer suggestion by pull request id and principal id.
func (s *pullReqReviewerSuggestionStore) Find(
	ctx context.Context,
	prID, principalID int64,
) (*types.PullReqReviewerSuggestion, error) {
	stmt := database.Builder.
		Select(pullReqReviewerSuggestionColumns).
		From("pullreq_reviewer_suggestions").
		Where(squirrel.Eq{
			"pullreq_reviewer_suggestion_pullreq_id":   prID,
			"pullreq_reviewer_suggestion_principal_id": principalID,
			"pullreq_reviewer_suggestion_dismissed":    false,
		})

	sqlQuery, args, err := stmt.ToSql()
	if err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "failed to convert query to sql")
	}

	db := dbtx.GetAccessor(ctx, s.db)
	dst := new(pullReqReviewerSuggestion)

	if err = db.GetContext(ctx, dst, sqlQuery, args...); err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "failed to find reviewer suggestion")
	}

	return mapPullReqReviewerSuggestion(dst), nil
}

// List returns all reviewer suggestions for a pull request.
func (s *pullReqReviewerSuggestionStore) List(
	ctx context.Context,
	prID int64,
	pagination types.Pagination,
) ([]*types.PullReqReviewerSuggestion, error) {
	stmt := database.Builder.
		Select(pullReqReviewerSuggestionColumns).
		From("pullreq_reviewer_suggestions").
		Where("pullreq_reviewer_suggestion_pullreq_id = ?", prID).
		Where("pullreq_reviewer_suggestion_dismissed = ?", false).
		OrderBy(
			"pullreq_reviewer_suggestion_rank IS NULL",
			"pullreq_reviewer_suggestion_rank ASC",
			"pullreq_reviewer_suggestion_created ASC",
			// A batch stamps the same created on every row, so the principal id keeps the
			// order total and paginated reads stable.
			"pullreq_reviewer_suggestion_principal_id ASC",
		).
		Limit(database.Limit(pagination.Size)).
		Offset(database.Offset(pagination.Page, pagination.Size))

	sqlQuery, args, err := stmt.ToSql()
	if err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "failed to convert query to sql")
	}

	db := dbtx.GetAccessor(ctx, s.db)
	var dst []pullReqReviewerSuggestion

	if err = db.SelectContext(ctx, &dst, sqlQuery, args...); err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "failed to list reviewer suggestions")
	}

	return mapPullReqReviewerSuggestions(dst), nil
}

func (s *pullReqReviewerSuggestionStore) Count(
	ctx context.Context,
	prID int64,
) (int64, error) {
	stmt := database.Builder.
		Select("COUNT(*)").
		From("pullreq_reviewer_suggestions").
		Where("pullreq_reviewer_suggestion_pullreq_id = ?", prID).
		Where("pullreq_reviewer_suggestion_dismissed = ?", false)

	sqlQuery, args, err := stmt.ToSql()
	if err != nil {
		return 0, database.ProcessSQLErrorf(ctx, err, "failed to convert query to sql")
	}

	db := dbtx.GetAccessor(ctx, s.db)

	var count int64
	if err = db.GetContext(ctx, &count, sqlQuery, args...); err != nil {
		return 0, database.ProcessSQLErrorf(ctx, err, "failed to count reviewer suggestions")
	}

	return count, nil
}

func (s *pullReqReviewerSuggestionStore) CreateMany(
	ctx context.Context,
	suggestions []*types.PullReqReviewerSuggestion,
) error {
	// A dismissed row is invisible, so a suggestion for it has to bring it back instead of being swallowed.
	return s.insertMany(ctx, "create", suggestions, `
	ON CONFLICT
		(pullreq_reviewer_suggestion_pullreq_id, pullreq_reviewer_suggestion_principal_id)
	DO UPDATE SET `+suggestionUpdateColumns+`
	WHERE pullreq_reviewer_suggestions.pullreq_reviewer_suggestion_dismissed
	`)
}

// UpsertMany inserts reviewer suggestions in batch and updates the detail fields of existing ones.
func (s *pullReqReviewerSuggestionStore) UpsertMany(
	ctx context.Context,
	suggestions []*types.PullReqReviewerSuggestion,
) error {
	return s.insertMany(ctx, "upsert", suggestions, `
	ON CONFLICT
		(pullreq_reviewer_suggestion_pullreq_id, pullreq_reviewer_suggestion_principal_id)
	DO UPDATE SET `+suggestionUpdateColumns+`
	`)
}

// insertMany runs the batch insert, operation names the caller ("create" or "upsert") in error messages.
func (s *pullReqReviewerSuggestionStore) insertMany(
	ctx context.Context,
	operation string,
	suggestions []*types.PullReqReviewerSuggestion,
	conflictSuffix string,
) error {
	if len(suggestions) == 0 {
		return nil
	}

	db := dbtx.GetAccessor(ctx, s.db)
	now := time.Now().UnixMilli()

	stmt := database.Builder.
		Insert("pullreq_reviewer_suggestions").
		Columns(pullReqReviewerSuggestionColumns)

	for _, suggestion := range suggestions {
		kind := suggestion.Kind
		if kind == "" {
			kind = enum.ReviewerSuggestionKindOptional
		}
		stmt = stmt.Values(
			suggestion.PullReqID,
			suggestion.CreatedBy,
			suggestion.PrincipalID,
			now,
			null.NewString(suggestion.Reason, suggestion.Reason != ""),
			string(kind),
			suggestion.Rank,
			suggestion.UserGroupID,
			null.NewString(suggestion.CommitSHA, suggestion.CommitSHA != ""),
			null.NewString(string(suggestion.Source), suggestion.Source != ""),
			suggestion.Stale,
			false,
		)
	}

	query, args, err := stmt.Suffix(conflictSuffix).ToSql()
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed to convert query to sql")
	}

	if _, err = db.ExecContext(ctx, query, args...); err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed to %s reviewer suggestions", operation)
	}

	return nil
}

// Delete removes the reviewer suggestion of the principal. A code owner recommendation is only dismissed, so
// that the next re-evaluation doesn't bring it back. It is forgotten once the owner stops applying.
// Dismiss removes a manual suggestion and hides a code owner one so that it isn't recommended again.
func (s *pullReqReviewerSuggestionStore) Dismiss(ctx context.Context, prID, principalID int64) error {
	db := dbtx.GetAccessor(ctx, s.db)

	dismiss, args, err := database.Builder.
		Update("pullreq_reviewer_suggestions").
		Set("pullreq_reviewer_suggestion_dismissed", true).
		Where(squirrel.Eq{
			"pullreq_reviewer_suggestion_pullreq_id":   prID,
			"pullreq_reviewer_suggestion_principal_id": principalID,
			"pullreq_reviewer_suggestion_source":       string(enum.ReviewerSuggestionSourceCodeOwners),
			"pullreq_reviewer_suggestion_dismissed":    false,
		}).ToSql()
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed to convert query to sql")
	}
	result, err := db.ExecContext(ctx, dismiss, args...)
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed to dismiss reviewer suggestion")
	}
	dismissed, err := result.RowsAffected()
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed to get number of dismissed reviewer suggestions")
	}
	if dismissed > 0 {
		return nil
	}

	remove, args, err := database.Builder.
		Delete("pullreq_reviewer_suggestions").
		Where(squirrel.Eq{
			"pullreq_reviewer_suggestion_pullreq_id":   prID,
			"pullreq_reviewer_suggestion_principal_id": principalID,
		}).
		Where("(pullreq_reviewer_suggestion_source IS NULL OR pullreq_reviewer_suggestion_source <> ?)",
			string(enum.ReviewerSuggestionSourceCodeOwners)).
		ToSql()
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed to convert query to sql")
	}
	result, err = db.ExecContext(ctx, remove, args...)
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed to delete reviewer suggestion")
	}
	count, err := result.RowsAffected()
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed to get number of deleted reviewer suggestions")
	}
	if count == 0 {
		return gitness_store.ErrResourceNotFound
	}

	return nil
}

// Delete removes the reviewer suggestion of the principal. A dismissed suggestion is kept, so that the
// dismissal survives, and isn't found.
func (s *pullReqReviewerSuggestionStore) Delete(ctx context.Context, prID, principalID int64) error {
	stmt, args, err := database.Builder.
		Delete("pullreq_reviewer_suggestions").
		Where(squirrel.Eq{
			"pullreq_reviewer_suggestion_pullreq_id":   prID,
			"pullreq_reviewer_suggestion_principal_id": principalID,
			"pullreq_reviewer_suggestion_dismissed":    false,
		}).ToSql()
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed to convert query to sql")
	}

	db := dbtx.GetAccessor(ctx, s.db)
	result, err := db.ExecContext(ctx, stmt, args...)
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed to delete reviewer suggestion")
	}
	count, err := result.RowsAffected()
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed to get number of deleted reviewer suggestions")
	}
	if count == 0 {
		return gitness_store.ErrResourceNotFound
	}

	return nil
}

func mapPullReqReviewerSuggestions(dst []pullReqReviewerSuggestion) []*types.PullReqReviewerSuggestion {
	result := make([]*types.PullReqReviewerSuggestion, len(dst))
	for i, v := range dst {
		result[i] = mapPullReqReviewerSuggestion(&v)
	}
	return result
}

func mapPullReqReviewerSuggestion(v *pullReqReviewerSuggestion) *types.PullReqReviewerSuggestion {
	return &types.PullReqReviewerSuggestion{
		PullReqID:   v.PullReqID,
		CreatedBy:   v.CreatedBy,
		PrincipalID: v.PrincipalID,
		Created:     v.Created,
		Kind:        enum.ReviewerSuggestionKind(v.Kind),
		Reason:      v.Reason.String,
		Rank:        nullIntToPtr(v.Rank),
		UserGroupID: nullIntToPtr(v.UserGroupID),
		CommitSHA:   v.CommitSHA.String,
		Source:      enum.ReviewerSuggestionSource(v.Source.String),
		Stale:       v.Stale,
		Dismissed:   v.Dismissed,
	}
}

func nullIntToPtr(v null.Int) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}

// ListBySource returns all reviewer suggestions of a pull request that are maintained by the given source.
func (s *pullReqReviewerSuggestionStore) ListBySource(
	ctx context.Context,
	prID int64,
	source enum.ReviewerSuggestionSource,
) ([]*types.PullReqReviewerSuggestion, error) {
	stmt := database.Builder.
		Select(pullReqReviewerSuggestionColumns).
		From("pullreq_reviewer_suggestions").
		Where(squirrel.Eq{
			"pullreq_reviewer_suggestion_pullreq_id": prID,
			"pullreq_reviewer_suggestion_source":     string(source),
		}).
		OrderBy("pullreq_reviewer_suggestion_principal_id ASC")

	sqlQuery, args, err := stmt.ToSql()
	if err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "failed to convert query to sql")
	}

	db := dbtx.GetAccessor(ctx, s.db)
	var dst []pullReqReviewerSuggestion

	if err = db.SelectContext(ctx, &dst, sqlQuery, args...); err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "failed to list reviewer suggestions by source")
	}

	return mapPullReqReviewerSuggestions(dst), nil
}

// MarkStaleBySource flags all suggestions of the given source as stale. It is a no-op without such rows.
func (s *pullReqReviewerSuggestionStore) MarkStaleBySource(
	ctx context.Context,
	prID int64,
	source enum.ReviewerSuggestionSource,
) error {
	stmt := database.Builder.
		Update("pullreq_reviewer_suggestions").
		Set("pullreq_reviewer_suggestion_stale", true).
		Where(squirrel.Eq{
			"pullreq_reviewer_suggestion_pullreq_id": prID,
			"pullreq_reviewer_suggestion_source":     string(source),
		})

	sqlQuery, args, err := stmt.ToSql()
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed to convert query to sql")
	}

	db := dbtx.GetAccessor(ctx, s.db)
	if _, err = db.ExecContext(ctx, sqlQuery, args...); err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed to mark reviewer suggestions stale")
	}

	return nil
}

// DeleteMany removes the reviewer suggestions of the given principals. Unknown principals are ignored.
func (s *pullReqReviewerSuggestionStore) DeleteMany(ctx context.Context, prID int64, principalIDs []int64) error {
	if len(principalIDs) == 0 {
		return nil
	}

	stmt := database.Builder.
		Delete("pullreq_reviewer_suggestions").
		Where(squirrel.Eq{
			"pullreq_reviewer_suggestion_pullreq_id":   prID,
			"pullreq_reviewer_suggestion_principal_id": principalIDs,
		})

	sqlQuery, args, err := stmt.ToSql()
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed to convert query to sql")
	}

	db := dbtx.GetAccessor(ctx, s.db)
	if _, err = db.ExecContext(ctx, sqlQuery, args...); err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed to delete reviewer suggestions")
	}

	return nil
}

// ListAll returns every reviewer suggestion of a pull request, including the dismissed ones.
func (s *pullReqReviewerSuggestionStore) ListAll(
	ctx context.Context,
	prID int64,
) ([]*types.PullReqReviewerSuggestion, error) {
	stmt := database.Builder.
		Select(pullReqReviewerSuggestionColumns).
		From("pullreq_reviewer_suggestions").
		Where("pullreq_reviewer_suggestion_pullreq_id = ?", prID).
		OrderBy("pullreq_reviewer_suggestion_principal_id ASC")

	sqlQuery, args, err := stmt.ToSql()
	if err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "failed to convert query to sql")
	}

	db := dbtx.GetAccessor(ctx, s.db)
	var dst []pullReqReviewerSuggestion

	if err = db.SelectContext(ctx, &dst, sqlQuery, args...); err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "failed to list all reviewer suggestions")
	}

	return mapPullReqReviewerSuggestions(dst), nil
}
