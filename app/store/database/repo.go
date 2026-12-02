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
	"encoding/json"
	"fmt"
	"iter"
	"strings"
	"time"

	"github.com/harness/gitness/app/paths"
	"github.com/harness/gitness/app/store"
	gitness_store "github.com/harness/gitness/store"
	"github.com/harness/gitness/store/database"
	"github.com/harness/gitness/store/database/dbtx"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"

	"github.com/Masterminds/squirrel"
	"github.com/guregu/null"
	"github.com/jmoiron/sqlx"
	"github.com/pkg/errors"
	"github.com/rs/zerolog/log"
)

var _ store.RepoStore = (*RepoStore)(nil)

// NewRepoStore returns a new RepoStore.
func NewRepoStore(
	db *sqlx.DB,
	spacePathCache store.SpacePathCache,
	spacePathStore store.SpacePathStore,
	spaceStore store.SpaceStore,
) *RepoStore {
	return &RepoStore{
		db:             db,
		spacePathCache: spacePathCache,
		spacePathStore: spacePathStore,
		spaceStore:     spaceStore,
	}
}

// RepoStore implements a store.RepoStore backed by a relational database.
type RepoStore struct {
	db             *sqlx.DB
	spacePathCache store.SpacePathCache
	spacePathStore store.SpacePathStore
	spaceStore     store.SpaceStore
}

type repository struct {
	ID                  int64    `db:"repo_id"`
	Version             int64    `db:"repo_version"`
	ParentID            int64    `db:"repo_parent_id"`
	Identifier          string   `db:"repo_uid"`
	Description         string   `db:"repo_description"`
	RootSpaceID         int64    `db:"repo_root_space_id"`
	RootSpaceIdentifier string   `db:"repo_root_space_identifier"`
	CreatedBy           int64    `db:"repo_created_by"`
	Created             int64    `db:"repo_created"`
	Updated             int64    `db:"repo_updated"`
	Deleted             null.Int `db:"repo_deleted"`
	LastGITPush         int64    `db:"repo_last_git_push"`

	Size        int64 `db:"repo_size"`
	SizeLFS     int64 `db:"repo_lfs_size"`
	SizeUpdated int64 `db:"repo_size_updated"`

	GitUID        string   `db:"repo_git_uid"`
	DefaultBranch string   `db:"repo_default_branch"`
	ForkID        null.Int `db:"repo_fork_id"` // in DB this is not a FK: 0 is stored if a repo is not a fork
	PullReqSeq    int64    `db:"repo_pullreq_seq"`

	NumForks       int `db:"repo_num_forks"`
	NumPulls       int `db:"repo_num_pulls"`
	NumClosedPulls int `db:"repo_num_closed_pulls"`
	NumOpenPulls   int `db:"repo_num_open_pulls"`
	NumMergedPulls int `db:"repo_num_merged_pulls"`

	State   enum.RepoState `db:"repo_state"`
	IsEmpty bool           `db:"repo_is_empty"`

	// default sqlite '[]' requires []byte, fails with json.RawMessage
	Tags []byte `db:"repo_tags"`

	Language string `db:"repo_language"`

	LOC int64 `db:"repo_loc"`

	Type null.String `db:"repo_type"`
}

const (
	repoColumnsForJoin = `
		repo_id
		,repo_version
		,repo_parent_id
		,repo_uid
		,repo_description
		,repo_root_space_id
		,repo_root_space_identifier
		,repo_created_by
		,repo_created
		,repo_updated
		,repo_deleted
		,repo_last_git_push
		,repo_size
		,repo_lfs_size
		,repo_size_updated
		,repo_git_uid
		,repo_default_branch
		,repo_pullreq_seq
		,repo_fork_id
		,repo_num_forks
		,repo_num_pulls
		,repo_num_closed_pulls
		,repo_num_open_pulls
		,repo_num_merged_pulls
		,repo_state
		,repo_is_empty
		,repo_tags
		,repo_type
		,repo_language
		,repo_loc
		`
)

// Find finds the repo by id.
func (s *RepoStore) Find(ctx context.Context, id int64) (*types.Repository, error) {
	return s.FindDeleted(ctx, id, nil)
}

// FindDeleted finds a repo by id and deleted timestamp.
func (s *RepoStore) FindDeleted(ctx context.Context, id int64, deletedAt *int64) (*types.Repository, error) {
	stmt := database.Builder.
		Select(repoColumnsForJoin).
		From("repositories").
		Where("repo_id = ?", id)

	if deletedAt != nil {
		stmt = stmt.Where("repo_deleted = ?", *deletedAt)
	} else {
		stmt = stmt.Where("repo_deleted IS NULL")
	}

	db := dbtx.GetAccessor(ctx, s.db)

	dst := new(repository)
	sql, args, err := stmt.ToSql()
	if err != nil {
		return nil, errors.Wrap(err, "Failed to convert query to sql")
	}

	if err = db.GetContext(ctx, dst, sql, args...); err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "Failed to find repo")
	}

	return s.mapToRepo(ctx, dst)
}

// FindActiveByUID finds the repo by UID.
func (s *RepoStore) FindActiveByUID(
	ctx context.Context,
	parentID int64,
	uid string,
) (*types.Repository, error) {
	stmt := database.Builder.
		Select(repoColumnsForJoin).
		From("repositories").
		Where("repo_parent_id = ?", parentID).
		Where("LOWER(repo_uid) = LOWER(?)", uid).
		Where("repo_deleted IS NULL")

	db := dbtx.GetAccessor(ctx, s.db)

	dst := new(repository)
	sql, args, err := stmt.ToSql()
	if err != nil {
		return nil, errors.Wrap(err, "Failed to convert query to sql")
	}

	if err = db.GetContext(ctx, dst, sql, args...); err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "Failed to find repo by UID")
	}

	return s.mapToRepo(ctx, dst)
}

