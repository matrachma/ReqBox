import { useEffect, useRef, useState, type ReactNode } from 'react'
import { X } from 'lucide-react'
import { methodColor } from '../lib/format'
import { useApp, useDialogs } from '../store'

export function cx(...c: (string | false | null | undefined)[]) {
  return c.filter(Boolean).join(' ')
}

export function MethodBadge({ method, className }: { method: string; className?: string }) {
  const m = method.toUpperCase()
  return (
    <span className={cx('mono shrink-0 text-[11px] font-bold tracking-tight', methodColor(m), className)}>
      {m === 'DELETE' ? 'DEL' : m === 'OPTIONS' ? 'OPT' : m}
    </span>
  )
}

export function Toggle({
  checked,
  onChange,
  label,
  className,
}: {
  checked: boolean
  onChange: (v: boolean) => void
  label?: ReactNode
  className?: string
}) {
  return (
    <label className={cx('flex min-h-11 cursor-pointer items-center gap-3', className)}>
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        onClick={() => onChange(!checked)}
        className={cx(
          'relative h-6 w-10 shrink-0 rounded-full transition-colors',
          checked ? 'bg-accent' : 'bg-track',
        )}
      >
        <span
          className={cx(
            'absolute top-0.5 left-0.5 h-5 w-5 rounded-full bg-knob shadow-xs transition-transform',
            checked && 'translate-x-4',
          )}
        />
      </button>
      {label && <span className="text-sm">{label}</span>}
    </label>
  )
}

export function Checkbox({ checked, onChange, title }: { checked: boolean; onChange: (v: boolean) => void; title?: string }) {
  return (
    <button
      type="button"
      title={title}
      aria-pressed={checked}
      onClick={() => onChange(!checked)}
      className="flex h-11 w-9 shrink-0 items-center justify-center"
    >
      <span
        className={cx(
          'flex h-5 w-5 items-center justify-center rounded border text-[11px] font-bold',
          checked ? 'border-accent bg-accent text-on-accent' : 'border-control-border',
        )}
      >
        {checked ? '✓' : ''}
      </span>
    </button>
  )
}

/** Horizontally scrollable tab strip (chips). */
export function Tabs<T extends string>({
  tabs,
  value,
  onChange,
  className,
}: {
  tabs: { id: T; label: ReactNode; badge?: ReactNode }[]
  value: T
  onChange: (v: T) => void
  className?: string
}) {
  return (
    <div className={cx('no-scrollbar flex gap-1 overflow-x-auto', className)} role="tablist">
      {tabs.map((t) => (
        <button
          key={t.id}
          role="tab"
          aria-selected={value === t.id}
          onClick={() => onChange(t.id)}
          className={cx(
            'chip gap-1.5',
            value === t.id ? 'bg-tab-active text-fg' : 'text-muted hover:text-fg',
          )}
        >
          {t.label}
          {t.badge !== undefined && t.badge !== 0 && t.badge !== '' && (
            <span className="rounded-full bg-accent/20 px-1.5 text-[10px] leading-4 text-accent">{t.badge}</span>
          )}
        </button>
      ))}
    </div>
  )
}

/** Bottom sheet on mobile, centered modal on larger screens. */
export function Sheet({
  open,
  onClose,
  title,
  children,
  footer,
  wide,
}: {
  open: boolean
  onClose: () => void
  title: ReactNode
  children: ReactNode
  footer?: ReactNode
  wide?: boolean
}) {
  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])
  if (!open) return null
  return (
    <div className="fixed inset-0 z-50 flex items-end justify-center sm:items-center sm:p-4">
      <div className="absolute inset-0 bg-backdrop" onClick={onClose} />
      <div
        role="dialog"
        aria-modal="true"
        className={cx(
          'safe-bottom relative flex max-h-[92dvh] w-full flex-col rounded-t-2xl border border-line bg-panel shadow-2xl sm:rounded-2xl',
          wide ? 'sm:max-w-3xl' : 'sm:max-w-md',
        )}
      >
        <div className="flex items-center gap-2 border-b border-line py-1 pr-1 pl-4">
          <h2 className="min-w-0 flex-1 truncate text-base font-semibold">{title}</h2>
          <button className="btn-ghost" onClick={onClose} aria-label="Close">
            <X size={20} />
          </button>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto p-4">{children}</div>
        {footer && <div className="flex justify-end gap-2 border-t border-line p-3">{footer}</div>}
      </div>
    </div>
  )
}

