/**
 * UI theme preference. Stored per device in localStorage (not in server
 * settings). index.html carries an inline copy of parse/resolve/apply so the
 * theme is set before first paint; keep the two in sync.
 */
export type ThemePref = 'dark' | 'light' | 'system'
export type Theme = 'dark' | 'light'

export const THEME_KEY = 'reqbox-theme'
export const THEME_PREFS: ThemePref[] = ['dark', 'light', 'system']

/** Browser chrome / status bar colour per theme (matches the header panel). */
export const THEME_COLORS: Record<Theme, string> = { dark: '#0b0e14', light: '#ffffff' }

const DARK_QUERY = '(prefers-color-scheme: dark)'

export function parseThemePref(v: unknown): ThemePref {
  return v === 'dark' || v === 'light' || v === 'system' ? v : 'system'
}

export function resolveTheme(pref: ThemePref, systemDark: boolean): Theme {
  if (pref === 'system') return systemDark ? 'dark' : 'light'
  return pref
}

/** Writes data-theme on the root element and updates the theme-color meta. */
export function applyTheme(theme: Theme, doc: Document = document) {
  doc.documentElement.dataset.theme = theme
  let meta = doc.querySelector<HTMLMetaElement>('meta[name="theme-color"]')
  if (!meta) {
    meta = doc.createElement('meta')
    meta.name = 'theme-color'
    doc.head.appendChild(meta)
  }
  meta.content = THEME_COLORS[theme]
  const scheme = doc.querySelector<HTMLMetaElement>('meta[name="color-scheme"]')
  if (scheme) scheme.content = theme
}

export function loadThemePref(): ThemePref {
  try {
    return parseThemePref(localStorage.getItem(THEME_KEY))
  } catch {
    return 'system'
  }
}

export function systemPrefersDark(): boolean {
  return typeof matchMedia === 'function' ? matchMedia(DARK_QUERY).matches : true
}

export function currentTheme(): Theme {
  return document.documentElement.dataset.theme === 'light' ? 'light' : 'dark'
}

type Listener = (t: Theme) => void
const listeners = new Set<Listener>()
let stopSystemWatch: (() => void) | null = null

function update(pref: ThemePref) {
  const t = resolveTheme(pref, systemPrefersDark())
  applyTheme(t)
  listeners.forEach((l) => l(t))
}

/** Applies a preference, persists it, and follows the OS while it's "system". */
export function setThemePref(pref: ThemePref) {
  try {
    localStorage.setItem(THEME_KEY, pref)
  } catch {
    /* private mode */
  }
  watchTheme(pref)
}

/** Applies the preference and (re)installs the system-scheme listener. */
export function watchTheme(pref: ThemePref = loadThemePref()) {
  stopSystemWatch?.()
  stopSystemWatch = null
  if (pref === 'system' && typeof matchMedia === 'function') {
    const m = matchMedia(DARK_QUERY)
    const on = () => update('system')
    m.addEventListener('change', on)
    stopSystemWatch = () => m.removeEventListener('change', on)
  }
  update(pref)
}

/** Subscribe to effective theme changes; returns an unsubscribe function. */
export function onThemeChange(l: Listener): () => void {
  listeners.add(l)
  return () => listeners.delete(l)
}
