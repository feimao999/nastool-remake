export const SECRET_UNCHANGED = '__UNCHANGED__'
export const GITHUB_REPO_URL = 'https://github.com/feimao999/nastool-remake'

export type SecretRevealTarget =
  | 'tmdb'
  | 'media'
  | 'media_webhook'
  | 'downloader'
  | 'ai'
  | 'tavily'
  | 'authentik'
  | 'notify'

export async function revealSecret(target: SecretRevealTarget, id?: string): Promise<string> {
  const res = await apiRequest<{ value: string }>('/api/settings/secret/reveal', {
    method: 'POST',
    body: JSON.stringify({ target, id: id || '' }),
  })
  return res.value ?? ''
}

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
  storagePath: string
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
  hasWebhookKey?: boolean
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

export interface DashboardDisplaySettings {
  showTopStats: boolean
  showResume: boolean
  showLatest: boolean
  showDownloader: boolean
}

export interface DownloadDirRule {
  mediaType: '' | 'movie' | 'tv' | 'anime'
  category: string
  savePath: string
  containerPath: string
}

export interface DownloaderConfigView {
  id: string
  name: string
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
  monitor: boolean
  transferMode: TransferMode
  onlyNastool: boolean
  isolationTag: string
  matchPath: boolean
  downloadDirs: DownloadDirRule[]
}

export interface MultiDownloadersResponse {
  defaultId: string
  monitorIntervalSeconds: number
  speedPollSeconds: number
  torrentPollSeconds: number
  offlineNotify: boolean
  clients: DownloaderConfigView[]
}

export interface DownloaderSettingsResponse {
  config: DownloaderConfigView
}

export interface DownloaderSpeedStats {
  id?: string
  name?: string
  configured: boolean
  enabled: boolean
  online: boolean
  inCooldown: boolean
  retryAfterSeconds: number
  downloadSpeed: number
  uploadSpeed: number
  error?: string
}

export interface DownloaderStatus {
  id?: string
  name?: string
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
  forceStart?: boolean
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
  customPath?: boolean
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
  priority: boolean
  provider: 'openai' | 'claude' | 'gemini' | 'local'
  baseUrl: string
  hasApiKey: boolean
  model: string
  webSearch: boolean
  tavilyEnabled: boolean
  hasTavilyKey: boolean
  smartEpisodeOffset: boolean
  smartCollectionPlan: boolean
  compactLog: boolean
}

export type MediaRefreshMode = 'off' | 'immediate' | 'scheduled'

export interface PendingMediaRefresh {
  dirty: boolean
  pendingCount: number
  lastTransferAt: string
  lastRefreshDate: string
  lastRefreshAt: string
}

export interface TransferSettings {
  hasTmdbKey?: boolean
  tmdbKey?: string
  tmdbCacheExpireEnabled: boolean
  tmdbCacheExpireDays: number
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
  mediaRefreshMode: MediaRefreshMode
  mediaRefreshTime: string
  historyMaxRecords?: number
  pendingRefresh?: PendingMediaRefresh
}

export interface TMDBCacheEntry {
  cacheKey: string
  displayName: string
  mediaType: MediaCategoryType
  tmdbId: number
  title: string
  originalTitle: string
  year: string
  posterPath: string
  backdropPath: string
  source: string
  expiresAt: string
  createdAt: string
  updatedAt: string
}

