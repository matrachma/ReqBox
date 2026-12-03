import { useSyncExternalStore } from 'react'

export type ThemePreference = 'dark' | 'light' | 'system'
export type ResolvedTheme = 'dark' | 'light'

export const THEME_STORAGE_KEY = 'reqbox-theme'

export const THEME_COLORS: Record<ResolvedTheme, string> = {
  dark: '#0b0e14',
  light: '#f8fafc',
}

export interface ThemeDocument {
  documentElement: {
    style: { colorScheme: string }
    setAttribute: (name: string, value: string) => void
  }
  querySelector: (selector: string) => { setAttribute: (name: string, value: string) => void } | null
}

/** Parse a persisted theme preference, falling back to 'system'. */
export function parseTheme(raw: string | null | undefined): ThemePreference {
  if (raw === 'dark' || raw === 'light' || raw === 'system') return raw
  return 'system'
}

/** Resolve preference + OS dark-mode flag to an effective theme. */
export function resolveTheme(pref: ThemePreference, systemDark: boolean): ResolvedTheme {
  if (pref === 'dark' || pref === 'light') return pref
  return systemDark ? 'dark' : 'light'
}

/** Apply the resolved theme to the document root and meta tags. */
export function applyTheme(
  resolved: ResolvedTheme,
  doc: ThemeDocument | undefined = typeof document !== 'undefined' ? document : undefined,
): ResolvedTheme {
  if (!doc) return resolved
  doc.documentElement.setAttribute('data-theme', resolved)
  doc.documentElement.style.colorScheme = resolved
  doc.querySelector('meta[name="theme-color"]')?.setAttribute('content', THEME_COLORS[resolved])
  doc.querySelector('meta[name="color-scheme"]')?.setAttribute('content', resolved)
  return resolved
}

function readStoredTheme(): ThemePreference {
  try {
    if (typeof localStorage === 'undefined') return 'system'
    return parseTheme(localStorage.getItem(THEME_STORAGE_KEY))
  } catch {
    return 'system'
  }
}

function readSystemDark(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return true
  return window.matchMedia('(prefers-color-scheme: dark)').matches
}

interface ThemeSnapshot {
  preference: ThemePreference
  resolved: ResolvedTheme
}

let current: ThemeSnapshot = (() => {
  const preference = readStoredTheme()
  return { preference, resolved: resolveTheme(preference, readSystemDark()) }
})()

const listeners = new Set<() => void>()

function emit(next: ThemeSnapshot) {
  current = next
  for (const l of listeners) l()
}

export function setThemePreference(preference: ThemePreference): ResolvedTheme {
  try {
    if (typeof localStorage !== 'undefined') localStorage.setItem(THEME_STORAGE_KEY, preference)
  } catch {
    /* ignore storage errors */
  }
  const resolved = applyTheme(resolveTheme(preference, readSystemDark()))
  emit({ preference, resolved })
  return resolved
}

let mediaInitialized = false

/** Sync initial theme and subscribe to OS prefers-color-scheme changes. */
export function initTheme() {
  const preference = readStoredTheme()
  const resolved = applyTheme(resolveTheme(preference, readSystemDark()))
  current = { preference, resolved }

  if (mediaInitialized || typeof window === 'undefined' || typeof window.matchMedia !== 'function') return
  mediaInitialized = true
  const mq = window.matchMedia('(prefers-color-scheme: dark)')
  const onChange = () => {
    if (current.preference !== 'system') return
    const nextResolved = applyTheme(resolveTheme('system', mq.matches))
    if (nextResolved !== current.resolved) emit({ preference: 'system', resolved: nextResolved })
  }
  mq.addEventListener('change', onChange)
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

function getSnapshot(): ThemeSnapshot {
  return current
}

export function useTheme() {
  const snap = useSyncExternalStore(subscribe, getSnapshot, getSnapshot)
  return {
    preference: snap.preference,
    resolved: snap.resolved,
    setPreference: setThemePreference,
  }
}
