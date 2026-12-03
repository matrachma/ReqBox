import { Globe, Loader2, Send, Square } from 'lucide-react'
import { METHODS } from '../types'
import { methodColor } from '../lib/format'
import { describeRequestProxy, syncParamsFromUrl } from '../lib/spec'
import { useApp } from '../store'
import { cx } from './ui'

/** Method selector + URL input + Send. Sticky at the bottom on phones. */
export default function UrlBar({ compact }: { compact?: boolean }) {
  const spec = useApp((s) => s.draft.spec)
  const proxies = useApp((s) => s.proxies)
  const proxiesLoaded = useApp((s) => s.proxiesLoaded)
  const defaultProxyId = useApp((s) => s.defaultProxyId)
  const updateSpec = useApp((s) => s.updateSpec)
  const send = useApp((s) => s.send)
  const cancel = useApp((s) => s.cancel)
  const sending = useApp((s) => s.sending)
  const proxyInfo = describeRequestProxy(spec.options.proxy, proxies, defaultProxyId, proxiesLoaded)

  return (
    <div className="flex flex-col">
      {proxyInfo.kind !== 'inherit' && (
        <div className={cx('flex items-center gap-1.5', compact ? 'px-2 pt-1.5' : 'px-3 pt-2')}>
          <span
            className={cx(
              'inline-flex max-w-full items-center gap-1 truncate rounded-full border px-2 py-0.5 text-[11px] font-medium',
              proxyInfo.kind === 'missing'
                ? 'border-err-border bg-err-bg text-err-title'
                : proxyInfo.kind === 'proxy'
                  ? 'border-accent/40 bg-accent/10 text-accent'
                  : 'border-line bg-panel-2 text-muted',
            )}
          >
            <Globe size={11} className="shrink-0" />
            <span className="truncate">{proxyInfo.kind === 'proxy' ? `Proxy: ${proxyInfo.label}` : proxyInfo.label}</span>
          </span>
        </div>
      )}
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
    </div>
  )
}