// FindDeletedByUID finds the repo by UID.
func (s *RepoStore) FindDeletedByUID(
	ctx context.Context,
	parentID int64,
	uid string,
	deletedAt int64,
) (*types.Repository, error) {
	stmt := database.Builder.
		Select(repoColumnsForJoin).
		From("repositories").
		Where("repo_parent_id = ?", parentID).
		Where("LOWER(repo_uid) = LOWER(?)", uid).
		Where("repo_deleted = ?", deletedAt)

	db := dbtx.GetAccessor(ctx, s.db)

	dst := new(repository)
	sql, args, err := stmt.ToSql()
	if err != nil {
		return nil, errors.Wrap(err, "Failed to convert query to sql")
	}

	if err = db.GetContext(ctx, dst, sql, args...); err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "Failed to find repo by UID")
	}

	return s.mapToRepo(ctx, dst)
}

// Create creates a new repository.
func (s *RepoStore) Create(ctx context.Context, repo *types.Repository) error {
	const sqlQuery = `
		INSERT INTO repositories (
			repo_version
			,repo_parent_id
			,repo_uid
			,repo_description
			,repo_created_by
			,repo_created
			,repo_updated
			,repo_deleted
			,repo_last_git_push
			,repo_size
			,repo_lfs_size
			,repo_size_updated
			,repo_git_uid
			,repo_default_branch
			,repo_fork_id
			,repo_pullreq_seq
			,repo_num_forks
			,repo_num_pulls
			,repo_num_closed_pulls
			,repo_num_open_pulls
			,repo_num_merged_pulls
			,repo_state
			,repo_is_empty
			,repo_tags
			,repo_type
			,repo_language
			,repo_root_space_id
			,repo_root_space_identifier
		) values (
			:repo_version
			,:repo_parent_id
			,:repo_uid
			,:repo_description
			,:repo_created_by
			,:repo_created
			,:repo_updated
			,:repo_deleted
			,:repo_last_git_push
			,:repo_size
			,:repo_lfs_size
			,:repo_size_updated
			,:repo_git_uid
			,:repo_default_branch
			,:repo_fork_id
			,:repo_pullreq_seq
			,:repo_num_forks
			,:repo_num_pulls
			,:repo_num_closed_pulls
			,:repo_num_open_pulls
			,:repo_num_merged_pulls
			,:repo_state
			,:repo_is_empty
			,:repo_tags
			,:repo_type
			,:repo_language
			,:repo_root_space_id
			,:repo_root_space_identifier
		) RETURNING repo_id`

	db := dbtx.GetAccessor(ctx, s.db)

	// insert repo first so we get id
	query, arg, err := db.BindNamed(sqlQuery, mapToInternalRepo(repo))
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "Failed to bind repo object")
	}

	if err = db.QueryRowContext(ctx, query, arg...).Scan(&repo.ID); err != nil {
		return database.ProcessSQLErrorf(ctx, err, "Insert query failed")
	}

	repo.Path, err = s.getRepoPath(ctx, repo.ParentID, repo.Identifier)
	if err != nil {
		return err
	}

	return nil
}

// Update updates the repo details.
func (s *RepoStore) Update(ctx context.Context, repo *types.Repository) error {
	const sqlQuery = `
		UPDATE repositories
		SET
			 repo_version = :repo_version
			,repo_updated = :repo_updated
			,repo_deleted = :repo_deleted
			,repo_parent_id = :repo_parent_id
			,repo_uid = :repo_uid
			,repo_git_uid = :repo_git_uid
			,repo_description = :repo_description
			,repo_default_branch = :repo_default_branch
			,repo_pullreq_seq = :repo_pullreq_seq
			,repo_num_pulls = :repo_num_pulls
			,repo_num_closed_pulls = :repo_num_closed_pulls
			,repo_num_open_pulls = :repo_num_open_pulls
			,repo_num_merged_pulls = :repo_num_merged_pulls
			,repo_state = :repo_state
			,repo_is_empty = :repo_is_empty
			,repo_tags = :repo_tags
			,repo_language = :repo_language
			,repo_loc = :repo_loc

		WHERE repo_id = :repo_id AND repo_version = :repo_version - 1`

	db := dbtx.GetAccessor(ctx, s.db)

	dbRepo := mapToInternalRepo(repo)
	// update Version (used for optimistic locking) and Updated time
	dbRepo.Version++
	dbRepo.Updated = time.Now().UnixMilli()

	query, arg, err := db.BindNamed(sqlQuery, dbRepo)
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "Failed to bind repo object")
	}

	result, err := db.ExecContext(ctx, query, arg...)
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "Failed to update repository")
	}

	count, err := result.RowsAffected()
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "Failed to get number of updated rows")
	}

	if count == 0 {
		return gitness_store.ErrVersionConflict
	}

	repo.Version = dbRepo.Version
	repo.Updated = dbRepo.Updated

	// update path in case parent/identifier changed (its most likely cached anyway)
	repo.Path, err = s.getRepoPath(ctx, repo.ParentID, repo.Identifier)
	if err != nil {
		return err
	}

	return nil
}

// UpdateSize updates the size of a specific repository in the database (size is in KiB).
func (s *RepoStore) UpdateSize(ctx context.Context, id int64, sizeInKiB, lfsSizeInKiB int64) error {
	stmt := database.Builder.
		Update("repositories").
		Set("repo_size", sizeInKiB).
		Set("repo_lfs_size", lfsSizeInKiB).
		Set("repo_size_updated", time.Now().UnixMilli()).
		Where("repo_id = ? AND repo_deleted IS NULL", id)

	sqlQuery, args, err := stmt.ToSql()
	if err != nil {
		return errors.Wrap(err, "Failed to create sql query")
	}

	db := dbtx.GetAccessor(ctx, s.db)

	result, err := db.ExecContext(ctx, sqlQuery, args...)
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "Failed to update repo size")
	}

	count, err := result.RowsAffected()
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "Failed to get number of updated rows")
	}

	if count == 0 {
		return fmt.Errorf("repo %d size not updated: %w", id, gitness_store.ErrResourceNotFound)
	}

	return nil
}