export function Empty({ icon, title, hint, action }: { icon?: ReactNode; title: string; hint?: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex flex-col items-center justify-center gap-2 px-6 py-12 text-center text-muted">
      {icon && <div className="text-empty-icon">{icon}</div>}
      <div className="text-sm font-medium text-fg/80">{title}</div>
      {hint && <div className="max-w-xs text-xs">{hint}</div>}
      {action}
    </div>
  )
}

export function Toasts() {
  const toasts = useApp((s) => s.toasts)
  const dismiss = useApp((s) => s.dismissToast)
  return (
    <div className="pointer-events-none fixed inset-x-0 top-2 z-[60] flex flex-col items-center gap-2 px-3">
      {toasts.map((t) => (
        <button
          key={t.id}
          onClick={() => dismiss(t.id)}
          className={cx(
            'pointer-events-auto max-w-md rounded-lg border px-4 py-2.5 text-left text-sm shadow-lg backdrop-blur',
            t.kind === 'error' && 'border-err-border bg-err-toast-bg text-err-fg',
            t.kind === 'success' && 'border-ok-border bg-ok-toast-bg text-ok-fg',
            t.kind === 'info' && 'border-line bg-panel-2/95',
          )}
        >
          {t.text}
        </button>
      ))}
    </div>
  )
}

/** Global prompt / confirm / action-sheet dialogs driven by useDialogs. */
export function Dialogs() {
  const { prompt, confirm, actions } = useDialogs()
  const [value, setValue] = useState('')
  const inputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (prompt) {
      setValue(prompt.value)
      setTimeout(() => inputRef.current?.select(), 50)
    }
  }, [prompt])

  const closePrompt = (v: string | null) => {
    prompt?.resolve(v)
    useDialogs.setState({ prompt: null })
  }
  const closeConfirm = (v: boolean) => {
    confirm?.resolve(v)
    useDialogs.setState({ confirm: null })
  }
  const closeActions = () => useDialogs.setState({ actions: null })

  return (
    <>
      <Sheet
        open={!!prompt}
        onClose={() => closePrompt(null)}
        title={prompt?.title}
        footer={
          <>
            <button className="btn-ghost" onClick={() => closePrompt(null)}>
              Cancel
            </button>
            <button className="btn-primary" onClick={() => closePrompt(value.trim() || null)}>
              OK
            </button>
          </>
        }
      >
        <form
          onSubmit={(e) => {
            e.preventDefault()
            closePrompt(value.trim() || null)
          }}
        >
          <input
            ref={inputRef}
            className="field"
            value={value}
            placeholder={prompt?.placeholder}
            onChange={(e) => setValue(e.target.value)}
            autoFocus
          />
        </form>
      </Sheet>

      <Sheet
        open={!!confirm}
        onClose={() => closeConfirm(false)}
        title={confirm?.title}
        footer={
          <>
            <button className="btn-ghost" onClick={() => closeConfirm(false)}>
              Cancel
            </button>
            <button className={confirm?.danger ? 'btn-danger' : 'btn-primary'} onClick={() => closeConfirm(true)}>
              {confirm?.danger ? 'Delete' : 'OK'}
            </button>
          </>
        }
      >
        <p className="text-sm text-muted">{confirm?.message ?? 'Are you sure?'}</p>
      </Sheet>

      <Sheet open={!!actions} onClose={closeActions} title={actions?.title}>
        <div className="-mx-2 -my-2 flex flex-col">
          {actions?.actions.map((a) => (
            <button
              key={a.label}
              className={cx('btn-ghost justify-start text-base', a.danger && 'text-danger')}
              onClick={() => {
                closeActions()
                a.onSelect()
              }}
            >
              {a.icon}
              {a.label}
            </button>
          ))}
        </div>
      </Sheet>
    </>
  )
}

export function useMediaQuery(q: string): boolean {
  const [match, setMatch] = useState(() => window.matchMedia(q).matches)
  useEffect(() => {
    const m = window.matchMedia(q)
    const on = () => setMatch(m.matches)
    m.addEventListener('change', on)
    on()
    return () => m.removeEventListener('change', on)
  }, [q])
  return match
}
