/*
 * Copyright 2023 Harness, Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  ButtonVariation,
  Checkbox,
  CheckboxVariant,
  Container,
  FiltersMultiSelectDropDown,
  FiltersSelectDropDown,
  FlexExpander,
  Layout,
  type MultiSelectOption,
  PageBody,
  PageHeader,
  SortDropdown,
  TableV2 as Table,
  Text,
  useToaster,
  Utils
} from '@harnessio/uicore'
import { ProgressBar, Intent } from '@blueprintjs/core'
import { Color, FontVariation } from '@harnessio/design-system'
import { Render } from 'react-jsx-match'
import type { CellProps, Column } from 'react-table'
import { debounce, defaultTo, isEmpty } from 'lodash-es'
import Keywords from 'react-keywords'
import cx from 'classnames'
import { useGet } from 'restful-react'
import { useHistory } from 'react-router-dom'
import { Icon } from '@harnessio/icons'
import { useStrings, String } from 'framework/strings'
import { useAppContext } from 'AppContext'
import {
  voidFn,
  getErrorMessage,
  LIST_FETCHING_LIMIT,
  PageBrowserProps,
  getCurrentScopeLabel,
  getScopeOptions,
  ScopeLevelEnum,
  getScopeFromParams,
  isParamTrue
} from 'utils/Utils'
import { NewRepoModalButton } from 'components/NewRepoModalButton/NewRepoModalButton'
import type { RepoRepositoryOutput } from 'services/code'
import { useDeleteRepository } from 'services/code'
import { useGetRepositoryMetadata } from 'hooks/useGetRepositoryMetadata'
import { usePageIndex } from 'hooks/usePageIndex'
import { useQueryParams } from 'hooks/useQueryParams'
import { useUpdateQueryParams } from 'hooks/useUpdateQueryParams'
import useSpaceSSE from 'hooks/useSpaceSSE'
import { useGetSpaceParam } from 'hooks/useGetSpaceParam'
import { SearchInputWithSpinner } from 'components/SearchInputWithSpinner/SearchInputWithSpinner'
import FavoriteStar from 'components/FavoriteStar/FavoriteStar'
import { NoResultCard } from 'components/NoResultCard/NoResultCard'
import { ResourceListingPagination } from 'components/ResourceListingPagination/ResourceListingPagination'
import { RepoTypeLabel } from 'components/RepoTypeLabel/RepoTypeLabel'
import KeywordSearch from 'components/CodeSearch/KeywordSearch'
import { OptionsMenuButton } from 'components/OptionsMenuButton/OptionsMenuButton'
import { useConfirmAct } from 'hooks/useConfirmAction'
import { getUsingFetch, getConfig } from 'services/config'
import { TimePopoverWithLocal } from 'utils/timePopoverLocal/TimePopoverWithLocal'
import { ScopeBadge } from 'components/ScopeBadge/ScopeBadge'
import { getLanguageColor } from 'pages/Repository/RepositoryContent/FolderContent/RepositorySummary/languageColors'
import noRepoImage from './no-repo.svg?url'
import css from './RepositoriesListing.module.scss'

interface TypesRepoExtended extends RepoRepositoryOutput {
  importing?: boolean
  importProgress?: string
  importProgressErrorMessage?: string
  // The repo's major language (repositories.repo_language). Shown when no
  // language filter is active. Not yet in the generated client.
  language?: string
  // Every language detected in the repo, ordered by size (largest first). The
  // backend only returns this when the listing is filtered by language.
  languages?: string[]
}

enum ImportStatus {
  FAILED = 'failed',
  FETCH_FAILED = 'fetch failed'
}

interface ProgressState {
  state: string
}

export enum RepoSortMethod {
  IdentifierAsc = 'identifier,asc',
  IdentifierDesc = 'identifier,desc',
  Newest = 'created,desc',
  Oldest = 'created,asc',
  LastPush = 'last_git_push,desc'
}

// Page-local query-param shape. `language` is the only array-valued param (the
// multi-select filter writes repeated `?language=`, which qs parses as undefined,
// a string, or a string[]). It lives here rather than on the shared
// `PageBrowserProps` so other pages' `Record<string, string>` query writers aren't
// forced to accept array values they never use.
interface RepoListPageBrowserProps extends PageBrowserProps {
  language?: string | string[]
}

// Languages offered by the repository language filter. This list must stay in
// sync with the languages the backend can actually detect — the first entry of
// each extension mapping in `langstats/lang_map.go` (see `GetLanguageByExtension`,
// which returns only `langs[0]`). Filtering on anything not produced there always
// renders "no repositories", so entries like Perl/HTML/Vue/HCL/Markdown/YAML (no
// mapping) and Dockerfile (classified by extension only, real files have none) are
// intentionally excluded. Common languages are listed first; the rest alphabetically.
// Matching is case-insensitive, so the casing here only affects what the user sees.
const LANGUAGE_FILTER_OPTIONS: MultiSelectOption[] = [
  'Go',
  'Python',
  'JavaScript',
  'TypeScript',
  'Java',
  'C',
  'C++',
  'C#',
  'Ruby',
  'PHP',
  'Rust',
  'Kotlin',
  'Swift',
  'Scala',
  'Shell',
  'CSS',
  'SQL',
  'B',
  'BASIC',
  'Clojure',
  'CMake',
  'D',
  'Dart',
  'Elixir',
  'Erlang',
  'F#',
  'Fortran',
  'Groovy',
  'Haskell',
  'Haxe',
  'Julia',
  'Less',
  'Lua',
  'Makefile',
  'MATLAB',
  'Nim',
  'Objective-C',
  'Objective-C++',
  'OCaml',
  'Pascal',
  'PowerShell',
  'R',
  'SCSS',
  'V',
  'Vala',
  'Zig'
].map(language => ({ label: language, value: language }))

// How many languages to show per repo before collapsing the rest into a
// "+N" badge. Languages arrive already ordered largest-first from the backend.
const MAX_LANGUAGES_SHOWN = 4

// Renders a repo's languages as colored dots + names, left-aligned, capping the
// list at MAX_LANGUAGES_SHOWN with a trailing "+N". Lives in its own table
// column so every row's languages share the same left edge.
const LanguageTags: React.FC<{ languages: string[] }> = ({ languages }) => {
  if (!languages.length) {
    return null
  }
  return (
    <Layout.Horizontal spacing="small" className={css.languages}>
      {languages.slice(0, MAX_LANGUAGES_SHOWN).map(language => (
        <Layout.Horizontal key={language} spacing="xsmall" flex={{ alignItems: 'center' }}>
          <span className={css.languageDot} style={{ backgroundColor: getLanguageColor(language) }} />
          <Text font={{ size: 'small' }} color={Color.GREY_500}>
            {language}
          </Text>
        </Layout.Horizontal>
      ))}
      {languages.length > MAX_LANGUAGES_SHOWN && (
        <Text font={{ size: 'small' }} color={Color.GREY_400} tooltip={languages.slice(MAX_LANGUAGES_SHOWN).join(', ')}>
          {`+${languages.length - MAX_LANGUAGES_SHOWN}`}
        </Text>
      )}
    </Layout.Horizontal>
  )
}

export default function RepositoriesListing() {
  const { getString } = useStrings()
  const history = useHistory()
  const rowContainerRef = useRef<HTMLDivElement>(null)
  const [nameTextWidth, setNameTextWidth] = useState(600)
  const space = useGetSpaceParam()
  const { routes, standalone, routingId } = useAppContext()
  // Typed to allow array values so the multi-select language filter can write
  // repeated `?language=` params; string-only writers (page, sort, …) still fit.
  // `arrayFormat: 'repeat'` is passed once here as the global stringify option so
  // every writer keeps the repeat form (`?language=Go&language=Python`). Without
  // it, other writers (page, sort, only_favorites, recursive) would re-stringify
  // the whole query in qs's default `indices` form, and with 21+ languages the
  // reparse exceeds qs's `arrayLimit: 20` and silently drops the filter.
  const { updateQueryParams, replaceQueryParams } = useUpdateQueryParams<Record<string, string | string[]>>({
    arrayFormat: 'repeat'
  })
  const { updateRepoMetadata } = useGetRepositoryMetadata()
  const pageBrowser = useQueryParams<RepoListPageBrowserProps>()
  const pageInit = pageBrowser.page ? parseInt(pageBrowser.page) : 1
  const [page, setPage] = usePageIndex(pageInit)
  const [searchTerm, setSearchTerm] = useState<string | undefined>()
  const [debouncedSearchTerm, setDebouncedSearchTerm] = useState(searchTerm)
  const [showScopeInfo, setShowScopeInfo] = useState(isParamTrue(pageBrowser.recursive))
  const [selectedSortMethod, setSelectedSortMethod] = useState(pageBrowser.sort || RepoSortMethod.LastPush)
  const { showError, showSuccess } = useToaster()
  const [updatedRepositories, setUpdatedRepositories] = useState<RepoRepositoryOutput[]>()
  const [accountIdentifier, orgIdentifier, projectIdentifier] = space?.split('/') || []

  const currentScope = useMemo(
    () => getScopeFromParams({ accountId: accountIdentifier, orgIdentifier, projectIdentifier }, standalone),
    [accountIdentifier, orgIdentifier, projectIdentifier, standalone]
  )
  const currentScopeLabel = useMemo(
    () =>
      getCurrentScopeLabel(
        getString,
        isParamTrue(pageBrowser.recursive) ? ScopeLevelEnum.ALL : ScopeLevelEnum.CURRENT,
        accountIdentifier,
        orgIdentifier
      ),
    [getString, pageBrowser.recursive, accountIdentifier, orgIdentifier]
  )
  const repoSortOptions = useMemo(
    () => [
      { label: 'Name (A->Z, 0->9)', value: RepoSortMethod.IdentifierAsc },
      { label: 'Name (Z->A, 9->0)', value: RepoSortMethod.IdentifierDesc },
      { label: 'Newest', value: RepoSortMethod.Newest },
      { label: 'Oldest', value: RepoSortMethod.Oldest },
      { label: getString('repos.lastPush'), value: RepoSortMethod.LastPush }
    ],
    [getString]
  )

  // The language filter is multi-select: the URL carries zero, one, or many
  // `language` params, which qs parses as undefined, a string, or an array.
  // Normalize to an array so the rest of the component has a single shape.
  const selectedLanguages = useMemo<string[]>(() => {
    if (!pageBrowser.language) {
      return []
    }
    return Array.isArray(pageBrowser.language) ? pageBrowser.language : [pageBrowser.language]
  }, [pageBrowser.language])

  const {
    data: repositories,
    error,
    loading,
    refetch,
    response
  } = useGet<RepoRepositoryOutput[]>({
    path: `/api/v1/spaces/${space}/+/repos`,
    queryParams: {
      page: pageBrowser.page,
      limit: LIST_FETCHING_LIMIT,
      query: debouncedSearchTerm,
      only_favorites: pageBrowser.only_favorites,
      recursive: isParamTrue(pageBrowser.recursive),
      sort: selectedSortMethod.split(',')[0],
      order: selectedSortMethod.split(',')[1],
      language: selectedLanguages.length ? selectedLanguages : undefined
    },
    // Send each selected language as a repeated `?language=` param so the
    // backend reads them as a list (not `language[0]=...`).
    queryParamStringifyOptions: {
      arrayFormat: 'repeat'
    }
  })

  // Keep the curated list, but also surface languages that arrived via the URL
  // (e.g. a shared link) even if they aren't in the curated set.
  // The backend matches languages case-insensitively, so compare on lowercase
  // here too — otherwise a deep link like `?language=go` would add a duplicate
  // `go` option and leave the curated `Go` unselected.
  const languageOptions = useMemo(() => {
    const curatedLower = new Set(LANGUAGE_FILTER_OPTIONS.map(option => (option.value as string).toLowerCase()))
    const extras = selectedLanguages
      .filter(language => !curatedLower.has(language.toLowerCase()))
      .map(language => ({ label: language, value: language }))
    return [...extras, ...LANGUAGE_FILTER_OPTIONS]
  }, [selectedLanguages])
  const selectedLanguageOptions = useMemo(() => {
    const selectedLower = new Set(selectedLanguages.map(language => language.toLowerCase()))
    return languageOptions.filter(option => selectedLower.has((option.value as string).toLowerCase()))
  }, [languageOptions, selectedLanguages])

  // Drops every `?language=` param, resetting the language filter.
  const clearLanguageFilter = useCallback(() => {
    const params = { ...pageBrowser }
    delete params.language
    replaceQueryParams(params, undefined, true)
    setPage(1)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pageBrowser, replaceQueryParams])

  const debouncedRefetch = useCallback(
    debounce((value: string) => {
      setDebouncedSearchTerm(value)
      setPage(1)
    }, 500),
    []
  )

  const onEvent = useCallback(
    data => {
      // should I include repo id here? what if a new repo is created? could check for ids that are higher than the lowest id on the page?
      if (repositories?.some(repository => repository.id === data?.id && repository.parent_id === data?.parent_id)) {
        //TODO - revisit full refresh - can I use the message to update the execution?
        refetch()
      }
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [repositories]
  )

  const events = useMemo(() => ['repository_import_completed'], [])

  useSpaceSSE({
    space,
    events,
    onEvent
  })

  useEffect(() => {
    if (page > 1) {
      updateQueryParams({ page: page.toString() })
    } else {
      const params = { ...pageBrowser }
      delete params.page
      replaceQueryParams(params, undefined, true)
    }
  }, [space, page]) // eslint-disable-line react-hooks/exhaustive-deps

  const addImportProgressToData = async (repos: RepoRepositoryOutput[]) => {
    return await Promise.all(
      repos.map(async repo => {
        if (repo.importing) {
          try {
            const importProgress = await getUsingFetch(
              getConfig('code/api/v1'),
              `/repos/${repo.path}/+/import-progress`,
              {
                queryParams: {
                  accountIdentifier: routingId
                }
              }
            )
            return { ...repo, importProgress: (importProgress as ProgressState).state }
          } catch (err) {
            return {
              ...repo,
              importProgress: ImportStatus.FETCH_FAILED,
              importProgressErrorMessage: getErrorMessage(err) as string
            }
          }
        }
        return repo
      })
    )
  }

  useEffect(() => {
    const fetchRepo = async () => {
      if (repositories) {
        const updatedRepos = await addImportProgressToData(repositories)
        setUpdatedRepositories(updatedRepos)
      }
    }

    fetchRepo()
  }, [repositories]) // eslint-disable-line react-hooks/exhaustive-deps

  const columns: Column<TypesRepoExtended>[] = useMemo(
    () => [
      {
        id: 'extraPadding',
        width: '1%'
      },
      {
        Header: getString('pageTitle.repository'),
        width: showScopeInfo ? '25%' : '40%',
        Cell: ({ row }: CellProps<TypesRepoExtended>) => {
          const record = row.original
          const renderImportProgressText = () => {
            switch (record?.importProgress) {
              case ImportStatus.FAILED:
                return getString('importFailed')
              case ImportStatus.FETCH_FAILED:
                return record?.importProgressErrorMessage
              default:
                if (record?.importing) {
                  return getString('importProgress')
                }
                return record?.description ?? null
            }
          }
          return (
            <Container className={css.nameContainer}>
              <Layout.Horizontal spacing="small" style={{ flexGrow: 1 }}>
                <Layout.Vertical flex className={css.name} ref={rowContainerRef}>
                  <Text className={css.repoName} width={showScopeInfo ? '95%' : nameTextWidth} lineClamp={2}>
                    <Keywords value={searchTerm}>{record.identifier}</Keywords>
                    <RepoTypeLabel
                      isPublic={row.original.is_public}
                      isArchived={row.original.archived}
                      margin={{ left: 'small' }}
                    />
                  </Text>
                  <Text className={css.desc} width={showScopeInfo ? '95%' : nameTextWidth} lineClamp={1}>
                    {renderImportProgressText()}
                  </Text>
                </Layout.Vertical>
              </Layout.Horizontal>
            </Container>
          )
        }
      },
      {
        id: 'scopeInfo',
        width: showScopeInfo ? '30%' : '0',
        Cell: ({ row }: CellProps<TypesRepoExtended>) => {
          if (!showScopeInfo) {
            return null
          }
          return <ScopeBadge standalone={standalone} currentScope={currentScope} path={row.original.path} />
        }
      },
      {
        id: 'languages',
        Header: getString('language'),
        width: showScopeInfo ? '25%' : '40%',
        disableSortBy: true,
        Cell: ({ row }: CellProps<TypesRepoExtended>) => {
          // Without a language filter, show only the repo's major language.
          // With a filter, show every language the backend returned, but hoist
          // the ones the user filtered on to the front first. The backend orders
          // languages by bytes, not by relevance to the filter, so without this a
          // repo matched on a tiny language could render its first MAX_LANGUAGES_SHOWN
          // tags without the matched language — reading as a false positive.
          const record = row.original
          if (!selectedLanguages.length) {
            return <LanguageTags languages={record.language ? [record.language] : []} />
          }
          const selectedLower = new Set(selectedLanguages.map(language => language.toLowerCase()))
          // Stable sort keeps the backend's largest-first order within each group.
          const languages = [...(record.languages ?? [])].sort(
            (a, b) => Number(selectedLower.has(b.toLowerCase())) - Number(selectedLower.has(a.toLowerCase()))
          )
          return <LanguageTags languages={languages} />
        }
      },
      {
        Header: getString('lastUpdated'),
        width: '16%',
        Cell: ({ row }: CellProps<TypesRepoExtended>) => {
          if (
            [ImportStatus.FAILED, ImportStatus.FETCH_FAILED].includes(row?.original?.importProgress as ImportStatus)
          ) {
            return null
          }

          return row.original.importing ? (
            <Layout.Horizontal style={{ alignItems: 'center' }} padding={{ right: 'large' }}>
              <ProgressBar intent={Intent.PRIMARY} className={css.progressBar} />
            </Layout.Horizontal>
          ) : (
            <Layout.Horizontal style={{ alignItems: 'center', justifyContent: 'space-between' }}>
              <Text lineClamp={1}>
                <TimePopoverWithLocal
                  time={defaultTo(row.original.updated, 0) as number}
                  inline={false}
                  color={Color.BLACK}
                />
              </Text>
              <FavoriteStar
                isFavorite={row.original.is_favorite}
                resourceId={row.original.id || 0}
                resourceType={'REPOSITORY'}
                className={css.favorite}
                activeClassName={css.favoriteActive}
                key={row.original.id}
                onChange={favorite => {
                  row.original.is_favorite = favorite
                  updateRepoMetadata(row.original.path || '', 'is_favorite', favorite)
                }}
              />
            </Layout.Horizontal>
          )
        },
        disableSortBy: true
      },
      {
        id: 'action',
        width: '3%',
        Cell: ({ row }: CellProps<TypesRepoExtended>) => {
          const { mutate: deleteRepo } = useDeleteRepository({})
          const confirmCancelImport = useConfirmAct()
          return (
            <Container onClick={Utils.stopEvent}>
              {row?.original?.importProgress === ImportStatus.FAILED ? (
                <OptionsMenuButton
                  isDark
                  width="100px"
                  items={[
                    {
                      text: getString('deleteImport'),
                      onClick: () =>
                        confirmCancelImport({
                          title: getString('deleteImport'),
                          confirmText: getString('delete'),
                          intent: Intent.DANGER,
                          message: (
                            <Text
                              style={{ wordBreak: 'break-word' }}
                              font={{ variation: FontVariation.BODY2_SEMI, size: 'small' }}>
                              <String
                                useRichText
                                stringID="deleteFailedImport"
                                vars={{ name: row.original?.identifier }}
                                tagName="div"
                              />
                            </Text>
                          ),
                          action: async () => {
                            deleteRepo(`${row.original?.path as string}/+/`)
                              .then(() => {
                                showSuccess(getString('deletedImport'), 2000)
                                refetch()
                              })
                              .catch(err => {
                                showError(getErrorMessage(err), 0, getString('failedToDeleteImport'))
                              })
                          }
                        })
                    }
                  ]}
                />
              ) : (
                row.original.importing && (
                  <OptionsMenuButton
                    isDark
                    width="100px"
                    items={[
                      {
                        text: getString('cancelImport'),
                        onClick: () =>
                          confirmCancelImport({
                            title: getString('cancelImport'),
                            confirmText: getString('cancelImport'),
                            intent: Intent.DANGER,
                            message: (
                              <Text
                                style={{ wordBreak: 'break-word' }}
                                font={{ variation: FontVariation.BODY2_SEMI, size: 'small' }}>
                                <String
                                  useRichText
                                  stringID="cancelImportConfirm"
                                  vars={{ name: row.original?.identifier }}
                                  tagName="div"
                                />
                              </Text>
                            ),
                            action: async () => {
                              deleteRepo(`${row.original?.path as string}/+/`)
                                .then(() => {
                                  showSuccess(getString('cancelledImport'), 2000)
                                  refetch()
                                })
                                .catch(err => {
                                  showError(getErrorMessage(err), 0, getString('failedToCancelImport'))
                                })
                            }
                          })
                      }
                    ]}
                  />
                )
              )}
            </Container>
          )
        }
      }
    ],
    [nameTextWidth, getString, searchTerm, selectedLanguages] // eslint-disable-line react-hooks/exhaustive-deps
  )

  const onResize = useCallback(() => {
    if (rowContainerRef.current) {
      setNameTextWidth((rowContainerRef.current.closest('div[role="cell"]') as HTMLDivElement)?.offsetWidth - 100)
    }
  }, [setNameTextWidth])
  const { hooks } = useAppContext()
  const { isOPAError, handleOPAError, OPAErrorModal } = hooks.useCodeOPAError()

  const NewRepoButton = (
    <NewRepoModalButton
      isOPAError={isOPAError}
      handleOPAError={handleOPAError}
      space={space}
      modalTitle={getString('createARepo')}
      text={getString('newRepo')}
      variation={ButtonVariation.PRIMARY}
      onSubmit={repoInfo => {
        if (repoInfo.importing) {
          refetch()
        } else if (repoInfo.importing_repos) {
          history.push(routes.toCODERepositories({ space: space as string }))
          refetch()
        } else {
          history.push(routes.toCODERepository({ repoPath: (repoInfo as RepoRepositoryOutput).path as string }))
        }
      }}
    />
  )

  useEffect(() => {
    onResize()
    window.addEventListener('resize', onResize)
    return () => {
      window.removeEventListener('resize', onResize)
    }
  }, [onResize])

  return (
    <Container className={css.main}>
      <PageHeader title={getString('repositories')} toolbar={standalone ? null : <KeywordSearch />} />
      <PageBody
        className={cx({ [css.withError]: !!error, [css.spinner]: loading })}
        error={error ? getErrorMessage(error) : null}
        retryOnError={voidFn(refetch)}
        loading={loading}
        noData={{
          when: () =>
            standalone &&
            !loading &&
            isEmpty(repositories) &&
            debouncedSearchTerm === undefined &&
            !JSON.parse(pageBrowser.only_favorites || 'false'),
          image: noRepoImage,
          message: getString('repos.noDataMessage') + ' ' + getString('repos.createNewRepoMessage'),
          button: NewRepoButton
        }}>
        <Layout.Horizontal>
          <Container className={css.repoListingContainer} margin={{ top: 'medium' }}>
            <Container padding="xlarge">
              <Layout.Horizontal spacing="large" className={css.layout}>
                {NewRepoButton}
                <Checkbox
                  variant={CheckboxVariant.BOXED}
                  checked={JSON.parse(pageBrowser.only_favorites || 'false')}
                  labelElement={<Icon name="star" color={Color.YELLOW_900} size={14} />}
                  onChange={e => {
                    updateQueryParams({ only_favorites: e.currentTarget.checked.toString() })
                    setPage(1)
                  }}
                />
                <Render when={!projectIdentifier && !standalone}>
                  <FiltersSelectDropDown
                    showDropDownIcon
                    placeholder={getString('scope')}
                    value={currentScopeLabel}
                    items={getScopeOptions(getString, accountIdentifier, orgIdentifier)}
                    onChange={e => {
                      updateQueryParams({ recursive: e.value === ScopeLevelEnum.ALL ? 'true' : 'false' })
                      setPage(1)
                      setShowScopeInfo(e.value === ScopeLevelEnum.ALL)
                    }}
                  />
                </Render>
                <Layout.Horizontal spacing="xsmall" flex={{ alignItems: 'center' }}>
                  <FiltersMultiSelectDropDown
                    showDropDownIcon
                    allowSearch
                    icon="code"
                    placeholder={getString('language')}
                    value={selectedLanguageOptions}
                    items={languageOptions}
                    onChange={options => {
                      if (options.length) {
                        updateQueryParams({ language: options.map(option => option.value as string) })
                        setPage(1)
                      } else {
                        clearLanguageFilter()
                      }
                    }}
                    onRemove={clearLanguageFilter}
                  />
                  {selectedLanguages.length > 0 && (
                    <Icon
                      name="cross"
                      size={12}
                      className={css.clearLanguage}
                      title={getString('clear')}
                      onClick={clearLanguageFilter}
                    />
                  )}
                </Layout.Horizontal>
                <FlexExpander />
                <SortDropdown
                  sortOptions={repoSortOptions}
                  selectedSortMethod={selectedSortMethod}
                  onSortMethodChange={option => {
                    const sortArray = (option.value as RepoSortMethod)?.split(',')
                    updateQueryParams({ sort: sortArray.join(',') })
                    setSelectedSortMethod(option.value as RepoSortMethod)
                    setPage(1)
                  }}
                />
                <SearchInputWithSpinner
                  loading={loading && debouncedSearchTerm !== undefined}
                  query={searchTerm}
                  setQuery={value => {
                    setSearchTerm(value)
                    debouncedRefetch(value)
                  }}
                />
              </Layout.Horizontal>

              {!!repositories?.length && (
                <Table<TypesRepoExtended>
                  className={css.table}
                  columns={columns}
                  data={updatedRepositories || []}
                  onRowClick={repoInfo => {
                    return repoInfo.importing
                      ? undefined
                      : history.push(routes.toCODERepository({ repoPath: repoInfo.path as string }))
                  }}
                  getRowClassName={row =>
                    cx(css.row, !row.original.description && css.noDesc, row.original.importing && css.rowDisable)
                  }
                />
              )}

              <NoResultCard
                showWhen={() =>
                  isEmpty(repositories) &&
                  (JSON.parse(pageBrowser.only_favorites || 'false') || !!searchTerm?.length || !standalone)
                }
                forSearch={!isEmpty(debouncedSearchTerm)}
                forFilter={!standalone || JSON.parse(pageBrowser.only_favorites || 'false')}
              />
            </Container>
            <ResourceListingPagination response={response} page={page} setPage={setPage} />
          </Container>
        </Layout.Horizontal>
        <OPAErrorModal />
      </PageBody>
    </Container>
  )
}