// UpdateLastGITPush moves repo_last_git_push forward without bumping repo_version.
// A missing or deleted repo is not an error: the caller retries on real failures only.
func (s *RepoStore) UpdateLastGITPush(ctx context.Context, repoID int64, pushedAt int64) error {
	// sqlite tests have no GREATEST; MAX is the two-arg equivalent.
	pushExpr := "MAX(repo_last_git_push, ?)"
	if s.db.DriverName() == PostgresDriverName {
		pushExpr = "GREATEST(repo_last_git_push, ?)"
	}

	stmt := database.Builder.
		Update("repositories").
		Set("repo_last_git_push", squirrel.Expr(pushExpr, pushedAt)).
		Where("repo_id = ? AND repo_deleted IS NULL", repoID)

	sqlQuery, args, err := stmt.ToSql()
	if err != nil {
		return errors.Wrap(err, "Failed to create sql query")
	}

	db := dbtx.GetAccessor(ctx, s.db)

	if _, err = db.ExecContext(ctx, sqlQuery, args...); err != nil {
		return database.ProcessSQLErrorf(ctx, err, "Failed to update last git push time")
	}

	return nil
}

// GetSize returns the repo size.
func (s *RepoStore) GetSize(ctx context.Context, id int64) (int64, error) {
	query := `
		SELECT 
		    repo_size
		FROM repositories
		WHERE 
		    repo_id = $1 AND repo_deleted IS NULL
`
	db := dbtx.GetAccessor(ctx, s.db)

	var size int64
	if err := db.QueryRowContext(ctx, query, id).Scan(&size); err != nil {
		return 0, database.ProcessSQLErrorf(ctx, err, "failed to get repo size")
	}
	return size, nil
}

// GetLFSSize returns the repo LFS size.
func (s *RepoStore) GetLFSSize(ctx context.Context, id int64) (int64, error) {
	query := `
		SELECT 
		    repo_lfs_size
		FROM repositories
		WHERE 
		    repo_id = $1 AND repo_deleted IS NULL
`
	db := dbtx.GetAccessor(ctx, s.db)

	var size int64
	if err := db.QueryRowContext(ctx, query, id).Scan(&size); err != nil {
		return 0, database.ProcessSQLErrorf(ctx, err, "failed to get repo size")
	}
	return size, nil
}

// UpdateOptLock updates the active repository using the optimistic locking mechanism.
func (s *RepoStore) UpdateOptLock(
	ctx context.Context,
	repo *types.Repository,
	mutateFn func(repository *types.Repository) error,
) (*types.Repository, error) {
	return s.updateOptLock(
		ctx,
		repo,
		func(r *types.Repository) error {
			if repo.Deleted != nil {
				return gitness_store.ErrResourceNotFound
			}
			return mutateFn(r)
		},
	)
}

// updateDeletedOptLock updates a deleted repository using the optimistic locking mechanism.
func (s *RepoStore) updateDeletedOptLock(ctx context.Context,
	repo *types.Repository,
	mutateFn func(repository *types.Repository) error,
) (*types.Repository, error) {
	return s.updateOptLock(
		ctx,
		repo,
		func(r *types.Repository) error {
			if repo.Deleted == nil {
				return gitness_store.ErrResourceNotFound
			}
			return mutateFn(r)
		},
	)
}

// updateOptLock updates the repository using the optimistic locking mechanism.
func (s *RepoStore) updateOptLock(
	ctx context.Context,
	repo *types.Repository,
	mutateFn func(repository *types.Repository) error,
) (*types.Repository, error) {
	for {
		dup := *repo

		err := mutateFn(&dup)
		if err != nil {
			return nil, err
		}

		err = s.Update(ctx, &dup)
		if err == nil {
			return &dup, nil
		}
		if !errors.Is(err, gitness_store.ErrVersionConflict) {
			return nil, err
		}

		log.Ctx(ctx).Warn().
			Int64("repo.id", repo.ID).
			Err(err).
			Msg("optimistic lock conflict ABOUT TO FIND DELETED")

		repo, err = s.FindDeleted(ctx, repo.ID, repo.Deleted)
		if err != nil {
			return nil, err
		}
	}
}

// SoftDelete deletes a repo softly by setting the deleted timestamp.
func (s *RepoStore) SoftDelete(ctx context.Context, repo *types.Repository, deletedAt int64) error {
	updated, err := s.UpdateOptLock(ctx, repo, func(r *types.Repository) error {
		r.Deleted = &deletedAt
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to soft delete repo: %w", err)
	}
	// Callers (e.g. the soft-delete event) read Deleted and Version from the repo they passed in.
	*repo = *updated
	return nil
}

// Purge deletes the repo permanently.
func (s *RepoStore) Purge(ctx context.Context, id int64, deletedAt *int64) error {
	stmt := database.Builder.
		Delete("repositories").
		Where("repo_id = ?", id)

	if deletedAt != nil {
		stmt = stmt.Where("repo_deleted = ?", *deletedAt)
	} else {
		stmt = stmt.Where("repo_deleted IS NULL")
	}

	sql, args, err := stmt.ToSql()
	if err != nil {
		return fmt.Errorf("failed to convert purge repo query to sql: %w", err)
	}

	db := dbtx.GetAccessor(ctx, s.db)

	_, err = db.ExecContext(ctx, sql, args...)
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "the delete query failed")
	}

	return nil
}