export interface TMDBCacheListResponse {
  items: TMDBCacheEntry[]
  total: number
  page: number
  pageSize: number
  expireEnabled: boolean
  expireDays: number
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

// --- Phase 4: Mikan & Subscribe Types ---

export interface MikanQuickPreset {
  key: string
  label: string
  pattern: string
}

export interface MikanDefaultSettings {
  mikanDomain: string
  apiKey: string
  defaultEnableDownload: boolean
  globalIntervalEnable: boolean
  intervalMinutes: number
  autoComplete: boolean
  skipNoEpisode?: boolean
  defaultDownloaderId: string
  defaultSavePath: string
  useProxy: boolean
  defaultQuickIncludes: string[]
  defaultCustomInclude: string
  defaultCustomExclude: string
}

export interface MikanAccountSyncConfig {
  enabled: boolean
  token: string
  autoSync: boolean
  intervalHours: number
  initialized: boolean
  ignoredKeys?: string[]
  lastSyncAt?: string
  lastSyncNote?: string
}

export interface MikanAccountSyncItem {
  key: string
  bangumiId: string
  subgroupId: string
  title: string
  subgroupName: string
  coverUrl: string
  rssUrl: string
  bangumiUrl: string
  language: string
  year: string
  inCurrentSeason: boolean
  status: 'pending' | 'subscribed' | 'completed' | 'ignored'
  localSubId?: string
}

export interface MikanAccountSyncPreview {
  config: MikanAccountSyncConfig
  currentSeasonLabel: string
  total: number
  pendingCount: number
  currentSeasonCount: number
  subscribedCount: number
  completedCount: number
  ignoredCount: number
  items: MikanAccountSyncItem[]
}

export interface MikanAccountSyncResult {
  ok: boolean
  needsInit?: boolean
  added: number
  skipped: number
  ignored: number
  failed: number
  addedTitles?: string[]
  message: string
  config: MikanAccountSyncConfig
}

export interface MikanSubscription {
  id: string
  bangumiId: string
  subgroupId: string
  name: string
  rawName: string
  subgroupName: string
  rssUrl: string
  bangumiUrl: string
  tmdbId: number
  year: string
  season: number
  posterUrl: string
  backdropUrl: string
  overview: string
  airWeekday: number
  startEpisode?: number
  totalEpisodes: number
  manualTotalEpisodes: boolean
  manualTotalOverride?: boolean
  tmdbEpCheckCount: number
  nextTmdbEpCheckTs: number
  autoComplete: boolean
  disableOffset: boolean
  skipNoEpisode?: boolean
  skipNoEpisodeOverride?: boolean
  offsetValue: number
  cachedEpOffset?: { tmdbId: number; season: number; offset: number } | null
  hidden: boolean
  enabled: boolean
  enabledOverride?: boolean
  intervalMinutes: number
  quickIncludes: string[]
  customInclude: string
  customExclude: string
  savePath: string
  category: string
  tags: string
  downloaderId?: string
  downloadedEnclosures: string[]
  downloadedEpisodes: string[]
  episodeVersions: Record<string, number>
  failedEnclosures: Record<string, number>
  downloadCount: number
  lastCheckAt: string
  lastError: string
  createdAt: string
  updatedAt: string
}

export interface MikanTMDBEpisodesResponse {
  tmdbId: number
  showName: string
  viewedSeason: number
  currentSeason: number
  fallbackFromSeason?: number
  seasons: {
    seasonNumber: number
    name: string
    episodeCount: number
    airDate?: string
  }[]
  episodes: {
    episodeNumber: number
    name: string
    airDate?: string
  }[]
}

export interface IndexerSiteConfig {
  id: string
  name: string
  category: 'anime' | 'tv' | 'general'
  description: string
  defaultDomain: string
  customDomain: string
  enabled: boolean
}

export interface IndexerSettings {
  useProxy: boolean
  sites: IndexerSiteConfig[]
}

export async function copyTextWithFallback(text: string): Promise<boolean> {
  if (!text) return false
  if (typeof navigator !== 'undefined' && navigator.clipboard && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      // Fall back to execCommand for LAN HTTP or restricted browsers.
    }
  }
  try {
    const ta = document.createElement('textarea')
    ta.value = text
    ta.setAttribute('readonly', '')
    ta.style.position = 'fixed'
    ta.style.top = '-9999px'
    ta.style.left = '-9999px'
    document.body.appendChild(ta)
    ta.focus()
    ta.select()
    const ok = document.execCommand('copy')
    document.body.removeChild(ta)
    return ok
  } catch {
    return false
  }
}

