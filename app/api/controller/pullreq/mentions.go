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

package pullreq

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"

	"github.com/harness/gitness/store"
	"github.com/harness/gitness/types"

	"github.com/rs/zerolog/log"
)

func (c *Controller) processMentions(
	ctx context.Context,
	text string,
) (map[int64]*types.PrincipalInfo, error) {
	mentions := parseMentions(ctx, text)
	if len(mentions) == 0 {
		return map[int64]*types.PrincipalInfo{}, nil
	}

	infos, err := c.principalInfoCache.Map(ctx, mentions)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch info from principalInfoCache: %w", err)
	}

	return infos, nil
}

// processGroupMentions parses user group mentions from the text and resolves them to their info.
// Only groups that live in the repo's space hierarchy (spaceID and its ancestors) are kept, so a
// commenter cannot resolve - or trigger notifications to the members of - groups from unrelated
// spaces by guessing their (sequential) IDs.
func (c *Controller) processGroupMentions(
	ctx context.Context,
	spaceID int64,
	text string,
) (map[int64]*types.UserGroupInfo, error) {
	mentions := parseGroupMentions(ctx, text)
	if len(mentions) == 0 {
		return map[int64]*types.UserGroupInfo{}, nil
	}

	groups, err := c.userGroupStore.Map(ctx, mentions)
	if err != nil {
		// Map omits individually-missing IDs, but returns ErrResourceNotFound when *none* of the
		// mentioned IDs exist. Text that merely looks like a mention (e.g. only deleted/unknown
		// group ids) is not an error - treat it as "no groups mentioned".
		if errors.Is(err, store.ErrResourceNotFound) {
			return map[int64]*types.UserGroupInfo{}, nil
		}
		return nil, fmt.Errorf("failed to fetch info from userGroupStore: %w", err)
	}

	inScope, err := c.spaceAncestorIDs(ctx, spaceID)
	if err != nil {
		return nil, err
	}

	infos := make(map[int64]*types.UserGroupInfo, len(groups))
	for id, group := range groups {
		if group != nil && inScope[group.SpaceID] {
			infos[id] = group.ToUserGroupInfo()
		}
	}

	return infos, nil
}

// spaceAncestorIDs returns the set of space IDs a repo in spaceID may reference: the space itself
// and every ancestor up to the root.
func (c *Controller) spaceAncestorIDs(ctx context.Context, spaceID int64) (map[int64]bool, error) {
	ids, err := c.spaceStore.GetAncestorIDs(ctx, spaceID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch space ancestors for group mention scoping: %w", err)
	}
	set := make(map[int64]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set, nil
}

var mentionRegex = regexp.MustCompile(`@\[(\d+)\]`)

var groupMentionRegex = regexp.MustCompile(`@\[ug:(\d+)\]`)

func parseMentions(ctx context.Context, text string) []int64 {
	matches := mentionRegex.FindAllStringSubmatch(text, -1)

	var mentions []int64
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		if mention, err := strconv.ParseInt(match[1], 10, 64); err == nil {
			mentions = append(mentions, mention)
		} else {
			log.Ctx(ctx).Warn().Err(err).Msgf("failed to parse mention %q", match[1])
		}
	}

	return mentions
}

func parseGroupMentions(ctx context.Context, text string) []int64 {
	matches := groupMentionRegex.FindAllStringSubmatch(text, -1)

	var mentions []int64
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		if mention, err := strconv.ParseInt(match[1], 10, 64); err == nil {
			mentions = append(mentions, mention)
		} else {
			log.Ctx(ctx).Warn().Err(err).Msgf("failed to parse group mention %q", match[1])
		}
	}

	return mentions
}