// Restore restores a deleted repo.
func (s *RepoStore) Restore(
	ctx context.Context,
	repo *types.Repository,
	newIdentifier *string,
	newParentID *int64,
) (*types.Repository, error) {
	repo, err := s.updateDeletedOptLock(ctx, repo, func(r *types.Repository) error {
		r.Deleted = nil
		if newIdentifier != nil {
			r.Identifier = *newIdentifier
		}
		if newParentID != nil {
			r.ParentID = *newParentID
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return repo, nil
}

// Count of active repos in a space. if parentID (space) is zero then it will count all repositories in the system.
// Count deleted repos requires opts.DeletedBeforeOrAt filter.
func (s *RepoStore) Count(
	ctx context.Context,
	parentID int64,
	filter *types.RepoFilter,
) (int64, error) {
	if filter.Recursive {
		return s.countAll(ctx, parentID, filter)
	}
	return s.count(ctx, parentID, filter)
}

func (s *RepoStore) count(
	ctx context.Context,
	parentID int64,
	filter *types.RepoFilter,
) (int64, error) {
	stmt := database.Builder.
		Select("count(*)").
		From("repositories")

	if parentID > 0 {
		stmt = stmt.Where("repo_parent_id = ?", parentID)
	}

	stmt = applyQueryFilter(stmt, filter, s.db.DriverName())

	sql, args, err := stmt.ToSql()
	if err != nil {
		return 0, errors.Wrap(err, "Failed to convert query to sql")
	}

	db := dbtx.GetAccessor(ctx, s.db)

	var count int64
	err = db.QueryRowContext(ctx, sql, args...).Scan(&count)
	if err != nil {
		return 0, database.ProcessSQLErrorf(ctx, err, "Failed executing count query")
	}
	return count, nil
}

func (s *RepoStore) countAll(
	ctx context.Context,
	parentID int64,
	filter *types.RepoFilter,
) (int64, error) {
	db := dbtx.GetAccessor(ctx, s.db)

	spaceIDs, err := getSpaceDescendantsIDs(ctx, db, parentID)
	if err != nil {
		return 0, fmt.Errorf(
			"failed to get space descendants ids for %d: %w",
			parentID, err,
		)
	}

	stmt := database.Builder.
		Select("COUNT(repo_id)").
		From("repositories").
		Where(squirrel.Eq{"repo_parent_id": spaceIDs})

	stmt = applyQueryFilter(stmt, filter, s.db.DriverName())

	sql, args, err := stmt.ToSql()
	if err != nil {
		return 0, errors.Wrap(err, "Failed to convert query to sql")
	}

	var numRepos int64
	if err := db.GetContext(ctx, &numRepos, sql, args...); err != nil {
		return 0, database.ProcessSQLErrorf(ctx, err, "failed to count repositories")
	}

	return numRepos, nil
}

// CountByRootSpaces counts total number of repositories grouped by root spaces.
func (s *RepoStore) CountByRootSpaces(
	ctx context.Context,
) ([]types.RepositoryCount, error) {
	query := `
WITH RECURSIVE
    SpaceHierarchy(root_id, space_id, space_parent_id, space_uid) AS (
        SELECT space_id, space_id, space_parent_id, space_uid
        FROM spaces
        WHERE space_parent_id is null

        UNION

        SELECT h.root_id, s.space_id, s.space_parent_id, h.space_uid
        FROM spaces s
                 JOIN SpaceHierarchy h ON s.space_parent_id = h.space_id
    )
SELECT 
	COUNT(r.repo_id) AS total, 
	s.root_id AS root_space_id,
	s.space_uid 
FROM repositories r
JOIN SpaceHierarchy s ON s.space_id = r.repo_parent_id
GROUP BY root_space_id, s.space_uid
`

	db := dbtx.GetAccessor(ctx, s.db)

	rows, err := db.QueryxContext(ctx, query)
	if err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "failed to count repositories")
	}

	defer rows.Close()

	var result []types.RepositoryCount
	for rows.Next() {
		var count types.RepositoryCount
		if err = rows.Scan(&count.Total, &count.SpaceID, &count.SpaceUID); err != nil {
			return nil, database.ProcessSQLErrorf(ctx, err, "failed to scan row for count repositories query")
		}

		result = append(result, count)
	}

	if err = rows.Err(); err != nil {
		return nil, err
	}

	return result, nil
}

// List returns a list of active repos in a space.
// With "DeletedBeforeOrAt" filter, lists deleted repos by opts.DeletedBeforeOrAt.
func (s *RepoStore) List(
	ctx context.Context,
	spaceID int64,
	filter *types.RepoFilter,
) ([]*types.Repository, error) {
	sql, args, err := s.getListSQL(ctx, spaceID, repoColumnsForJoin, filter)
	if err != nil {
		return nil, fmt.Errorf("failed to prepare query to list repos: %w", err)
	}

	var dst []*repository
	if err := dbtx.GetAccessor(ctx, s.db).SelectContext(ctx, &dst, sql, args...); err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "failed executing custom list query")
	}

	return s.mapToRepos(ctx, dst)
}

func (s *RepoStore) getListSQL(
	ctx context.Context,
	spaceID int64,
	repoColumns string,
	filter *types.RepoFilter,
) (string, []any, error) {
	db := dbtx.GetAccessor(ctx, s.db)

	var spaceIDs []int64
	var err error

	if filter.Recursive {
		spaceIDs, err = getSpaceDescendantsIDs(ctx, db, spaceID)
		if err != nil {
			return "", nil, fmt.Errorf(
				"failed to get space descendants ids for %d: %w",
				spaceID, err,
			)
		}
	} else {
		spaceIDs = []int64{spaceID}
	}

	stmt := database.Builder.
		Select(repoColumns).
		From("repositories")

	if len(spaceIDs) == 1 {
		stmt = stmt.Where("repo_parent_id = ?", spaceIDs[0])
	} else {
		stmt = stmt.Where(squirrel.Eq{"repo_parent_id": spaceIDs})
	}

	stmt = applyQueryFilter(stmt, filter, s.db.DriverName())
	stmt = applySortFilter(stmt, filter)

	sql, args, err := stmt.ToSql()
	if err != nil {
		return "", nil, fmt.Errorf("failed to convert query to sql: %w", err)
	}

	return sql, args, nil
}

