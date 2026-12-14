export const SECRET_UNCHANGED = '__UNCHANGED__'

export interface AuthStatusResponse {
  needsSetup: boolean
  authenticated: boolean
  disableLocalLogin: boolean
  authentikEnabled: boolean
  authentikButtonText: string
  username?: string
  authMethod?: string
}

export interface HealthResponse {
  status: string
  service: string
  version: string
  goVersion: string
  uptimeSeconds: number
  timestamp: string
}

export interface AdminMeResponse {
  username: string
  apiKey: string
  authMethod: string
  createdAt: string
  updatedAt: string
}

export interface SystemSettingsResponse {
  siteTitle: string
  hasTmdbKey: boolean
  httpProxy: string
  logLevel: string
  dataDir: string
  port: string
  disableLocal: boolean
}

export interface AuthentikConfigView {
  enable: boolean
  issuer: string
  clientId: string
  hasClientSecret: boolean
  buttonText: string
  insecureSkipVerify: boolean
}

export interface AuthentikBinding {
  sub: string
  username: string
  email: string
  name: string
  issuer: string
  boundAt: string
}

export interface AuthentikSettingsResponse {
  config: AuthentikConfigView
  binding: AuthentikBinding | null
  callbackUrl: string
  disableLocalLogin: boolean
}

export type MediaServerType = 'emby' | 'jellyfin'

export interface MediaConfigView {
  type: MediaServerType
  enable: boolean
  host: string
  playHost: string
  hasApiKey: boolean
  username: string
  insecureSkipVerify: boolean
}

export interface MediaSettingsResponse {
  config: MediaConfigView
  webhookUrl: string
}

export interface MediaServerStatus {
  configured: boolean
  enabled: boolean
  online: boolean
  type: MediaServerType
  serverName?: string
  version?: string
  serverId?: string
  error?: string
}

export interface MediaCounts {
  movieCount: number
  seriesCount: number
  episodeCount: number
}

export interface MediaLibraryItem {
  id: string
  name: string
  collectionType: string
  imageUrl: string
}

export interface MediaCard {
  id: string
  name: string
  type: string
  imageUrl: string
  playUrl: string
  percent?: number
}

export interface MediaDashboardData {
  status: MediaServerStatus
  counts: MediaCounts
  libraries: MediaLibraryItem[]
  resume: MediaCard[]
  latest: MediaCard[]
}

export interface DownloaderConfigView {
  type: 'qbittorrent'
  enable: boolean
  host: string
  username: string
  hasPassword: boolean
  insecureSkipVerify: boolean
  defaultSavePath: string
  defaultCategory: string
  defaultTags: string
  paused: boolean
}

export interface DownloaderSettingsResponse {
  config: DownloaderConfigView
}

export interface DownloaderStatus {
  configured: boolean
  enabled: boolean
  online: boolean
  inCooldown: boolean
  retryAfterSeconds: number
  type: 'qbittorrent'
  version?: string
  downloadSpeed: number
  uploadSpeed: number
  freeDiskBytes: number
  activeCount: number
  totalCount: number
  error?: string
  message?: string
}

export interface TorrentItem {
  hash: string
  name: string
  size: number
  progress: number
  dlSpeed: number
  upSpeed: number
  eta: number
  state: string
  category: string
  tags: string
  savePath: string
  addedOn: number
}

export interface DownloaderDashboardData {
  status: DownloaderStatus
  torrents: TorrentItem[]
  categories: string[]
}

export interface StorageInfoResponse {
  path: string
  freeBytes: number
  totalBytes: number
}

export type MediaCategoryType = 'movie' | 'tv' | 'anime'
export type TransferMode = 'link' | 'softlink' | 'copy' | 'move'
export type OverwriteMode = 'never' | 'size' | 'always'

export interface ParsedMeta {
  rawName: string
  revName: string
  title: string
  enTitle?: string
  originalTitle?: string
  year?: string
  type: MediaCategoryType
  isAnime: boolean
  isSpecial: boolean
  season: number | null
  episodes?: number[]
  part?: string
  revision?: string
  resolution?: string
  source?: string
  videoCodec?: string
  audioCodec?: string
  effect?: string
  releaseGroup?: string
}

