export type ColorSchemeMode = 'system' | 'light' | 'dark'

export const THEME_STORAGE_KEY = 'color-scheme'

export function readStoredScheme(): ColorSchemeMode {
  try {
    const val = localStorage.getItem(THEME_STORAGE_KEY)
    if (val === 'light' || val === 'dark') {
      return val
    }
  } catch {
    // ignore storage errors
  }
  return 'system'
}

export function applyScheme(mode: ColorSchemeMode) {
  const meta = document.querySelector<HTMLMetaElement>('meta[name="color-scheme"]')
  const content = mode === 'system' ? 'light dark' : mode
  if (meta) {
    meta.content = content
  }
  try {
    if (mode === 'system') {
      localStorage.removeItem(THEME_STORAGE_KEY)
    } else {
      localStorage.setItem(THEME_STORAGE_KEY, mode)
    }
  } catch {
    // ignore storage errors
  }
}