type repoSize struct {
	ID          int64  `db:"repo_id"`
	GitUID      string `db:"repo_git_uid"`
	Size        int64  `db:"repo_size"`
	LFSSize     int64  `db:"repo_lfs_size"`
	SizeUpdated int64  `db:"repo_size_updated"`
}

func (s *RepoStore) ListSizeInfos(ctx context.Context) ([]*types.RepositorySizeInfo, error) {
	stmt := database.Builder.
		Select("repo_id", "repo_git_uid", "repo_size", "repo_lfs_size", "repo_size_updated").
		From("repositories").
		Where("repo_last_git_push >= repo_size_updated").
		Where("repo_deleted IS NULL").
		Where("repo_state NOT IN (?, ?, ?)",
			enum.RepoStateGitImport,
			enum.RepoStateMigrateGitPush,
			enum.RepoStateImportFailed,
		)

	sql, args, err := stmt.ToSql()
	if err != nil {
		return nil, errors.Wrap(err, "Failed to convert query to sql")
	}

	db := dbtx.GetAccessor(ctx, s.db)

	dst := []*repoSize{}
	if err = db.SelectContext(ctx, &dst, sql, args...); err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "Failed executing custom list query")
	}

	return s.mapToRepoSizes(dst), nil
}

// allSizeInfosPageSize bounds the memory one page holds while keeping round trips low.
const allSizeInfosPageSize = 1000

// ListAllSizeInfosIter iterates size info for every non-deleted repository, unlike ListSizeInfos
// which filters to repos pushed to since their size was last updated. Pages are read as the
// sequence is consumed, so the caller never holds every repository in memory. The first page is
// read eagerly, so a query that cannot start fails here; the sequence then yields a non-nil error
// at most once and stops.
//
// Each page's cursor is closed before any of it is yielded, deliberately: the caller writes while
// consuming the sequence, and on SQLite an open read blocks a write on another pooled connection,
// so a cursor held across yields deadlocks the caller against itself.
func (s *RepoStore) ListAllSizeInfosIter(
	ctx context.Context,
) (iter.Seq2[*types.RepositorySizeInfo, error], error) {
	first, err := s.listAllSizeInfosPage(ctx, 0)
	if err != nil {
		return nil, err
	}

	return func(yield func(*types.RepositorySizeInfo, error) bool) {
		page := first
		for {
			for _, info := range page {
				if !yield(info, nil) {
					return
				}
			}

			// A short page is the last one: no repo can have an ID beyond it.
			if len(page) < allSizeInfosPageSize {
				return
			}

			// Stop on a cancelled context (job timeout or shutdown) rather than reading on.
			if ctx.Err() != nil {
				yield(nil, ctx.Err())
				return
			}

			next, err := s.listAllSizeInfosPage(ctx, page[len(page)-1].ID)
			if err != nil {
				yield(nil, err)
				return
			}
			page = next
		}
	}, nil
}

// listAllSizeInfosPage reads up to allSizeInfosPageSize rows with an ID greater than afterID.
// Keying on the primary key rather than OFFSET keeps each page one index range scan, and repos
// created or deleted mid-iteration shift no other repo between pages.
func (s *RepoStore) listAllSizeInfosPage(
	ctx context.Context,
	afterID int64,
) ([]*types.RepositorySizeInfo, error) {
	stmt := database.Builder.
		Select("repo_id", "repo_git_uid", "repo_size", "repo_lfs_size", "repo_size_updated").
		From("repositories").
		Where("repo_deleted IS NULL").
		Where("repo_state NOT IN (?, ?, ?)",
			enum.RepoStateGitImport,
			enum.RepoStateMigrateGitPush,
			enum.RepoStateImportFailed,
		).
		Where("repo_id > ?", afterID).
		OrderBy("repo_id").
		Limit(allSizeInfosPageSize)

	sql, args, err := stmt.ToSql()
	if err != nil {
		return nil, errors.Wrap(err, "Failed to convert query to sql")
	}

	db := dbtx.GetAccessor(ctx, s.db)

	dst := []*repoSize{}
	if err := db.SelectContext(ctx, &dst, sql, args...); err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "Failed executing custom list query")
	}

	return s.mapToRepoSizes(dst), nil
}

// ListAll returns a list of all repos across spaces with the provided filters.
func (s *RepoStore) ListAll(
	ctx context.Context,
	filter *types.RepoFilter,
) ([]*types.Repository, error) {
	stmt := database.Builder.
		Select(repoColumnsForJoin).
		From("repositories")

	stmt = applyQueryFilter(stmt, filter, s.db.DriverName())
	stmt = applySortFilter(stmt, filter)

	sql, args, err := stmt.ToSql()
	if err != nil {
		return nil, errors.Wrap(err, "failed to convert query to sql")
	}

	db := dbtx.GetAccessor(ctx, s.db)

	var dst []*repository
	if err = db.SelectContext(ctx, &dst, sql, args...); err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "failed executing custom list query")
	}

	return s.mapToRepos(ctx, dst)
}

