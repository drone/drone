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

package codeowners

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/harness/gitness/app/services/usergroup"
	"github.com/harness/gitness/app/store"
	"github.com/harness/gitness/errors"
	"github.com/harness/gitness/git"
	"github.com/harness/gitness/git/api"
	gitness_store "github.com/harness/gitness/store"
	"github.com/harness/gitness/types"
	"github.com/harness/gitness/types/enum"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/rs/zerolog/log"
	"golang.org/x/exp/slices"
)

const (
	oneMegabyte = 1048576
	// maxGetContentFileSize specifies the maximum number of bytes a file content response contains.
	// If a file is any larger, the content is truncated.
	maxGetContentFileSize = oneMegabyte * 4 // 4 MB
	// userGroupPrefixMarker is a prefix which will be used to identify if a given codeowner is usergroup.
	userGroupPrefixMarker = "@"
)

var (
	ErrNotFound = errors.New("file not found")

	// escapableControlCharactersInPattern are control characters that are used to
	// control the parsing of the codeowners file.
	escapableControlCharactersInPattern = []rune{' ', '\t', '#'}
	// escapableSpecialCharactersInPattern are special characters that are available in the pattern syntax
	// to allow for more complex pattern matching.
	escapableSpecialCharactersInPattern  = []rune{'*', '?', '[', ']', '{', '}', '-', '!', '^'}
	ErrFileParseInvalidEscapingInPattern = errors.New(
		"a pattern requires '\\' to be escaped with another '\\', or used to escape control characters " +
			"[space, tab, '#'] or any of the available special characters " +
			"['*', '?', '[', ']', '{', '}', '-', '!', '^']",
	)
	ErrFileParseTrailingBackslashInPattern = errors.New("a pattern can't end with a trailing '\\'")
)

// TooLargeError represents an error if codeowners file is too large.
type TooLargeError struct {
	FileSize int64
}

func (e *TooLargeError) Error() string {
	return fmt.Sprintf(
		"The repository's CODEOWNERS file size %.2fMB exceeds the maximum supported size of %dMB",
		float32(e.FileSize)/oneMegabyte,
		maxGetContentFileSize/oneMegabyte,
	)
}

//nolint:errorlint // the purpose of this method is to check whether the target itself is of this type.
func (e *TooLargeError) Is(target error) bool {
	_, ok := target.(*TooLargeError)
	return ok
}

// FileParseError represents an error if codeowners file is not parsable.
type FileParseError struct {
	LineNumber int64
	Line       string
	Err        error
}

func (e *FileParseError) Error() string {
	return fmt.Sprintf(
		"The repository's CODEOWNERS file has an error at line %d: %s", e.LineNumber, e.Err,
	)
}

func (e *FileParseError) Unwrap() error {
	return e.Err
}

func (e *FileParseError) Is(target error) bool {
	_, ok := target.(*FileParseError)
	return ok
}

// InvalidFileTypeError represents an error if the CODEOWNERS path resolves to a tree node that
// can't be read as a regular file (e.g. a symlink, directory or submodule).
type InvalidFileTypeError struct {
	Mode git.TreeNodeMode
}

func (e *InvalidFileTypeError) Error() string {
	return fmt.Sprintf(
		"The repository's CODEOWNERS file is of type %q but a regular file is required",
		e.Mode,
	)
}

//nolint:errorlint // the purpose of this method is to check whether the target itself is of this type.
func (e *InvalidFileTypeError) Is(target error) bool {
	_, ok := target.(*InvalidFileTypeError)
	return ok
}

type Config struct {
	FilePaths []string
}

type Service struct {
	repoStore         store.RepoStore
	git               git.Interface
	principalStore    store.PrincipalStore
	config            Config
	userGroupResolver usergroup.Resolver
}

type File struct {
	Content   string
	SHA       string
	TotalSize int64
}

type CodeOwners struct {
	FileSHA string
	Entries []Entry
}

type Entry struct {
	// LineNumber is the line number of the code owners entry.
	LineNumber int64

	// Pattern is a glob star pattern used to match the entry against a given file path.
	Pattern string
	// Owners is the list of owners for the given pattern.
	// NOTE: Could be empty in case of an entry that clears previously defined ownerships.
	Owners []string
}