export interface MikanRSSPreviewItem {
  title: string
  enclosure: string
  link: string
  pubDate: string
  sizeBytes: number
  rawEpisodeKey: string
  episodeKey: string
  season: number
  episode: number
  revision: number
  isRecap: boolean
  isBatch?: boolean
  filterMatch: boolean
  filterReason: string
  downloaded: boolean
  exactDownloaded?: boolean
  episodeSkipped?: boolean
  failedCount: number
}

export interface MikanEpisodeStatus {
  episodeNumber: number
  key: string
  name: string
  airDate?: string
  aired: boolean
  downloaded: boolean
  inLibrary: boolean
  missing: boolean
}

export interface MikanMissingReport {
  subId: string
  tmdbId: number
  season: number
  subscribedSeason?: number
  fallbackFromSeason?: number
  totalEpisodes: number
  airedEpisodes: number
  downloadedCount: number
  libraryCount: number
  missingEpisodes: number[]
  libraryMissingEpisodes: number[]
  mediaOnline: boolean
  libraryPlayUrl?: string
  warning?: string
  episodes: MikanEpisodeStatus[]
}

export interface MikanHistoryItem {
  id: string
  subId: string
  bangumiId: string
  subgroupId: string
  name: string
  year: string
  season: number
  tmdbId: number
  subgroupName: string
  rssUrl: string
  bangumiUrl: string
  posterUrl: string
  overview: string
  totalEpisodes: number
  downloadedCount: number
  quickIncludes: string[]
  customInclude: string
  customExclude: string
  finishedAt: string
}

export interface SubscribeQuickPreset {
  key: string
  label: string
  pattern: string
}

export interface SubscribeDefaultSettings {
  defaultEnableDownload: boolean
  globalIntervalEnable: boolean
  intervalMinutes: number
  autoComplete: boolean
  skipNoEpisode?: boolean
  defaultDownloaderId: string
  defaultSavePath: string
  defaultQuickIncludes: string[]
  defaultSubgroup: string
  recentSubgroups: string[]
  defaultIncludeRule: string
  defaultExcludeRule: string
}

export interface MediaSubscription {
  id: number
  mediaType: 'movie' | 'tv'
  name: string
  year: string
  tmdbId: number
  season: number
  posterUrl: string
  overview: string
  keyword: string
  subgroup?: string
  quickIncludes: string[]
  includeRule: string
  excludeRule: string
  minSizeMb: number
  maxSizeMb: number
  startEpisode?: number
  totalEpisodes: number
  manualTotalEpisodes?: boolean
  manualTotalOverride?: boolean
  tmdbEpCheckCount?: number
  nextTmdbEpCheckTs?: number
  lackEpisodes: number[]
  downloadedEpisodes: number[]
  downloadedEnclosures?: string[]
  savePath: string
  category: string
  tags: string
  downloaderId?: string
  overEdition: boolean
  intervalMinutes: number
  enabled: boolean
  enabledOverride?: boolean
  hidden: boolean
  autoComplete: boolean
  autoCompleteOverride?: boolean
  state: 'active' | 'paused' | 'completed'
  note: string
  lastCheckAt: string
  createdAt: string
  updatedAt: string
  mediaOnline: boolean
  inLibrary: boolean
  libraryPlayUrl?: string
  libraryEpisodes?: number[]
  archived?: boolean
}

export interface SubscribeCompletedHistoryItem {
  id: number
  subId: number
  mediaType: 'movie' | 'tv'
  name: string
  year: string
  tmdbId: number
  season: number
  posterUrl: string
  overview: string
  totalEpisodes: number
  downloadedCount: number
  quickIncludes: string[]
  includeRule: string
  excludeRule: string
  finishedAt: string
}

export interface SubscribeIndexerPreviewItem {
  title: string
  enclosure: string
  link?: string
  siteName?: string
  sizeBytes: number
  pubDate?: string
  season?: number
  episodes?: number[]
  episodeLabel?: string
  matchedShow: boolean
  filterMatch: boolean
  filterReason?: string
  downloaded: boolean
  status: 'will_download' | 'downloaded' | 'skipped' | 'filtered'
}

export interface SubscribeIndexerPreviewResponse {
  items: SubscribeIndexerPreviewItem[]
  warning?: string
  fromCache: boolean
  cachedAt?: string
}

