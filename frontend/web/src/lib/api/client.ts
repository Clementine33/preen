import type { InjectionKey } from 'vue'
import type { HttpContract, HttpResult, SSEContract, SSEViews, WireBody } from './contracts'
import type { AnyDraftDocument, ApiClientContract, ApiConfig, AppendMembersResponse, ClassifierCustomTag, ClassifierTagLibraryResponse, CleanupCategory, CleanupPreview, CleanupRun, CollectionAppendResult, CollectionDetail, CollectionListResponse, CollectionWindow, ContentFileRef, CoverReport, CreateLibraryInput, CreateRecordInput, CreateRecordResponse, CurrentRecordResponse, DraftResponse, ExecutionEvent, ExecutionScope, ExecutionView, ExecutionViewMode, FileOperationInput, FileOperationResult, FolderRenameResponse, GenerationEvent, GenerationView, HealthResponse, IntakeIgnoreResult, IntakeLedger, IntakeState, Library, LibraryDir, ListWorksetsParams, ListWorksParams, MediaFactsEvent, MemberReviewResponse, MemberTreeResponse, Operation, OperationType, OutboundProxy, PatchWorkUserDataParams, PutWorkListeningParams, RandomWorkParams, RandomWorkResponse, RevisionDetailResponse, ScanEvent, ScanMode, StartExecutionResponse, StartGenerationResponse, TagFacets, TaskSettings, TaskSettingsMap, UpdateCheck, UpdateLibraryInput, UserPreferences, UserPreferencesUpdate, WorkCollection, WorkContent, WorkDetail, WorkFacet, WorkFacetKind, WorkListening, WorkListResponse, Workset, WorksetListResponse, WorksScope, WorkUserData, WorkUserTag } from './types'
import type { WireSchemas } from './wire.gen'
import { inject } from 'vue'
import { executionContract, executionEventsContract, httpContracts, sseContracts, taskContract, taskEventsContract } from './contracts'
import { parseSSEStream } from './sse'
import { validateHTTP, validateSSEStatus, validateWire } from './wire-validation'
import { normalizeConversionTags } from './wire-view'

type ErrorEnvelope = Partial<WireSchemas['errorResponse']>

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  /** Machine-readable reason codes (e.g. PLAN_NOT_CONFIRMABLE details). */
  readonly details: string[]

  constructor(status: number, code: string, message: string, details: string[] = []) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.details = details
  }
}

/** The listing's query string: only the parameters that are set ship. */
function worksQuery(params: ListWorksParams): string {
  const query = new URLSearchParams()
  for (const key of [
    'q',
    'circle',
    'language',
    'library',
    'voice_actor',
    'source_tag',
    'user_tag',
    'voice_actor_match',
    'source_tag_match',
    'user_tag_match',
    'tag',
    'tag_match',
    'released_from',
    'released_to',
    'listening',
    'sort',
    'direction',
  ] as const) {
    if (params[key])
      query.set(key, params[key])
  }
  for (const key of [
    'rating_from',
    'rating_to',
    'age_category',
    'limit',
    'page',
  ] as const) {
    if (params[key] !== undefined)
      query.set(key, String(params[key]))
  }
  for (const key of [
    'nsfw',
    'unrated',
    'favorite',
    'has_copy',
    'multi_edition',
  ] as const) {
    const value = params[key]
    if (value !== undefined)
      query.set(key, String(value))
  }
  const qs = query.toString()
  return qs
    ? `?${qs}`
    : ''
}

function windowQuery(window: CollectionWindow): string {
  const query = new URLSearchParams()
  for (const [key, value] of Object.entries(window)) {
    if (value !== undefined)
      query.set(key, String(value))
  }
  const qs = query.toString()
  return qs
    ? `?${qs}`
    : ''
}

export class ApiClient implements ApiClientContract {
  private readonly baseUrl: string
  private readonly token: string | null
  private readonly onUnauthorized?: () => void

  constructor(config: ApiConfig) {
    this.baseUrl = config.baseUrl.replace(/\/+$/, '')
    this.token = config.token
    this.onUnauthorized = config.onUnauthorized
  }

