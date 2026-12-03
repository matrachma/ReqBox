import { Loader2, Route, Send, Square } from 'lucide-react'
import { METHODS } from '../types'
import { methodColor } from '../lib/format'
import { syncParamsFromUrl } from '../lib/spec'
import { proxyBadge } from '../lib/proxy'
import { useApp } from '../store'
import { cx } from './ui'

/** Method selector + URL input + Send. Sticky at the bottom on phones. */
export default function UrlBar({ compact }: { compact?: boolean }) {
  const spec = useApp((s) => s.draft.spec)
  const updateSpec = useApp((s) => s.updateSpec)
  const send = useApp((s) => s.send)
  const cancel = useApp((s) => s.cancel)
  const sending = useApp((s) => s.sending)
  const proxies = useApp((s) => s.proxies)
  // A non-inherit route is never hidden in the Settings sub-tab.
  const badge = proxyBadge(spec.options.proxy, proxies)

  return (
    <form
      className={cx('flex items-stretch gap-1.5', compact ? 'p-2' : 'p-3')}
      onSubmit={(e) => {
        e.preventDefault()
        void send()
      }}
    >
      <select
        aria-label="HTTP method"
        value={spec.method}
        onChange={(e) => updateSpec((s) => ({ ...s, method: e.target.value }))}
        className={cx(
          'mono min-h-11 shrink-0 rounded-lg border border-line bg-panel-2 px-2 text-sm font-bold outline-none focus:border-accent/70',
          methodColor(spec.method),
        )}
      >
        {METHODS.map((m) => (
          <option key={m} value={m} className="text-fg">
            {m}
          </option>
        ))}
      </select>
      <input
        aria-label="Request URL"
        className="field mono min-w-0 flex-1 text-[15px]"
        placeholder="https://api.example.com/users"
        value={spec.url}
        inputMode="url"
        autoCapitalize="off"
        autoCorrect="off"
        spellCheck={false}
        enterKeyHint="go"
        onChange={(e) => {
          const url = e.target.value
          updateSpec((s) => ({ ...s, url, params: syncParamsFromUrl(url, s.params) }))
        }}
      />
      {badge && (
        <span
          className={cx(
            'flex max-w-28 shrink-0 items-center gap-1 self-center rounded-full border px-2 py-1 text-xs',
            badge.missing ? 'border-danger/50 text-danger' : 'border-accent/50 text-accent',
          )}
          title={badge.missing ? 'Pinned proxy no longer exists: pick another in Settings' : `Proxy: ${badge.text} (set in the request Settings tab)`}
          aria-label={`Proxy: ${badge.text}`}
        >
          <Route size={13} className="shrink-0" />
          <span className={cx('truncate', compact && 'max-sm:hidden')}>{badge.text}</span>
        </span>
      )}
      {sending ? (
        <button type="button" className="btn-outline shrink-0 px-3" onClick={cancel} aria-label="Cancel request">
          <Loader2 size={18} className="animate-spin" />
          <Square size={12} className="hidden sm:block" />
        </button>
      ) : (
        <button type="submit" className="btn-primary shrink-0 px-4" aria-label="Send request">
          <Send size={18} />
          <span className="hidden sm:inline">Send</span>
        </button>
      )}
    </form>
  )
}