// MapOfAllRepos returns a map of all repository paths per repository ID in the given space.
func (s *RepoStore) MapOfAllRepos(
	ctx context.Context,
	spaceID int64,
	recursive bool,
) (map[int64]string, error) {
	//nolint:lll
	sql := `
		WITH RECURSIVE ascendants(ascendant_space_path_id, ascendant_parent_path_id, ascendant_uid, ascendant_rank) AS (
			SELECT space_path_id, space_path_parent_id, space_path_uid, 0
			FROM space_paths
			WHERE space_path_space_id = $1 AND space_path_is_primary = TRUE

			UNION

			SELECT space_path_id, space_path_parent_id, space_path_uid, ascendant_rank + 1
			FROM space_paths
			INNER JOIN ascendants ON ascendant_parent_path_id = space_path_space_id
			WHERE space_path_is_primary = TRUE
		)
		SELECT ascendant_uid
		FROM ascendants
		ORDER BY ascendant_rank DESC`

	resultAscendants, err := dbtx.GetAccessor(ctx, s.db).QueryContext(ctx, sql, spaceID)
	if err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "failed to query space path ascendants")
	}

	defer func() {
		_ = resultAscendants.Close()
	}()

	var spacePath string

	for resultAscendants.Next() {
		var spaceIdentifier string

		if err := resultAscendants.Scan(&spaceIdentifier); err != nil {
			return nil, database.ProcessSQLErrorf(ctx, err, "failed to scan space ascendants")
		}

		spacePath = paths.Concatenate(spacePath, spaceIdentifier)
	}
	if err := resultAscendants.Err(); err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "failed go over query space ascendant results")
	}

	sql = `
		SELECT repo_id, '' as "relative_path", repo_uid
		FROM repositories
		WHERE repo_parent_id = $1 AND repo_deleted IS NULL`

	if recursive {
		//nolint:lll
		sql = `
		WITH RECURSIVE descendants(descendant_space_path_id, descendant_space_id, descendant_parent_path_id, descendant_path) AS (
			SELECT space_path_id, space_path_space_id, space_path_parent_id, ''
			FROM space_paths
			WHERE space_path_space_id = $1 AND space_path_is_primary = TRUE

			UNION

			SELECT space_path_id, space_path_space_id, space_path_parent_id, concat(descendant_path, '` + types.PathSeparatorAsString + `', space_path_uid)
			FROM space_paths
			INNER JOIN descendants ON space_path_parent_id = descendant_space_id
			WHERE space_path_is_primary = TRUE
		)
		SELECT repo_id, descendant_path as "relative_path", repo_uid
		FROM descendants
		INNER JOIN repositories ON descendant_space_id = repo_parent_id
		WHERE repo_deleted IS NULL`
	}

	result, err := dbtx.GetAccessor(ctx, s.db).QueryContext(ctx, sql, spaceID)
	if err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "failed to query repositories for path")
	}

	defer func() {
		_ = result.Close()
	}()

	mapRepos := make(map[int64]string)

	for result.Next() {
		var repoID int64
		var relativePath string
		var repoIdentifier string

		if err := result.Scan(&repoID, &relativePath, &repoIdentifier); err != nil {
			return nil, database.ProcessSQLErrorf(ctx, err, "failed to scan")
		}

		repoPath := paths.Concatenate(
			spacePath,
			strings.Trim(relativePath, types.PathSeparatorAsString),
			repoIdentifier,
		)

		mapRepos[repoID] = repoPath
	}
	if err := result.Err(); err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "failed go over query results")
	}

	return mapRepos, nil
}

func (s *RepoStore) UpdateNumForks(ctx context.Context, repoID int64, delta int64) error {
	query := "UPDATE repositories SET repo_num_forks = repo_num_forks + $1 WHERE repo_id = $2"

	if _, err := dbtx.GetAccessor(ctx, s.db).ExecContext(ctx, query, delta, repoID); err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed updating number of forks")
	}

	return nil
}

func (s *RepoStore) ClearForkID(ctx context.Context, repoUpstreamID int64) error {
	stmt := database.Builder.Update("repositories").
		Set("repo_fork_id", 0).
		Where("repo_fork_id = ?", repoUpstreamID)

	sql, args, err := stmt.ToSql()
	if err != nil {
		return errors.Wrap(err, "failed to convert query to sql")
	}

	db := dbtx.GetAccessor(ctx, s.db)
	_, err = db.ExecContext(ctx, sql, args...)
	if err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed to clear fork ID")
	}

	return nil
}

func (s *RepoStore) UpdateParent(ctx context.Context, currentParentID, newParentID int64) (int64, error) {
	stmt := database.Builder.Update("repositories").
		Set("repo_parent_id", newParentID).
		Set("repo_updated", time.Now().UnixMilli()).
		Where("repo_parent_id = ?", currentParentID)

	sql, args, err := stmt.ToSql()
	if err != nil {
		return 0, errors.Wrap(err, "failed to convert query to sql")
	}

	db := dbtx.GetAccessor(ctx, s.db)
	result, err := db.ExecContext(ctx, sql, args...)
	if err != nil {
		return 0, database.ProcessSQLErrorf(ctx, err, "failed to update parent ID for repos")
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return 0, database.ProcessSQLErrorf(ctx, err, "failed to get number of updated rows")
	}

	return rows, nil
}

// ListIDsByParentSpaceIDs returns the IDs of all repos directly parented by any of the given spaces.
func (s *RepoStore) ListIDsByParentSpaceIDs(ctx context.Context, spaceIDs []int64) ([]int64, error) {
	if len(spaceIDs) == 0 {
		return []int64{}, nil
	}

	stmt := database.Builder.
		Select("repo_id").
		From("repositories").
		Where(squirrel.Eq{"repo_parent_id": spaceIDs})

	sql, args, err := stmt.ToSql()
	if err != nil {
		return nil, errors.Wrap(err, "failed to convert query to sql")
	}

	db := dbtx.GetAccessor(ctx, s.db)

	var ids []int64
	if err := db.SelectContext(ctx, &ids, sql, args...); err != nil {
		return nil, database.ProcessSQLErrorf(ctx, err, "failed to list repo IDs by parent spaces")
	}

	return ids, nil
}