export interface TMDBInfo {
  id: number
  type: MediaCategoryType
  title: string
  originalTitle: string
  enTitle: string
  year: string
  releaseDate: string
  overview: string
  posterPath: string
  voteAverage: number
  genres: string[]
  originCountry: string[]
  episodeTitle?: string
}

export interface TMDBCandidate {
  id: number
  type: MediaCategoryType
  title: string
  originalTitle: string
  year: string
  overview?: string
  originCountry?: string[]
}

export interface RecognizeResult {
  matched: boolean
  method: string
  mediaType: MediaCategoryType
  category: string
  parsed: ParsedMeta
  tmdb?: TMDBInfo
  warnings?: string[]
  confidence: number
}

export interface CustomWord {
  id: number
  wordType: 1 | 2 | 3 | 4
  pattern: string
  replacement: string
  frontRe: string
  backRe: string
  offsetExpr: string
  isRegex: boolean
  enabled: boolean
  note: string
  createdAt: string
}

export interface AIConfigView {
  enabled: boolean
  provider: 'openai' | 'claude' | 'gemini' | 'local'
  baseUrl: string
  hasApiKey: boolean
  model: string
  webSearch: boolean
  tavilyEnabled: boolean
  hasTavilyKey: boolean
}

export interface TransferSettings {
  defaultMode: TransferMode
  overwriteMode: OverwriteMode
  minFileSizeMb: number
  movieTargetDir: string
  tvTargetDir: string
  animeTargetDir: string
  unknownDir: string
  movieFormat: string
  tvFormat: string
  secondaryCategory: boolean
  scrapeNfo: boolean
  scrapeImages: boolean
  collectionGuideTxt: boolean
  refreshMediaServer: boolean
}

export interface CategoryRule {
  name: string
  attributes?: Record<string, string>
}

export interface CategoryConfig {
  enabled: boolean
  movie: CategoryRule[]
  tv: CategoryRule[]
  anime: CategoryRule[]
}

export interface TransferHistoryRecord {
  id: number
  sourcePath: string
  destPath: string
  mode: TransferMode
  mediaType: string
  tmdbId: number
  title: string
  year: string
  category: string
  season: number | null
  episode: string
  sizeBytes: number
  status: 'success' | 'failed' | 'skipped'
  message: string
  createdAt: string
}

export interface UnmatchedRecord {
  id: number
  sourcePath: string
  targetDir: string
  mode: TransferMode
  reason: string
  sizeBytes: number
  status: 'pending' | 'resolved' | 'ignored'
  createdAt: string
  updatedAt: string
}

export interface SyncDir {
  id: number
  sourceDir: string
  targetDir: string
  unknownDir: string
  mode: TransferMode
  renameEnabled: boolean
  compatibility: boolean
  enabled: boolean
  note: string
  createdAt: string
  updatedAt: string
}

export interface BatchTransferReport {
  totalFiles: number
  succeeded: number
  skipped: number
  unmatched: number
  failed: number
  guideWritten?: string
  items: {
    sourcePath: string
    destPath: string
    status: string
    message: string
    title?: string
    tmdbId?: number
    category?: string
  }[]
}

export class ApiError extends Error {
  status: number
  code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.status = status
    this.code = code
  }
}

export async function apiRequest<T>(url: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers)
  if (init?.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  const res = await fetch(url, {
    credentials: 'same-origin',
    cache: 'no-store',
    ...init,
    headers,
  })
  const text = await res.text()
  let parsed: Record<string, unknown> = {}
  if (text) {
    try {
      parsed = JSON.parse(text) as Record<string, unknown>
    } catch {
      // ignore non-json
    }
  }
  if (!res.ok) {
    const msg =
      (typeof parsed.message === 'string' && parsed.message) || `请求失败（HTTP ${res.status}）`
    const code = (typeof parsed.error === 'string' && parsed.error) || 'request_failed'
    throw new ApiError(res.status, code, msg)
  }
  return parsed as T
}