  createSession(token: string): Promise<void> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['POST /api/v1/session']
      : undefined), '/session', {
      method: 'POST',
      body: { token },
    })
  }

  deleteSession(): Promise<void> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['DELETE /api/v1/session']
      : undefined), '/session', { method: 'DELETE' })
  }

  getHealth(signal?: AbortSignal): Promise<HealthResponse> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/health']
      : undefined), '/health', { signal })
  }

  getUpdateCheck(signal?: AbortSignal): Promise<UpdateCheck> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/update-check']
      : undefined), '/update-check', { signal })
  }

  async listLibraries(signal?: AbortSignal): Promise<Library[]> {
    return (await this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/libraries']
      : undefined), '/libraries', { signal })).libraries
  }

  getLibrary(id: string, signal?: AbortSignal): Promise<Library> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/libraries/{id}']
      : undefined), `/libraries/${encodeURIComponent(id)}`, { signal })
  }

  createLibrary(input: CreateLibraryInput): Promise<Library> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['POST /api/v1/libraries']
      : undefined), '/libraries', { method: 'POST', body: input })
  }

  updateLibrary(id: string, input: UpdateLibraryInput): Promise<Library> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['PATCH /api/v1/libraries/{id}']
      : undefined), `/libraries/${encodeURIComponent(id)}`, { method: 'PATCH', body: input })
  }

  deleteLibrary(id: string): Promise<void> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['DELETE /api/v1/libraries/{id}']
      : undefined), `/libraries/${encodeURIComponent(id)}`, { method: 'DELETE' })
  }

  async* scanLibrary(id: string, signal: AbortSignal, rootPath?: string, mode?: ScanMode): AsyncGenerator<ScanEvent> {
    const body = { root_path: rootPath, mode }
    if (import.meta.env.DEV || import.meta.env.MODE === 'test')
      await validateWire('scanRequest', body)
    const response = await fetch(this.url(`/libraries/${encodeURIComponent(id)}/scans`), {
      method: 'POST',
      headers: this.headers(true),
      body: JSON.stringify(body),
      signal,
    })
    if (!response.ok)
      throw await this.toApiError(response)
    if (!response.body) {
      throw new ApiError(response.status, 'STREAM_UNAVAILABLE', 'Scan response did not include a stream')
    }
    if (import.meta.env.DEV || import.meta.env.MODE === 'test')
      validateSSEStatus(response.status)
    yield* parseSSEStream(response.body, (import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? sseContracts.scan
      : undefined)
  }

  async listDirs(libraryId: string, signal?: AbortSignal): Promise<LibraryDir[]> {
    const result = await this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/libraries/{id}/dirs']
      : undefined), `/libraries/${encodeURIComponent(libraryId)}/dirs`, { signal })
    return result.dirs
  }

  /** The library's Intake Ledger: counts plus one page of attention copies. */
  getIntakeLedger(libraryId: string, page: { limit: number, page: number }, signal?: AbortSignal): Promise<IntakeLedger> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/libraries/{id}/intake']
      : undefined), `/libraries/${encodeURIComponent(libraryId)}/intake?limit=${page.limit}&page=${page.page}`, { signal })
  }

  /** Ignoring is idempotent: a copy with no row answers like one that had it. */
  ignoreIntakeCopy(libraryId: string, copyId: string): Promise<void> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['DELETE /api/v1/libraries/{id}/intake/copies/{copyId}']
      : undefined), `/libraries/${encodeURIComponent(libraryId)}/intake/copies/${encodeURIComponent(copyId)}`, { method: 'DELETE' })
  }

  ignoreIntakeState(libraryId: string, state: IntakeState): Promise<IntakeIgnoreResult> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['DELETE /api/v1/libraries/{id}/intake/copies']
      : undefined), `/libraries/${encodeURIComponent(libraryId)}/intake/copies?state=${state}`, { method: 'DELETE' })
  }

  /**
   * Replace the library's current record with every attention copy of its
   * ledger; the server builds the selection (docs/api/intake.md).
   */
  loadIntakeWorkset(
    libraryId: string,
    expectedCurrentId: string | undefined,
    idempotencyKey: string,
  ): Promise<CreateRecordResponse> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['POST /api/v1/libraries/{id}/intake/workset']
      : undefined), `/libraries/${encodeURIComponent(libraryId)}/intake/workset`, {
      method: 'POST',
      body: { expected_current_id: expectedCurrentId },
      headers: { 'Idempotency-Key': idempotencyKey },
      timeoutMs: 60_000,
    })
  }

  /** The stored member tree: what the last scan recorded for this directory. */
  getMemberTree(libraryId: string, dirId: string, signal?: AbortSignal): Promise<MemberTreeResponse> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/libraries/{id}/tree']
      : undefined), `/libraries/${encodeURIComponent(libraryId)}/tree?dir=${encodeURIComponent(dirId)}`, { signal })
  }

  /**
   * Re-scan one member directory and answer with the refreshed tree. A refresh
   * is a scan: it is refused while a file operation holds the admission slot,
   * and it refuses one in turn.
   */
  refreshMemberTree(libraryId: string, dirId: string): Promise<MemberTreeResponse> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['POST /api/v1/libraries/{id}/tree/refresh']
      : undefined), `/libraries/${encodeURIComponent(libraryId)}/tree/refresh?dir=${encodeURIComponent(dirId)}`, { method: 'POST', body: {}, timeoutMs: 60_000 })
  }

  /**
   * Direct file management inside one member: single rename, single move, or a
   * batch soft delete. The whole request is refused while a scan, planning
   * session or execution is running.
   */
  applyFileOperation(
    libraryId: string,
    input: FileOperationInput,
  ): Promise<FileOperationResult> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['POST /api/v1/libraries/{id}/file-operations']
      : undefined), `/libraries/${encodeURIComponent(libraryId)}/file-operations`, {
      method: 'POST',
      body: input,
      timeoutMs: 60_000,
    })
  }

  /**
   * Rename the member directory itself. Its records move with it and nothing
   * is rescanned; the answer carries the new dir_id (the old one is gone).
   */
  renameMemberFolder(libraryId: string, dirId: string, name: string): Promise<FolderRenameResponse> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['POST /api/v1/libraries/{id}/tree/rename']
      : undefined), `/libraries/${encodeURIComponent(libraryId)}/tree/rename?dir=${encodeURIComponent(dirId)}`, {
      method: 'POST',
      body: { name },
      timeoutMs: 60_000,
    })
  }

  // ==================== Classifier tag library ====================

  listClassifierTags(signal?: AbortSignal): Promise<ClassifierTagLibraryResponse> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/classifier-tags']
      : undefined), '/classifier-tags', { signal })
  }

  addClassifierTag(tag: string): Promise<ClassifierCustomTag> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['POST /api/v1/classifier-tags']
      : undefined), '/classifier-tags', {
      method: 'POST',
      body: { tag },
    })
  }

  deleteClassifierTag(id: number): Promise<void> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['DELETE /api/v1/classifier-tags/{id}']
      : undefined), `/classifier-tags/${id}`, { method: 'DELETE' })
  }

  // ==================== Worksets ====================

  /** The library's shared current batch, read through a task entry point. */
  async getCurrentRecord(
    libraryId: string,
    operation: OperationType,
    signal?: AbortSignal,
  ): Promise<CurrentRecordResponse> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskContract(httpContracts['GET /api/v1/libraries/{id}/operations/{type}/current'], operation)
      : undefined), `/libraries/${encodeURIComponent(libraryId)}/operations/${encodeURIComponent(operation)}/current`, { signal })
  }

  /**
   * Create the library's shared current batch, replacing the
   * record the caller saw as current. The idempotency key makes a retried
   * request answer with the record it already created.
   */
  createCurrentRecord(
    libraryId: string,
    operation: OperationType,
    input: CreateRecordInput,
    idempotencyKey: string,
  ): Promise<CreateRecordResponse> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskContract(httpContracts['PUT /api/v1/libraries/{id}/operations/{type}/current'], operation)
      : undefined), `/libraries/${encodeURIComponent(libraryId)}/operations/${encodeURIComponent(operation)}/current`, {
      method: 'PUT',
      body: input,
      headers: { 'Idempotency-Key': idempotencyKey },
      // The backend re-reads the scanned inventory for the whole selection
      // inside this request.
      timeoutMs: 60_000,
    })
  }

  /** Add directories to the current record; If-Match is the workset metadata version. */
  appendWorksetMembers(worksetId: string, dirIds: string[], ifMatchVersion: number): Promise<AppendMembersResponse> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['POST /api/v1/worksets/{id}/members']
      : undefined), `/worksets/${encodeURIComponent(worksetId)}/members`, {
      method: 'POST',
      body: { dir_ids: dirIds },
      headers: {
        'If-Match': String(ifMatchVersion),
      },
      timeoutMs: 60_000,
    })
  }

  listWorksets(params: ListWorksetsParams = {}, signal?: AbortSignal): Promise<WorksetListResponse> {
    const query = new URLSearchParams()
    if (params.library_id)
      query.set('library_id', params.library_id)
    if (params.cursor)
      query.set('cursor', params.cursor)
    if (params.limit !== undefined)
      query.set('limit', String(params.limit))
    const qs = query.toString()
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/worksets']
      : undefined), `/worksets${qs
      ? `?${qs}`
      : ''}`, { signal })
  }

  getWorkset(id: string, signal?: AbortSignal): Promise<Workset> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/worksets/{id}']
      : undefined), `/worksets/${encodeURIComponent(id)}`, { signal })
  }

  // The works listing takes exactly the parameters the backend whitelists
  // (docs/api.md): unknown keys are INVALID_ARGUMENT, so only set ones ship.
  listWorks(params: ListWorksParams = {}, signal?: AbortSignal): Promise<WorkListResponse> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/works']
      : undefined), `/works${worksQuery(params)}`, { signal })
  }

  // One work of the listing's filtered set, with its position in that listing.
  randomWork(params: RandomWorkParams = {}, signal?: AbortSignal): Promise<RandomWorkResponse> {
    const { exclude, ...filters } = params
    const qs = new URLSearchParams(worksQuery(filters))
    if (exclude)
      qs.set('exclude', exclude)
    const query = qs.toString()
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/works/random']
      : undefined), `/works/random${query
      ? `?${query}`
      : ''}`, { signal })
  }

  getWork(rj: string, signal?: AbortSignal): Promise<WorkDetail> {
    // The backend normalizes both 6- and 8-digit spellings to the canonical
    // 8-digit form; the path only ever carries the work number.
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/works/{rj}']
      : undefined), `/works/${encodeURIComponent(rj)}`, { signal })
  }

  // Collections (docs/api/collections.md): the list route refuses `direction`,
  // so only the detail window carries it (and `sort`).
  listCollections(window: Omit<CollectionWindow, 'direction' | 'sort'> = {}, signal?: AbortSignal): Promise<CollectionListResponse> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/collections']
      : undefined), `/collections${windowQuery(window)}`, { signal })
  }

  getCollection(id: string, window: CollectionWindow = {}, signal?: AbortSignal): Promise<CollectionDetail> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/collections/{id}']
      : undefined), `/collections/${encodeURIComponent(id)}${windowQuery(window)}`, { signal })
  }

  createCollection(name: string): Promise<WorkCollection> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['POST /api/v1/collections']
      : undefined), '/collections', {
      method: 'POST',
      body: { name },
    })
  }

  renameCollection(id: string, name: string): Promise<WorkCollection> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['PATCH /api/v1/collections/{id}']
      : undefined), `/collections/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: { name },
    })
  }

  deleteCollection(id: string): Promise<void> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['DELETE /api/v1/collections/{id}']
      : undefined), `/collections/${encodeURIComponent(id)}`, { method: 'DELETE' })
  }

  appendToCollection(id: string, rjs: string[]): Promise<CollectionAppendResult> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['POST /api/v1/collections/{id}/works']
      : undefined), `/collections/${encodeURIComponent(id)}/works`, {
      method: 'POST',
      body: { rjs },
    })
  }

  removeFromCollection(id: string, rj: string): Promise<void> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['DELETE /api/v1/collections/{id}/works/{rj}']
      : undefined), `/collections/${encodeURIComponent(id)}/works/${encodeURIComponent(rj)}`, { method: 'DELETE' })
  }

  /** Moves a member before `beforeRj`, or to the end when null. */
  moveCollectionMember(id: string, rj: string, beforeRj: string | null): Promise<void> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['PATCH /api/v1/collections/{id}/works/{rj}']
      : undefined), `/collections/${encodeURIComponent(id)}/works/${encodeURIComponent(rj)}`, {
      method: 'PATCH',
      body: { before_rj: beforeRj },
    })
  }

  /** The work's file manifest (docs/api.md "Work content manifest"). */
  getWorkContent(rj: string, signal?: AbortSignal): Promise<WorkContent> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/works/{rj}/content']
      : undefined), `/works/${encodeURIComponent(rj)}/content`, { signal })
  }

  /**
   * One manifest file's address for an element that loads it itself (<img>,
   * <audio>): such an element cannot send the bearer header, so the token
   * rides in the address — the one route that accepts it (ADR 0013).
   */
  workFileUrl(ref: ContentFileRef, version?: string): string {
    const params = new URLSearchParams()
    if (this.token)
      params.set('access_token', this.token)
    if (version)
      params.set('v', version)
    const qs = params.toString()
    return this.url(contentPath('content', ref) + (qs
      ? `?${qs}`
      : ''))
  }

  /**
   * A text file's body, decoded once by the charset the server sniffed and
   * declared (ADR 0013). Response.text() would always decode UTF-8, so the
   * bytes go through a TextDecoder for the declared label.
   */
  async getWorkText(ref: ContentFileRef, signal?: AbortSignal): Promise<string> {
    const response = await fetch(this.url(contentPath('content', ref)), {
      headers: this.headers(false),
      signal,
    })
    if (!response.ok)
      throw await this.toApiError(response)
    const charset = /charset=([^;]+)/i.exec(response.headers.get('Content-Type') ?? '')?.[1]?.trim() ?? 'utf-8'
    const bytes = await response.arrayBuffer()
    try {
      return new TextDecoder(charset).decode(bytes)
    }
    catch {
      // An unknown label: UTF-8 with replacements beats no text at all.
      return new TextDecoder().decode(bytes)
    }
  }

  /**
   * One image's thumbnail (ADR 0013), fetched so that a full render queue's
   * 503 backs off by Retry-After until it is admitted or aborted.
   */
  async getWorkThumb(ref: ContentFileRef, height: number, version: string, signal?: AbortSignal): Promise<Blob> {
    const path = `${contentPath('thumbs', ref)}?h=${height}&v=${encodeURIComponent(version)}`
    for (;;) {
      const response = await fetch(this.url(path), {
        headers: this.headers(false),
        signal,
      })
      if (response.status === 503) {
        await backOff(Number(response.headers.get('Retry-After')) || 1, signal)
        continue
      }
      if (!response.ok)
        throw await this.toApiError(response)
      return response.blob()
    }
  }

  /**
   * One image's thumbnail address for an element that loads it itself: a
   * long list's <img> would otherwise hold every cover at full size, so like
   * workFileUrl the token rides in the address (ADR 0013).
   */
  workThumbUrl(ref: ContentFileRef, height: number, version: string): string {
    const params = new URLSearchParams({
      h: String(height),
      v: version,
    })
    if (this.token)
      params.set('access_token', this.token)
    return this.url(`${contentPath('thumbs', ref)}?${params}`)
  }

  // The circles or voice actors the works of one listing scope carry; each id
  // is what that listing parameter takes.
  async listWorkFacets(kind: WorkFacetKind, scope: WorksScope = {}, signal?: AbortSignal): Promise<WorkFacet[]> {
    const qs = worksQuery(scope)
    if (kind === 'circle') {
      const body = await this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
        ? httpContracts['GET /api/v1/circles']
        : undefined), `/circles${qs}`, { signal })
      return body.circles
    }
    const body = await this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/voice-actors']
      : undefined), `/voice-actors${qs}`, { signal })
    return body.voice_actors
  }

  /** Both tag vocabularies under one listing scope (docs/api.md `GET /tags`). */
  listTagFacets(scope: WorksScope = {}, signal?: AbortSignal): Promise<TagFacets> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/tags']
      : undefined), `/tags${worksQuery(scope)}`, { signal })
  }

  // A partial personal-data update: only the fields present are applied, and
  // an explicit rating null clears it (docs/api.md `PATCH /works/{rj}/user-data`).
  updateWorkUserData(rj: string, input: PatchWorkUserDataParams): Promise<WorkUserData> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['PATCH /api/v1/works/{rj}/user-data']
      : undefined), `/works/${encodeURIComponent(rj)}/user-data`, { method: 'PATCH', body: input })
  }

  // One Rendition's Listening Position; keepalive lets the request outlive a
  // closing page (docs/api/works.md `PUT /works/{rj}/listening`).
  putWorkListening(rj: string, input: PutWorkListeningParams, keepalive = false): Promise<WorkListening> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['PUT /api/v1/works/{rj}/listening']
      : undefined), `/works/${encodeURIComponent(rj)}/listening`, { method: 'PUT', body: input, keepalive })
  }

  deleteWorkListening(rj: string): Promise<void> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['DELETE /api/v1/works/{rj}/listening']
      : undefined), `/works/${encodeURIComponent(rj)}/listening`, { method: 'DELETE' })
  }

  // The work's user tags are exactly the given set after this call; unknown
  // ids answer USER_TAG_NOT_FOUND (docs/api.md `PUT /works/{rj}/user-tags`).
  async replaceWorkUserTags(rj: string, tagIds: string[]): Promise<WorkUserTag[]> {
    const body = await this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['PUT /api/v1/works/{rj}/user-tags']
      : undefined), `/works/${encodeURIComponent(rj)}/user-tags`, {
      method: 'PUT',
      body: { tag_ids: tagIds },
    })
    return body.user_tags
  }

  // A merge, last write wins per field; the answer is the whole stored object (docs/api/preferences.md).
  getPreferences(signal?: AbortSignal): Promise<UserPreferences> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/preferences']
      : undefined), '/preferences', { signal })
  }

  putPreferences(input: UserPreferencesUpdate): Promise<UserPreferences> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['PUT /api/v1/preferences']
      : undefined), '/preferences', { method: 'PUT', body: input })
  }

  // Last write wins; the answer is the stored mode and trimmed URL (docs/api/outbound-proxy.md).
  getOutboundProxy(signal?: AbortSignal): Promise<OutboundProxy> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/outbound-proxy']
      : undefined), '/outbound-proxy', { signal })
  }

  putOutboundProxy(input: OutboundProxy): Promise<OutboundProxy> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['PUT /api/v1/outbound-proxy']
      : undefined), '/outbound-proxy', { method: 'PUT', body: input })
  }

  /** Log Export (docs/api/diagnostics.md#log-export): the file and the name the server gave it. */
  async downloadDiagnosticLog(): Promise<{ blob: Blob, filename: string }> {
    const response = await fetch(this.url('/diagnostics/log'), {
      headers: this.headers(false),
    })
    if (!response.ok)
      throw await this.toApiError(response)
    const filename = /filename="([^"]+)"/.exec(response.headers.get('Content-Disposition') ?? '')?.[1] ?? 'preen.log'
    return { blob: await response.blob(), filename }
  }

  // Deployment-wide record cleanup (docs/api/maintenance.md). Start has no
  // request id: a lost answer is resolved by reading the global run, never by resending.
  previewCleanup(categories: CleanupCategory[]): Promise<CleanupPreview> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['POST /api/v1/maintenance/cleanup/preview']
      : undefined), '/maintenance/cleanup/preview', {
      method: 'POST',
      body: { categories },
    })
  }

  async startCleanup(categories: CleanupCategory[]): Promise<CleanupRun> {
    const run = (await this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['POST /api/v1/maintenance/cleanup']
      : undefined), '/maintenance/cleanup', {
      method: 'POST',
      body: { categories },
    })).run
    if (!run)
      throw new ApiError(500, 'MISSING_CLEANUP_RUN', 'Cleanup response did not include a run')
    return run
  }

  async getCleanup(signal?: AbortSignal): Promise<CleanupRun | null> {
    return (await this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/maintenance/cleanup']
      : undefined), '/maintenance/cleanup', { signal })).run
  }

  async cancelCleanup(runId: string): Promise<CleanupRun> {
    const run = (await this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['POST /api/v1/maintenance/cleanup/{runId}/cancel']
      : undefined), `/maintenance/cleanup/${encodeURIComponent(runId)}/cancel`, { method: 'POST', body: {} })).run
    if (!run)
      throw new ApiError(500, 'MISSING_CLEANUP_RUN', 'Cleanup response did not include a run')
    return run
  }

  // Creating by name is idempotent: an existing name answers with the existing
  // tag (docs/api.md `POST /user-tags`).
  async listUserTags(signal?: AbortSignal): Promise<WorkUserTag[]> {
    const body = await this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['GET /api/v1/user-tags']
      : undefined), '/user-tags', { signal })
    return body.user_tags
  }

  async createUserTag(name: string): Promise<WorkUserTag> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['POST /api/v1/user-tags']
      : undefined), '/user-tags', {
      method: 'POST',
      body: { name },
    })
  }

  // A name another tag holds answers USER_TAG_EXISTS; tags are never merged.
  renameUserTag(id: string, name: string): Promise<WorkUserTag> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['PATCH /api/v1/user-tags/{id}']
      : undefined), `/user-tags/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: { name },
    })
  }

  // The tag's relations go with it; no work is touched.
  deleteUserTag(id: string): Promise<void> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? httpContracts['DELETE /api/v1/user-tags/{id}']
      : undefined), `/user-tags/${encodeURIComponent(id)}`, { method: 'DELETE' })
  }

  getOperation(worksetId: string, operation: OperationType, signal?: AbortSignal): Promise<Operation> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskContract(httpContracts['GET /api/v1/worksets/{id}/operations/{type}'], operation)
      : undefined), this.operationPath(worksetId, operation), { signal })
  }

  async getOperationDraft(
    worksetId: string,
    operation: OperationType,
    signal?: AbortSignal,
  ): Promise<DraftResponse> {
    const wire = await this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskContract(httpContracts['GET /api/v1/worksets/{id}/operations/{type}/draft'], operation)
      : undefined), `${this.operationPath(worksetId, operation)}/draft`, { signal })
    const payload = wire.task.payload
    return {
      workset_id: wire.workset_id,
      operation_type: wire.operation_type,
      version: wire.version,
      schema_version: wire.task.schema_version,
      // The stored conversion document is sparse: absent keys mean "no
      // records", and the editors rely on the arrays being present. Other
      // tasks reject unknown fields, so their payload passes through as is.
      document:
        operation === 'conversion'
          ? {
              ...normalizeConversionTags(payload),
              members: (payload.members ?? []).map(member => ({
                ...member,
                ...(member.overrides
                  ? {
                      overrides: normalizeConversionTags(member.overrides, true),
                    }
                  : {}),
              })),
            }
          : payload,
      updated_at: wire.updated_at,
    }
  }

  /** Full replacement of the sparse draft; If-Match is the operation version. */
  saveOperationDraft(
    worksetId: string,
    operation: OperationType,
    document: AnyDraftDocument,
    ifMatchVersion: number,
  ): Promise<Operation> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskContract(httpContracts['PUT /api/v1/worksets/{id}/operations/{type}/draft'], operation)
      : undefined), `${this.operationPath(worksetId, operation)}/draft`, {
      method: 'PUT',
      body: document,
      headers: {
        'If-Match': String(ifMatchVersion),
      },
    })
  }

  /** A Task kind's deployment-wide settings; works without any record. */
  async getTaskSettings<T extends OperationType>(operation: T, signal?: AbortSignal): Promise<TaskSettings<T>> {
    return this.settingsResult<T>(await this.exchange(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskContract(httpContracts['GET /api/v1/tasks/{type}/settings'], operation)
      : undefined), `/tasks/${operation}/settings`, { signal }))
  }

  /** The only write path of a Task kind's common settings; If-Match is the ETag read. */
  async saveTaskSettings<T extends OperationType>(
    operation: T,
    settings: TaskSettingsMap[T],
    etag: string,
  ): Promise<TaskSettings<T>> {
    return this.settingsResult<T>(
      await this.exchange(((import.meta.env.DEV || import.meta.env.MODE === 'test')
        ? taskContract(httpContracts['PUT /api/v1/tasks/{type}/settings'], operation)
        : undefined), `/tasks/${operation}/settings`, {
        method: 'PUT',
        body: { settings },
        headers: { 'If-Match': etag },
      }),
    )
  }

  private settingsResult<T extends OperationType>(response: { body: unknown, headers: Headers }): TaskSettings<T> {
    const body = response.body as { settings: TaskSettingsMap[T] }
    return { settings: body.settings, etag: response.headers.get('ETag') ?? '' }
  }

  startGeneration(
    worksetId: string,
    operation: OperationType,
    ifMatchVersion: number,
    idempotencyKey: string,
  ): Promise<StartGenerationResponse> {
    // Not a pure enqueue: the backend's dedup fast path recomputes live
    // inventory fingerprints for every member root inside the request, which
    // can exceed the read-path timeout on large worksets. Aborting would
    // surface a false failure AND lose this idempotency key's protection
    // (a retry with a fresh key could start a duplicate session).
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskContract(httpContracts['POST /api/v1/worksets/{id}/operations/{type}/revisions'], operation)
      : undefined), `${this.operationPath(worksetId, operation)}/revisions`, {
      method: 'POST',
      headers: {
        'If-Match': String(ifMatchVersion),
        'Idempotency-Key': idempotencyKey,
      },
      timeoutMs: 60_000,
    })
  }

  getGeneration(
    worksetId: string,
    operation: OperationType,
    generationId: string,
    signal?: AbortSignal,
  ): Promise<GenerationView> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskContract(httpContracts['GET /api/v1/worksets/{id}/operations/{type}/planning-sessions/{genId}'], operation)
      : undefined), `${this.operationPath(worksetId, operation)}/planning-sessions/${encodeURIComponent(generationId)}`, { signal })
  }

  cancelGeneration(worksetId: string, operation: OperationType, generationId: string): Promise<GenerationView> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskContract(httpContracts['POST /api/v1/worksets/{id}/operations/{type}/planning-sessions/{genId}/cancel'], operation)
      : undefined), `${this.operationPath(worksetId, operation)}/planning-sessions/${encodeURIComponent(generationId)}/cancel`, { method: 'POST', body: {} })
  }

  getMemberReview(
    worksetId: string,
    operation: OperationType,
    planId: string,
    memberId: string,
    signal?: AbortSignal,
  ): Promise<MemberReviewResponse> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskContract(httpContracts['GET /api/v1/worksets/{id}/operations/{type}/revisions/{planId}/members/{memberId}'], operation)
      : undefined), `${this.operationPath(worksetId, operation)}/revisions/${encodeURIComponent(planId)}/members/${encodeURIComponent(memberId)}`, { signal })
  }

  async getRevision(
    worksetId: string,
    operation: OperationType,
    planId: string,
    signal?: AbortSignal,
    category?: { category: string, limit: number },
  ): Promise<RevisionDetailResponse> {
    const query = category
      ? `?category=${encodeURIComponent(category.category)}&limit=${category.limit}`
      : ''
    const wire = await this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskContract(httpContracts['GET /api/v1/worksets/{id}/operations/{type}/revisions/{planId}'], operation)
      : undefined), `${this.operationPath(worksetId, operation)}/revisions/${encodeURIComponent(planId)}${query}`, { signal })
    if (operation === 'conversion') {
      return {
        ...wire,
        task: {
          ...wire.task,
          payload: {
            ...wire.task.payload,
            policy: normalizeConversionTags(wire.task.payload.policy),
          },
        },
      }
    }
    return wire
  }

  /**
   * Enqueue the execution of the operation's current revision, optionally
   * scoped to some of its member folders. The file worklist and the session
   * options are the frozen revision's, never the client's; `scope` says
   * how much of that revision this session covers, and no scope runs all of
   * it. Disconnecting never cancels the session — only cancelExecution or
   * the backend process lifecycle does.
   */
  startExecution(
    worksetId: string,
    operation: OperationType,
    planId: string,
    input: { ifMatchVersion: number, idempotencyKey: string, scope?: ExecutionScope },
  ): Promise<StartExecutionResponse> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskContract(httpContracts['POST /api/v1/worksets/{id}/operations/{type}/revisions/{planId}/executions'], operation)
      : undefined), `${this.operationPath(worksetId, operation)}/revisions/${encodeURIComponent(planId)}/executions`, {
      method: 'POST',
      headers: {
        'If-Match': String(input.ifMatchVersion),
        'Idempotency-Key': input.idempotencyKey,
      },
      body: input.scope ?? {},
    })
  }

  /**
   * Session detail. `view: 'members'` is the summary shape (no components);
   * `memberId` reads one member's components. Neither: the full shape.
   */
  getExecution(
    worksetId: string,
    operation: OperationType,
    executionId: string,
    signal?: AbortSignal,
    read?: { view?: ExecutionViewMode, memberId?: string },
  ): Promise<ExecutionView> {
    const params = new URLSearchParams()
    if (read?.view)
      params.set('view', read.view)
    if (read?.memberId)
      params.set('member_id', read.memberId)
    const query = params.size
      ? `?${params}`
      : ''
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskContract(executionContract(read?.view, read?.memberId), operation)
      : undefined), `${this.operationPath(worksetId, operation)}/executions/${encodeURIComponent(executionId)}${query}`, { signal })
  }

  /** Cooperative cancel; idempotent on terminal sessions (200 either way). */
  cancelExecution(
    worksetId: string,
    operation: OperationType,
    executionId: string,
  ): Promise<ExecutionView> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskContract({
          ...httpContracts['POST /api/v1/worksets/{id}/operations/{type}/executions/{executionId}/cancel'],
          responses: { 200: 'executionFullViewResponse' },
        }, operation)
      : undefined), `${this.operationPath(worksetId, operation)}/executions/${encodeURIComponent(executionId)}/cancel`, { method: 'POST', body: {} })
  }

  /** The asynchronous cover deliveries one metadata execution queued. */
  getExecutionCovers(worksetId: string, executionId: string, signal?: AbortSignal): Promise<CoverReport> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskContract(httpContracts['GET /api/v1/worksets/{id}/operations/{type}/executions/{executionId}/covers'], 'metadata_refresh')
      : undefined), this.coversPath(worksetId, executionId), { signal })
  }

  /** Retry failed/stopped deliveries, or stop pending ones; answers the updated report. */
  changeExecutionCovers(worksetId: string, executionId: string, action: 'retry' | 'cancel'): Promise<CoverReport> {
    return this.request(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskContract(httpContracts[action === 'retry'
          ? 'POST /api/v1/worksets/{id}/operations/{type}/executions/{executionId}/covers/retry'
          : 'POST /api/v1/worksets/{id}/operations/{type}/executions/{executionId}/covers/cancel'], 'metadata_refresh')
      : undefined), `${this.coversPath(worksetId, executionId)}/${action}`, { method: 'POST', body: {} })
  }

  private coversPath(worksetId: string, executionId: string): string {
    return `${this.operationPath(worksetId, 'metadata_refresh')}/executions/${encodeURIComponent(executionId)}/covers`
  }

  /** Every mutable planning resource is addressed through its operation. */
  private operationPath(worksetId: string, operation: OperationType): string {
    return `/worksets/${encodeURIComponent(worksetId)}/operations/${encodeURIComponent(operation)}`
  }

  streamGenerationEvents(
    worksetId: string,
    operation: OperationType,
    generationId: string,
    signal: AbortSignal,
  ): AsyncGenerator<GenerationEvent> {
    return this.streamEvents(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskEventsContract(sseContracts.generation, operation)
      : undefined), `${this.operationPath(worksetId, operation)}/planning-sessions/${encodeURIComponent(generationId)}/events`, signal, 'Generation events')
  }

  streamMediaFactsEvents(signal: AbortSignal): AsyncGenerator<MediaFactsEvent> {
    return this.streamEvents(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? sseContracts.media
      : undefined), '/inventory/media-facts/events', signal, 'Media facts events')
  }

  streamExecutionEvents(
    worksetId: string,
    operation: OperationType,
    executionId: string,
    signal: AbortSignal,
    view?: ExecutionViewMode,
  ): AsyncGenerator<ExecutionEvent> {
    return this.streamEvents(((import.meta.env.DEV || import.meta.env.MODE === 'test')
      ? taskEventsContract(executionEventsContract(view), operation)
      : undefined), `${this.operationPath(worksetId, operation)}/executions/${encodeURIComponent(executionId)}/events${view
      ? `?view=${view}`
      : ''}`, signal, 'Execution events')
  }

  /** Shared GET-SSE lifecycle: fetch, error envelope, then the parsed stream. */
  private async* streamEvents<C extends SSEContract>(contract: C | undefined, path: string, signal: AbortSignal, surface: string): AsyncGenerator<SSEViews<C>> {
    const response = await fetch(this.url(path), {
      headers: this.headers(false),
      signal,
    })
    if (!response.ok)
      throw await this.toApiError(response)
    if (!response.body) {
      throw new ApiError(response.status, 'STREAM_UNAVAILABLE', `${surface} response did not include a stream`)
    }
    if (import.meta.env.DEV || import.meta.env.MODE === 'test')
      validateSSEStatus(response.status)
    yield* parseSSEStream(response.body, contract)
  }

  private url(path: string): string {
    return `${this.baseUrl}${path}`
  }

  private headers(json = false): Headers {
    const headers = new Headers({ Accept: 'application/json' })
    if (json)
      headers.set('Content-Type', 'application/json')
    if (this.token)
      headers.set('Authorization', `Bearer ${this.token}`)
    return headers
  }

  // Safety net for a hung connection (local backend): without it a request
  // that never resolves leaves query UI stuck on an infinite pending state
  // (e.g. the folder-tree page waiting on a never-settling libraries list).
  // The SSE scan stream is not routed through request() and is unaffected.
  // Mutations that trigger long server-side work override this via timeoutMs.
  private static readonly REQUEST_TIMEOUT_MS = 15_000

  private async request<C extends HttpContract>(
    contract: C | undefined,
    path: string,
    options: { method?: string, body?: WireBody<NoInfer<C>>, signal?: AbortSignal, timeoutMs?: number, headers?: Record<string, string>, keepalive?: boolean } = {},
  ): Promise<HttpResult<C>> {
    return (await this.exchange(contract, path, options)).body as HttpResult<C>
  }

  /** request() for the few reads that need a response header too (an ETag). */
  private async exchange(
    contract: HttpContract | undefined,
    path: string,
    options: { method?: string, body?: unknown, signal?: AbortSignal, timeoutMs?: number, headers?: Record<string, string>, keepalive?: boolean } = {},
  ): Promise<{ body: unknown, headers: Headers }> {
    const controller = new AbortController()
    let removeAbort: (() => void) | null = null
    if (options.signal) {
      if (options.signal.aborted) {
        // Caller already cancelled: still issue the fetch so it rejects
        // immediately with the aborted reason rather than hanging.
        controller.abort(options.signal.reason)
      }
      else {
        const forwardAbort = () => controller.abort(options.signal?.reason)
        options.signal.addEventListener('abort', forwardAbort, { once: true })
        removeAbort = () => options.signal?.removeEventListener('abort', forwardAbort)
      }
    }
    const timer = setTimeout(
      () => controller.abort(new DOMException('请求超时', 'TimeoutError')),
      options.timeoutMs ?? ApiClient.REQUEST_TIMEOUT_MS,
    )
    try {
      return await this.doRequest(contract, path, options, controller.signal)
    }
    finally {
      clearTimeout(timer)
      removeAbort?.()
    }
  }

  private async doRequest(
    contract: HttpContract | undefined,
    path: string,
    options: { method?: string, body?: unknown, headers?: Record<string, string>, keepalive?: boolean },
    signal: AbortSignal,
  ): Promise<{ body: unknown, headers: Headers }> {
    if ((import.meta.env.DEV || import.meta.env.MODE === 'test') && contract?.request && options.body !== undefined)
      await validateWire(contract.request, options.body)
    const response = await fetch(this.url(path), {
      method: options.method ?? 'GET',
      headers: {
        ...Object.fromEntries(this.headers(options.body !== undefined)),
        ...options.headers,
      },
      body: options.body === undefined
        ? undefined
        : JSON.stringify(options.body),
      signal,
      keepalive: options.keepalive,
    })
    if (!response.ok)
      throw await this.toApiError(response)
    if (response.status === 204) {
      if (import.meta.env.DEV || import.meta.env.MODE === 'test')
        await validateHTTP(contract, response.status, undefined)
      return { body: undefined, headers: response.headers }
    }
    const body: unknown = await response.json()
    if (import.meta.env.DEV || import.meta.env.MODE === 'test')
      await validateHTTP(contract, response.status, body)
    return { body, headers: response.headers }
  }

  private async toApiError(response: Response): Promise<ApiError> {
    if (response.status === 401 && this.token === null)
      this.onUnauthorized?.()
    let envelope: ErrorEnvelope = {}
    try {
      envelope = (await response.json()) as ErrorEnvelope
    }
    catch {
      // A proxy can replace the documented JSON envelope; retain useful status context.
    }
    if (import.meta.env.DEV || import.meta.env.MODE === 'test') {
      await validateWire(Object.hasOwn(envelope ?? {}, 'details')
        ? 'errorWithDetails'
        : 'errorResponse', envelope)
    }
    return new ApiError(
      response.status,
      envelope.code ?? 'HTTP_ERROR',
      envelope.message ?? `Request failed with status ${response.status}`,
      envelope.details ?? [],
    )
  }
}

/** A content route's path: each manifest segment escaped on its own. */
function contentPath(route: 'content' | 'thumbs', ref: ContentFileRef): string {
  const segments = ref.relPath.split('/').map(encodeURIComponent).join('/')
  return `/works/${encodeURIComponent(ref.rj)}/${route}/${encodeURIComponent(ref.copyId)}/${segments}`
}

/** Waits the server's Retry-After, ending early with the caller's abort. */
export function backOff(seconds: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted)
      return reject(signal.reason)
    const onAbort = () => {
      clearTimeout(timer)
      reject(signal?.reason)
    }
    const timer = setTimeout(() => {
      signal?.removeEventListener('abort', onAbort)
      resolve()
    }, seconds * 1000)
    signal?.addEventListener('abort', onAbort, { once: true })
  })
}

export const apiClientKey: InjectionKey<ApiClientContract> = Symbol('api-client')

export function useApiClient(): ApiClientContract {
  const client = inject(apiClientKey)
  if (!client)
    throw new Error('ApiClient was not provided')
  return client
}

/** Every operation reads its sessions as per-member summaries. */
export function executionViewFor(_operation: OperationType): ExecutionViewMode {
  return 'members'
}