// UpdateRootSpace sets the root space id and identifier for all given repos.
func (s *RepoStore) UpdateRootSpace(
	ctx context.Context,
	repoIDs []int64,
	rootSpaceID int64,
	rootSpaceIdentifier string,
) error {
	if len(repoIDs) == 0 {
		return nil
	}

	// deliberately not touching repo_updated: this is a bulk propagation, and
	// stamping every row with the same timestamp would collapse their sort order.
	stmt := database.Builder.
		Update("repositories").
		Set("repo_root_space_id", rootSpaceID).
		Set("repo_root_space_identifier", rootSpaceIdentifier).
		Where(squirrel.Eq{"repo_id": repoIDs})

	sql, args, err := stmt.ToSql()
	if err != nil {
		return errors.Wrap(err, "failed to convert query to sql")
	}

	db := dbtx.GetAccessor(ctx, s.db)
	if _, err := db.ExecContext(ctx, sql, args...); err != nil {
		return database.ProcessSQLErrorf(ctx, err, "failed to update root space for repos")
	}

	return nil
}

func (s *RepoStore) mapToRepo(
	ctx context.Context,
	in *repository,
) (*types.Repository, error) {
	var err error

	t := enum.RepoTypeNormal
	if in.Type.Valid {
		t = enum.RepoType(in.Type.String)
	}

	res := &types.Repository{
		ID:                  in.ID,
		Version:             in.Version,
		ParentID:            in.ParentID,
		Identifier:          in.Identifier,
		Description:         in.Description,
		RootSpaceID:         in.RootSpaceID,
		RootSpaceIdentifier: in.RootSpaceIdentifier,
		Created:             in.Created,
		CreatedBy:           in.CreatedBy,
		Updated:             in.Updated,
		Deleted:             in.Deleted.Ptr(),
		LastGITPush:         in.LastGITPush,
		Size:                in.Size,
		LFSSize:             in.SizeLFS,
		SizeUpdated:         in.SizeUpdated,
		GitUID:              in.GitUID,
		DefaultBranch:       in.DefaultBranch,
		ForkID:              in.ForkID.Int64,
		PullReqSeq:          in.PullReqSeq,
		NumForks:            in.NumForks,
		NumPulls:            in.NumPulls,
		NumClosedPulls:      in.NumClosedPulls,
		NumOpenPulls:        in.NumOpenPulls,
		NumMergedPulls:      in.NumMergedPulls,
		State:               in.State,
		IsEmpty:             in.IsEmpty,
		Tags:                in.Tags,
		Type:                t,
		Language:            in.Language,
		LOC:                 in.LOC,
		// Path: is set below
	}

	res.Path, err = s.getRepoPath(ctx, in.ParentID, in.Identifier)
	if err != nil {
		return nil, err
	}

	return res, nil
}

func (s *RepoStore) getRepoPath(ctx context.Context, parentID int64, repoIdentifier string) (string, error) {
	spacePath, err := s.spacePathStore.FindPrimaryBySpaceID(ctx, parentID)
	// try to re-create the space path if it was soft deleted.
	if errors.Is(err, gitness_store.ErrResourceNotFound) {
		sPath, err := getPathForDeletedSpace(ctx, s.db, parentID)
		if err != nil {
			return "", fmt.Errorf("failed to get primary path of soft deleted space %d: %w", parentID, err)
		}
		return paths.Concatenate(sPath, repoIdentifier), nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to get primary path for space %d: %w", parentID, err)
	}
	return paths.Concatenate(spacePath.Value, repoIdentifier), nil
}

func (s *RepoStore) mapToRepos(
	ctx context.Context,
	repos []*repository,
) ([]*types.Repository, error) {
	var err error
	res := make([]*types.Repository, len(repos))
	for i := range repos {
		res[i], err = s.mapToRepo(ctx, repos[i])
		if err != nil {
			return nil, err
		}
	}
	return res, nil
}

func (s *RepoStore) mapToRepoSize(
	in *repoSize,
) *types.RepositorySizeInfo {
	return &types.RepositorySizeInfo{
		ID:          in.ID,
		GitUID:      in.GitUID,
		Size:        in.Size,
		LFSSize:     in.LFSSize,
		SizeUpdated: in.SizeUpdated,
	}
}

func (s *RepoStore) mapToRepoSizes(
	repoSizes []*repoSize,
) []*types.RepositorySizeInfo {
	res := make([]*types.RepositorySizeInfo, len(repoSizes))
	for i := range repoSizes {
		res[i] = s.mapToRepoSize(repoSizes[i])
	}
	return res
}

func mapToInternalRepo(in *types.Repository) *repository {
	return &repository{
		ID:                  in.ID,
		Version:             in.Version,
		ParentID:            in.ParentID,
		Identifier:          in.Identifier,
		Description:         in.Description,
		RootSpaceID:         in.RootSpaceID,
		RootSpaceIdentifier: in.RootSpaceIdentifier,
		Created:             in.Created,
		CreatedBy:           in.CreatedBy,
		Updated:             in.Updated,
		Deleted:             null.IntFromPtr(in.Deleted),
		LastGITPush:         in.LastGITPush,
		Size:                in.Size,
		SizeUpdated:         in.SizeUpdated,
		GitUID:              in.GitUID,
		DefaultBranch:       in.DefaultBranch,
		ForkID:              null.NewInt(in.ForkID, true),
		PullReqSeq:          in.PullReqSeq,
		NumForks:            in.NumForks,
		NumPulls:            in.NumPulls,
		NumClosedPulls:      in.NumClosedPulls,
		NumOpenPulls:        in.NumOpenPulls,
		NumMergedPulls:      in.NumMergedPulls,
		State:               in.State,
		IsEmpty:             in.IsEmpty,
		Tags:                in.Tags,
		Type:                null.NewString(string(in.Type), in.Type != ""),
		Language:            in.Language,
		LOC:                 in.LOC,
	}
}

