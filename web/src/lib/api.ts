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