export interface SubscribeSearchCandidate {
  id: number
  mediaType: 'movie' | 'tv'
  title: string
  originalTitle: string
  year: string
  overview: string
  posterUrl?: string
  inLibrary: boolean
  subscribed: boolean
  libraryPlayUrl?: string
}

export interface SubscribeMissingReport {
  subId: number
  tmdbId: number
  season: number
  subscribedSeason?: number
  fallbackFromSeason?: number
  totalEpisodes: number
  airedEpisodes: number
  downloadedCount: number
  libraryCount: number
  missingEpisodes: number[]
  libraryMissingEpisodes: number[]
  mediaOnline: boolean
  warning?: string
  seasons?: {
    seasonNumber: number
    episodeCount: number
    airDate?: string
    name?: string
  }[]
  episodes: {
    episodeNumber: number
    name: string
    airDate?: string
    aired: boolean
    downloaded: boolean
    inLibrary: boolean
    missing: boolean
  }[]
}

export interface RSSTask {
  id: number
  name: string
  rssUrl: string
  format: 'xml' | 'json'
  mode: 'N' | 'D' | 'R'
  recognizeEnabled: boolean
  includeRule: string
  excludeRule: string
  minSizeMb: number
  maxSizeMb: number
  intervalMinutes: number
  savePath: string
  category: string
  tags: string
  downloaderId?: string
  useProxy: boolean
  enabled: boolean
  notifyEnabled: boolean
  notifyIntervalDays: number
  lastNotifyAt?: string
  pendingNotifyCount?: number
  lastRunAt: string
  lastStatus: string
  createdAt: string
  updatedAt: string
}

export interface RSSPreviewItem {
  title: string
  enclosure: string
  link: string
  pubDate?: string
  sizeBytes: number
  mediaType?: string
  tmdbId?: number
  matchedTitle?: string
  season?: number
  episode?: number
  filterMatch: boolean
  filterReason: string
  processed: boolean
  inLibrary: boolean
}

export interface RSSHistoryItem {
  id: number
  taskId: number
  taskName: string
  title: string
  enclosure: string
  mediaType: string
  tmdbId: number
  season: number
  episode: number
  sizeBytes: number
  status: string
  createdAt: string
}

export interface SubscribeCalendarEvent {
  id: string
  source: 'movie' | 'tv' | 'mikan' | 'both'
  mediaType: 'movie' | 'tv'
  title: string
  subName: string
  episodeTitle?: string
  date: string
  year?: string
  season?: number
  episodeNumber?: number
  posterUrl?: string
  rating?: number
  tmdbId?: number
  subId?: number
  mikanSubId?: string
  downloaded: boolean
  inLibrary: boolean
}

export interface SubscribeCalendarMikanItem {
  id: string
  name: string
  posterUrl?: string
  season: number
  tmdbId: number
  airWeekday: number
  downloaded: number
  total: number
}

export interface SubscribeCalendarResponse {
  events: SubscribeCalendarEvent[]
  mikanWeekly: SubscribeCalendarMikanItem[]
  warning?: string
}

export interface NotifyChannel {
  id: string
  name: string
  type: 'ntfy' | 'telegram' | 'webhook'
  enabled: boolean
  events: string[]
  config: Record<string, string>
  hasToken: boolean
  createdAt: string
  updatedAt: string
}

export interface NotifyLogItem {
  id: number
  channelId: string
  channelName: string
  channelType: string
  eventType: string
  title: string
  message: string
  status: string
  error?: string
  createdAt: string
}

export interface BackupSnapshot {
  name: string
  sizeBytes: number
  createdAt: string
}

export interface BackupInfo {
  dbSizeBytes: number
  backupDir: string
  snapshots: BackupSnapshot[]
}

export interface LogEntry {
  id: number
  time: string
  level: 'INFO' | 'WARN' | 'ERROR'
  source: string
  message: string
}

export interface SchedulerTask {
  id: string
  name: string
  description: string
  interval: string
  lastRunAt: string
  nextRunAt: string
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