func applyQueryFilter(
	stmt squirrel.SelectBuilder,
	filter *types.RepoFilter,
	driverName string,
) squirrel.SelectBuilder {
	if len(filter.Identifiers) > 0 {
		identifiers := make([]string, len(filter.Identifiers))
		for i, id := range filter.Identifiers {
			identifiers[i] = strings.ToLower(id)
		}
		stmt = stmt.Where(squirrel.Eq{"LOWER(repo_uid)": identifiers})
	}

	if filter.Query != "" {
		stmt = stmt.Where(PartialMatch("repo_uid", filter.Query))
	}
	//nolint:gocritic
	if filter.DeletedAt != nil {
		stmt = stmt.Where("repo_deleted = ?", filter.DeletedAt)
	} else if filter.DeletedBeforeOrAt != nil {
		stmt = stmt.Where("repo_deleted <= ?", filter.DeletedBeforeOrAt)
	} else {
		stmt = stmt.Where("repo_deleted IS NULL")
	}

	if filter.OnlyFavoritesFor != nil {
		stmt = stmt.
			InnerJoin("favorite_repos ON favorite_repos.favorite_repo_id = repositories.repo_id").
			Where("favorite_repos.favorite_principal_id = ?", *filter.OnlyFavoritesFor)
	}

	stmt = applyRepoTypeFilter(stmt, filter.Types)

	stmt = applyLanguageFilter(stmt, filter.Languages)

	return applyTagsFilter(stmt, filter, driverName)
}

// applyLanguageFilter keeps repositories using at least one of the requested
// languages. Empty list keeps all; matching is case-insensitive and ORed.
func applyLanguageFilter(stmt squirrel.SelectBuilder, languages []string) squirrel.SelectBuilder {
	if len(languages) == 0 {
		return stmt
	}

	placeholders := make([]string, len(languages))
	args := make([]any, len(languages))
	for i, language := range languages {
		placeholders[i] = "?"
		args[i] = strings.ToLower(language)
	}

	expr := "EXISTS (SELECT 1 FROM repo_languages" +
		" WHERE repo_lang_repo_id = repositories.repo_id" +
		" AND LOWER(repo_lang_language) IN (" + strings.Join(placeholders, ",") + "))"

	return stmt.Where(squirrel.Expr(expr, args...))
}

// applyRepoTypeFilter limits the query to the requested types.
// An empty list leaves every type in place. Native repositories are stored with a null type.
func applyRepoTypeFilter(stmt squirrel.SelectBuilder, repoTypes []enum.RepoType) squirrel.SelectBuilder {
	if len(repoTypes) == 0 {
		return stmt
	}

	ors := make(squirrel.Or, 0, len(repoTypes))
	for _, repoType := range repoTypes {
		if repoType == enum.RepoTypeNormal {
			ors = append(ors, squirrel.Expr("COALESCE(repo_type, '') = ''"))
			continue
		}
		ors = append(ors, squirrel.Eq{"repo_type": repoType})
	}

	return stmt.Where(ors)
}

func applyTagsFilter(
	stmt squirrel.SelectBuilder,
	filter *types.RepoFilter,
	driverName string,
) squirrel.SelectBuilder {
	if len(filter.Tags) == 0 {
		return stmt
	}

	ors := squirrel.Or{}

	if driverName == PostgresDriverName {
		for k, vs := range filter.Tags {
			// key-only filter
			if len(vs) == 0 {
				ors = append(ors, squirrel.Expr("repo_tags ?? ?", k))
				continue
			}

			// key-value filter
			for _, v := range vs {
				data, _ := json.Marshal(map[string]string{k: v})
				ors = append(
					ors,
					squirrel.Expr("repo_tags @> ?::jsonb", string(data)),
				)
			}
		}

		if len(ors) > 0 {
			stmt = stmt.Where(ors)
		}
		return stmt
	}

	for k, vs := range filter.Tags {
		// key-only filter
		if len(vs) == 0 {
			ors = append(ors,
				squirrel.Expr("EXISTS (SELECT 1 FROM json_each(repo_tags) WHERE json_each.key = ?)", k),
			)
			continue
		}

		// key-value filters
		for _, v := range vs {
			if k == "" {
				// special case: empty key
				ors = append(ors,
					squirrel.Expr(
						"EXISTS (SELECT 1 FROM json_each(repo_tags) WHERE json_each.key = '' AND json_each.value = ?)",
						v,
					),
				)
			} else {
				ors = append(ors,
					squirrel.Expr("json_extract(repo_tags, '$.' || ?) = ?", k, v),
				)
			}
		}
	}

	if len(ors) > 0 {
		stmt = stmt.Where(ors)
	}

	return stmt
}

func applySortFilter(stmt squirrel.SelectBuilder, filter *types.RepoFilter) squirrel.SelectBuilder {
	stmt = stmt.Limit(database.Limit(filter.Size))
	stmt = stmt.Offset(database.Offset(filter.Page, filter.Size))

	switch filter.Sort {
	// TODO [CODE-1363]: remove after identifier migration.
	case enum.RepoAttrUID, enum.RepoAttrIdentifier, enum.RepoAttrNone:
		// NOTE: string concatenation is safe because the
		// order attribute is an enum and is not user-defined,
		// and is therefore not subject to injection attacks.
		stmt = stmt.OrderBy("LOWER(repo_uid) " + filter.Order.String())
	case enum.RepoAttrCreated:
		stmt = stmt.OrderBy("repo_created " + filter.Order.String())
	case enum.RepoAttrUpdated:
		stmt = stmt.OrderBy("repo_updated " + filter.Order.String())
	case enum.RepoAttrDeleted:
		stmt = stmt.OrderBy("repo_deleted " + filter.Order.String())
	case enum.RepoAttrLastGITPush:
		stmt = stmt.OrderBy("repo_last_git_push " + filter.Order.String())
	}

	return stmt
}