// IsOwnershipReset returns true iff the entry resets any previously defined ownerships.
func (e *Entry) IsOwnershipReset() bool {
	return len(e.Owners) == 0
}

type Evaluation struct {
	EvaluationEntries []EvaluationEntry
	FileSha           string
	// Incomplete reports that at least one code owner could not be resolved for a reason other than
	// not existing, so the entries are only part of the picture.
	Incomplete bool
}

type EvaluationEntry struct {
	LineNumber           int64
	Pattern              string
	UserEvaluations      []UserEvaluation
	UserGroupEvaluations []UserGroupEvaluation
}

type UserGroupEvaluation struct {
	ID         int64
	Identifier string
	Name       string
	// Members are all users of the group, independent of whether they reviewed the pull request.
	Members []types.PrincipalInfo
	// Evaluations only lists the members who reviewed the pull request.
	Evaluations []UserEvaluation
}

type UserEvaluation struct {
	Owner          types.PrincipalInfo
	ReviewDecision enum.PullReqReviewDecision
	ReviewSHA      string
}

func New(
	repoStore store.RepoStore,
	git git.Interface,
	config Config,
	principalStore store.PrincipalStore,
	userGroupResolver usergroup.Resolver,
) *Service {
	service := &Service{
		repoStore:         repoStore,
		git:               git,
		config:            config,
		principalStore:    principalStore,
		userGroupResolver: userGroupResolver,
	}
	return service
}

// GetRaw returns the CODEOWNERS file of the repository at the given ref exactly as committed,
// including comments and blank lines. An empty ref resolves to the default branch.
func (s *Service) GetRaw(
	ctx context.Context,
	repo *types.RepositoryCore,
	ref string,
) (*File, error) {
	file, err := s.getCodeOwnerFile(ctx, repo, ref)
	if err != nil {
		return nil, fmt.Errorf("failed to get CODEOWNERS file: %w", err)
	}
	if file.TotalSize > maxGetContentFileSize {
		return nil, &TooLargeError{FileSize: file.TotalSize}
	}

	return file, nil
}

func (s *Service) get(
	ctx context.Context,
	repo *types.RepositoryCore,
	ref string,
) (*CodeOwners, error) {
	file, err := s.GetRaw(ctx, repo, ref)
	if err != nil {
		return nil, err
	}

	entries, err := s.parseCodeOwnerFile(file.Content)
	if err != nil {
		return nil, fmt.Errorf("failed to parse codeowner %w", err)
	}

	return &CodeOwners{
		FileSHA: file.SHA,
		Entries: entries,
	}, nil
}

func (s *Service) parseCodeOwnerFile(content string) ([]Entry, error) {
	var lineNumber int64
	var entries []Entry
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		lineNumber++
		originalLine := scanner.Text()

		line := strings.TrimSpace(originalLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		isSeparator := func(r rune) bool { return r == ' ' || r == '\t' }
		lineAsRunes := []rune(line)
		pattern := strings.Builder{}

		// important to iterate over runes and not bytes to support utf-8 encoding.
		for len(lineAsRunes) > 0 {
			if isSeparator(lineAsRunes[0]) || lineAsRunes[0] == '#' {
				break
			}

			if lineAsRunes[0] == '\\' {
				// ensure pattern doesn't end with trailing backslash.
				if len(lineAsRunes) == 1 {
					return nil, &FileParseError{
						LineNumber: lineNumber,
						Line:       originalLine,
						Err:        ErrFileParseTrailingBackslashInPattern,
					}
				}

				switch {
				// escape character and special characters need to stay escaped ("\\", "\*", ...)
				case lineAsRunes[1] == '\\' || slices.Contains(escapableSpecialCharactersInPattern, lineAsRunes[1]):
					pattern.WriteRune('\\')
					lineAsRunes = lineAsRunes[1:]

				// control characters aren't special characters in pattern syntax, so escaping should be removed.
				case slices.Contains(escapableControlCharactersInPattern, lineAsRunes[1]):
					lineAsRunes = lineAsRunes[1:]

				default:
					return nil, &FileParseError{
						LineNumber: lineNumber,
						Line:       originalLine,
						Err:        ErrFileParseInvalidEscapingInPattern,
					}
				}
			}

			pattern.WriteRune(lineAsRunes[0])
			lineAsRunes = lineAsRunes[1:]
		}

		// remove inline comment (can't be escaped in owners, only pattern supports escaping)
		if i := slices.Index(lineAsRunes, '#'); i >= 0 {
			lineAsRunes = lineAsRunes[:i]
		}

		entries = append(entries, Entry{
			LineNumber: lineNumber,
			Pattern:    pattern.String(),
			// could be empty list in case of removing ownership
			Owners: strings.FieldsFunc(string(lineAsRunes), isSeparator),
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error reading input: %w", err)
	}

	return entries, nil
}

func (s *Service) getCodeOwnerFile(
	ctx context.Context,
	repo *types.RepositoryCore,
	ref string,
) (*File, error) {
	params := git.CreateReadParams(repo)
	if ref == "" {
		ref = api.BranchPrefix + repo.DefaultBranch
	}
	node, err := s.getCodeOwnerFileNode(ctx, params, ref)
	if err != nil {
		return nil, fmt.Errorf("failed to get CODEOWNERS file node: %w", err)
	}
	// An executable file is still a readable blob, so it's accepted like a regular file.
	// Other modes (symlink, tree, submodule) can't be read as a CODEOWNERS file.
	if node.Node.Mode != git.TreeNodeModeFile && node.Node.Mode != git.TreeNodeModeExec {
		return nil, &InvalidFileTypeError{Mode: node.Node.Mode}
	}

	output, err := s.git.GetBlob(ctx, &git.GetBlobParams{
		ReadParams: params,
		SHA:        node.Node.SHA,
		SizeLimit:  maxGetContentFileSize,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get blob: %w", err)
	}

	defer func() {
		if err := output.Content.Close(); err != nil {
			log.Ctx(ctx).Warn().Err(err).Msgf("failed to close blob content reader.")
		}
	}()

	content, err := io.ReadAll(output.Content)
	if err != nil {
		return nil, fmt.Errorf("failed to read blob content: %w", err)
	}

	return &File{
		Content:   string(content),
		SHA:       output.SHA.String(),
		TotalSize: output.Size,
	}, nil
}

func (s *Service) getCodeOwnerFileNode(
	ctx context.Context,
	params git.ReadParams,
	ref string,
) (*git.GetTreeNodeOutput, error) {
	// iterating over multiple possible CODEOWNERS file path to get the file
	// todo: once we have api to get multi file we can simplify
	for _, path := range s.config.FilePaths {
		node, err := s.git.GetTreeNode(ctx, &git.GetTreeNodeParams{
			ReadParams: params,
			GitREF:     ref,
			Path:       path,
		})
		if errors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("failed to get tree node: %w", err)
		}

		log.Ctx(ctx).Debug().Msgf("using CODEOWNERS file from path %s", path)

		return node, nil
	}

	log.Ctx(ctx).Debug().Msgf("CODEOWNERS file not found in any of the configured paths: %v", s.config.FilePaths)
	return nil, fmt.Errorf("failed to find CODEOWNERS: %w", ErrNotFound)
}

func (s *Service) GetApplicableCodeOwners(
	ctx context.Context,
	repo *types.RepositoryCore,
	targetBranch string,
	baseRef string,
	headRef string,
) (*CodeOwners, error) {
	owners, err := s.get(ctx, repo, targetBranch)
	if err != nil {
		return nil, err
	}

	diffFileNames, err := s.git.DiffFileNames(ctx, &git.DiffParams{
		ReadParams: git.CreateReadParams(repo),
		BaseRef:    baseRef, // MergeBaseSHA,
		HeadRef:    headRef, // SourceSHA,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get diff file stat: %w", err)
	}

	entryIDs := map[int]struct{}{}
	for _, file := range diffFileNames.Files {
		// last rule that matches wins (hence simply go in reverse order)
		for i := len(owners.Entries) - 1; i >= 0; i-- {
			pattern := owners.Entries[i].Pattern
			if ok, err := match(pattern, file); err != nil {
				return nil, fmt.Errorf("failed to match pattern %q for file %q: %w", pattern, file, err)
			} else if ok {
				entryIDs[i] = struct{}{}
				break
			}
		}
	}

	filteredEntries := make([]Entry, 0, len(entryIDs))
	for i := range entryIDs {
		if !owners.Entries[i].IsOwnershipReset() {
			filteredEntries = append(filteredEntries, owners.Entries[i])
		}
	}

	// sort output to match order of occurrence in source CODEOWNERS file
	sort.Slice(
		filteredEntries,
		func(i, j int) bool { return filteredEntries[i].LineNumber <= filteredEntries[j].LineNumber },
	)

	return &CodeOwners{
		FileSHA: owners.FileSHA,
		Entries: filteredEntries,
	}, err
}

// Evaluate evaluates the code owners for a given pull request.
//
//nolint:gocognit
func (s *Service) Evaluate(
	ctx context.Context,
	repo *types.RepositoryCore,
	pr *types.PullReq,
	reviewers []*types.PullReqReviewer,
) (*Evaluation, error) {
	owners, err := s.GetApplicableCodeOwners(
		ctx, repo, pr.TargetBranch, pr.MergeBaseSHA, pr.SourceSHA,
	)
	if err != nil {
		return &Evaluation{}, fmt.Errorf("failed to get codeOwners: %w", err)
	}

	if owners == nil || len(owners.Entries) == 0 {
		return &Evaluation{}, nil
	}

	evaluationEntries := make([]EvaluationEntry, 0, len(owners.Entries))
	incomplete := false

	for _, entry := range owners.Entries {
		userEvaluations := make([]UserEvaluation, 0, len(owners.Entries))
		userGroupEvaluations := make([]UserGroupEvaluation, 0, len(owners.Entries))

		for _, owner := range entry.Owners {
			// user group identifier specified codeowner
			if userGroupOwner, ok := ParseUserGroupOwner(owner); ok {
				userGroupEvaluation, err := s.resolveUserGroupCodeOwner(ctx, userGroupOwner, reviewers)
				if errors.Is(err, usergroup.ErrNotFound) {
					log.Ctx(ctx).Debug().Msgf("user group %q not found", userGroupOwner)
					continue
				}
				if err != nil {
					log.Ctx(ctx).Warn().Err(err).Msgf("failed to resolve usergroup %q", userGroupOwner)
					incomplete = true
					continue
				}

				userGroupEvaluations = append(userGroupEvaluations, *userGroupEvaluation)
				continue
			}

			// user email specified codeowner
			userCodeOwner, err := s.resolveUserCodeOwnerByEmail(ctx, owner, reviewers)
			if errors.Is(err, gitness_store.ErrResourceNotFound) {
				log.Ctx(ctx).Debug().Msgf("user %q not found in database hence skipping for code owner", owner)
				continue
			}
			if err != nil {
				log.Ctx(ctx).Warn().Err(err).Msgf("error resolving user by email : %q", owner)
				incomplete = true
				continue
			}

			if pr.CreatedBy == userCodeOwner.Owner.ID {
				continue
			}

			userEvaluations = append(userEvaluations, *userCodeOwner)
		}

		if len(userEvaluations) != 0 || len(userGroupEvaluations) != 0 {
			evaluationEntries = append(evaluationEntries, EvaluationEntry{
				LineNumber:           entry.LineNumber,
				Pattern:              entry.Pattern,
				UserEvaluations:      userEvaluations,
				UserGroupEvaluations: userGroupEvaluations,
			})
		}
	}

	return &Evaluation{
		EvaluationEntries: evaluationEntries,
		FileSha:           owners.FileSHA,
		Incomplete:        incomplete,
	}, nil
}

func (s *Service) resolveUserGroupCodeOwner(
	ctx context.Context,
	owner string,
	reviewers []*types.PullReqReviewer,
) (*UserGroupEvaluation, error) {
	userGroup, err := s.userGroupResolver.Resolve(ctx, owner)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve usergroup : %w", err)
	}

	principalInfos, err := s.principalStore.FindManyByUID(ctx, userGroup.Users)
	if err != nil {
		return nil, fmt.Errorf(
			"error finding user by uids %v for usergroup %s: %w",
			userGroup.Users, userGroup.Identifier, err,
		)
	}

	members := make([]types.PrincipalInfo, 0, len(principalInfos))
	userEvaluations := make([]UserEvaluation, 0, len(userGroup.Users))
	for _, principalInfo := range principalInfos {
		members = append(members, *principalInfo.ToPrincipalInfo())

		pullreqReviewer := findReviewerInList(principalInfo.Email, principalInfo.UID, reviewers)
		// Only append a user from the user group to the evaluations if they have reviewed a pullreq.
		if pullreqReviewer != nil {
			userEvaluations = append(userEvaluations,
				UserEvaluation{
					Owner:          pullreqReviewer.Reviewer,
					ReviewDecision: pullreqReviewer.ReviewDecision,
					ReviewSHA:      pullreqReviewer.SHA,
				},
			)
			continue
		}
	}

	userGroupEvaluation := &UserGroupEvaluation{
		ID:          userGroup.ID,
		Identifier:  userGroup.Identifier,
		Name:        userGroup.Name,
		Members:     members,
		Evaluations: userEvaluations,
	}

	return userGroupEvaluation, nil
}

func (s *Service) resolveUserCodeOwnerByEmail(
	ctx context.Context,
	owner string,
	reviewers []*types.PullReqReviewer,
) (*UserEvaluation, error) {
	pullreqReviewer := findReviewerInList(owner, "", reviewers)
	if pullreqReviewer != nil {
		return &UserEvaluation{
			Owner:          pullreqReviewer.Reviewer,
			ReviewDecision: pullreqReviewer.ReviewDecision,
			ReviewSHA:      pullreqReviewer.SHA,
		}, nil
	}
	principal, err := s.principalStore.FindByEmail(ctx, owner)
	if err != nil {
		return nil, fmt.Errorf("error finding user by email: %w", err)
	}
	return &UserEvaluation{
		Owner: *principal.ToPrincipalInfo(),
	}, nil
}

// Validate validates the CODEOWNERS file of the repository at the given ref.
// An empty ref resolves to the default branch. Problems with the file itself (too large,
// unparsable, unknown owners, bad patterns) are returned as violations, not as errors.
func (s *Service) Validate(
	ctx context.Context,
	repo *types.RepositoryCore,
	ref string,
) (*types.CodeOwnersValidation, error) {
	file, err := s.getCodeOwnerFile(ctx, repo, ref)
	if err != nil {
		return nil, fmt.Errorf("failed to get CODEOWNERS file: %w", err)
	}

	if file.TotalSize > maxGetContentFileSize {
		return fileTooLargeValidation(file.TotalSize), nil
	}

	return s.ValidateContent(ctx, []byte(file.Content))
}

func fileTooLargeValidation(size int64) *types.CodeOwnersValidation {
	var validation types.CodeOwnersValidation
	validation.Add(enum.CodeOwnerViolationCodeFileTooLarge, (&TooLargeError{FileSize: size}).Error())
	return &validation
}

// ValidateContent validates raw CODEOWNERS content. Size and parse problems are reported as
// violations; only failures to look up owners (principal store, user group resolver) return an error,
// so that an outage can't be mistaken for an unknown owner.
func (s *Service) ValidateContent(
	ctx context.Context,
	content []byte,
) (*types.CodeOwnersValidation, error) {
	if len(content) > maxGetContentFileSize {
		return fileTooLargeValidation(int64(len(content))), nil
	}

	entries, err := s.parseCodeOwnerFile(string(content))
	if err != nil {
		var parseErr *FileParseError
		if errors.As(err, &parseErr) {
			var validation types.CodeOwnersValidation
			validation.AddAtLine(enum.CodeOwnerViolationCodeFileParseError, parseErr.LineNumber, parseErr.Err.Error())
			return &validation, nil
		}
		return nil, fmt.Errorf("failed to parse codeowner file: %w", err)
	}

	var codeOwnerValidation types.CodeOwnersValidation
	validatedOwners := make(map[string]struct{}) // tracks resolved owners
	for _, entry := range entries {
		// check for users and user groups in file
		for _, owner := range entry.Owners {
			if _, validated := validatedOwners[owner]; validated {
				continue
			}
			validatedOwners[owner] = struct{}{}

			if err := s.validateOwner(ctx, &codeOwnerValidation, entry.LineNumber, owner); err != nil {
				return nil, err
			}
		}

		// check for pattern
		if entry.Pattern == "" {
			codeOwnerValidation.AddAtLine(enum.CodeOwnerViolationCodePatternEmpty, entry.LineNumber, "empty pattern")
			continue
		}

		if !doublestar.ValidatePathPattern(entry.Pattern) {
			codeOwnerValidation.AddfAtLine(enum.CodeOwnerViolationCodePatternInvalid, entry.LineNumber,
				"pattern %q is invalid", entry.Pattern)
		}
	}

	return &codeOwnerValidation, nil
}

// validateOwner records a violation if the owner doesn't exist and returns an error only if the lookup failed.
func (s *Service) validateOwner(
	ctx context.Context,
	validation *types.CodeOwnersValidation,
	line int64,
	owner string,
) error {
	if usrGrpOwner, ok := ParseUserGroupOwner(owner); ok { // user group owner
		_, err := s.userGroupResolver.Resolve(ctx, usrGrpOwner)
		switch {
		case errors.Is(err, usergroup.ErrNotFound):
			validation.AddfAtLine(enum.CodeOwnerViolationCodeUserGroupNotFound, line,
				"usergroup %q not found", usrGrpOwner)
		case err != nil:
			return fmt.Errorf("error encountered resolving user group %q: %w", usrGrpOwner, err)
		}
		return nil
	}

	// user owner
	_, err := s.principalStore.FindByEmail(ctx, owner)
	switch {
	case errors.Is(err, gitness_store.ErrResourceNotFound):
		validation.AddfAtLine(enum.CodeOwnerViolationCodeUserNotFound, line, "user %q not found", owner)
	case err != nil:
		return fmt.Errorf("error encountered fetching user %q by email: %w", owner, err)
	}
	return nil
}

func findReviewerInList(email string, uid string, reviewers []*types.PullReqReviewer) *types.PullReqReviewer {
	for _, reviewer := range reviewers {
		if uid == reviewer.Reviewer.UID || strings.EqualFold(email, reviewer.Reviewer.Email) {
			return reviewer
		}
	}

	return nil
}

// Match matches a file path against the provided CODEOWNERS pattern.
// The code follows the .gitignore syntax closely (similar to github):
// https://git-scm.com/docs/gitignore#_pattern_format
func match(pattern string, path string) (bool, error) {
	if pattern == "" {
		return false, fmt.Errorf("empty pattern not allowed")
	}
	if path == "" {
		return false, fmt.Errorf("empty path not allowed")
	}

	// catch easy cases immediately to simplify code
	if pattern == "/" || pattern == "*" || pattern == "**" {
		return true, nil
	}

	// cleanup path to simplify matching (always start with "/" and remove trailing "/")
	if path[0] != '/' {
		path = "/" + path
	}
	if path[len(path)-1] == '/' {
		path = path[0 : len(path)-1]
	}

	// if the pattern contains a slash anywhere but at the end, it's treated as an absolute path.
	// Otherwise, the pattern can match on any level.
	if !strings.Contains(pattern[:len(pattern)-1], "/") {
		pattern = "**/" + pattern
	} else if pattern[0] != '/' {
		pattern = "/" + pattern
	}

	// if the pattern ends with "/**", then it matches everything inside.
	// Since doublestar matches pattern "x/**" with target "x", we replace it with "x/*/**".
	if strings.HasSuffix(pattern, "/**") {
		pattern = pattern[:len(pattern)-3] + "/*/**"
	}

	fileMatch, err := doublestar.PathMatch(pattern, path)
	if err != nil {
		return false, fmt.Errorf("failed doublestar path match: %w", err)
	}
	if fileMatch {
		return true, nil
	}

	// If CODEOWNERS matches a file, it also matches a folder with the same name, and anything inside that folder.
	// Special case is a rule ending with "/", it only matches files inside the folder, not the folder itself.
	// Since doublestar matches pattern "x/**" with target "x", we extend the pattern with "*/**" in such a case.
	// Another special case is "/*", where the user explicitly stops nested matching.
	if pattern[len(pattern)-1] == '/' {
		pattern += "*/**"
	} else if !strings.HasSuffix(pattern, "/**") && !strings.HasSuffix(pattern, "/*") {
		pattern += "/**"
	}

	match, err := doublestar.PathMatch(pattern, path)
	if err != nil {
		return false, fmt.Errorf("failed doublestar path match: %w", err)
	}

	return match, nil
}

// ParseUserGroupOwner parses a user group owner scoped identifier.
func ParseUserGroupOwner(owner string) (string, bool) {
	isOwner := strings.HasPrefix(owner, userGroupPrefixMarker)
	if isOwner {
		return owner[1:], true
	}
	return "", false
}
