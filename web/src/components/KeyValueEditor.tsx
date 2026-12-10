import { AlertTriangle, Plus, Trash2 } from 'lucide-react'
import type { KV } from '../types'
import { Checkbox } from './ui'

export const COMMON_HEADERS = [
  'Accept',
  'Accept-Encoding',
  'Accept-Language',
  'Authorization',
  'Cache-Control',
  'Connection',
  'Content-Type',
  'Cookie',
  'If-Match',
  'If-Modified-Since',
  'If-None-Match',
  'Origin',
  'Pragma',
  'Referer',
  'User-Agent',
  'X-API-Key',
  'X-Correlation-ID',
  'X-Forwarded-For',
  'X-Request-ID',
  'X-Requested-With',
]

export const COMMON_HEADER_VALUES = [
  'application/json',
  'application/xml',
  'application/x-www-form-urlencoded',
  'multipart/form-data',
  'text/plain',
  'text/html',
  '*/*',
  'gzip, deflate',
  'no-cache',
  'Bearer {{token}}',
]

/** Shared <datalist>s for header autocomplete (rendered once in App). */
export function HeaderDatalists() {
  return (
    <>
      <datalist id="dl-header-names">
        {COMMON_HEADERS.map((h) => (
          <option key={h} value={h} />
        ))}
      </datalist>
      <datalist id="dl-header-values">
        {COMMON_HEADER_VALUES.map((h) => (
          <option key={h} value={h} />
        ))}
      </datalist>
    </>
  )
}

export default function KeyValueEditor({
  items,
  onChange,
  keyPlaceholder = 'Key',
  valuePlaceholder = 'Value',
  keyList,
  valueList,
  addLabel = 'Add',
  rowNotice,
}: {
  items: KV[]
  onChange: (items: KV[]) => void
  keyPlaceholder?: string
  valuePlaceholder?: string
  keyList?: string
  valueList?: string
  addLabel?: string
  rowNotice?: (item: KV) => string | null
}) {
  const update = (i: number, patch: Partial<KV>) => onChange(items.map((it, j) => (j === i ? { ...it, ...patch } : it)))
  const remove = (i: number) => onChange(items.filter((_, j) => j !== i))
  const add = () => onChange([...items, { key: '', value: '', enabled: true }])

  return (
    <div className="flex flex-col gap-2">
      {items.map((it, i) => {
        const notice = rowNotice?.(it)
        return (
          <div key={i} className="flex items-start gap-1 rounded-lg border border-line/60 bg-panel/60 p-1 sm:border-0 sm:bg-transparent sm:p-0">
            <Checkbox checked={it.enabled} onChange={(v) => update(i, { enabled: v })} title="Enabled" />
            <div className="flex min-w-0 flex-1 flex-col gap-1">
              <div className="flex min-w-0 flex-col gap-1 sm:flex-row">
                <input
                  className="field-sm mono min-w-0 sm:w-2/5"
                  placeholder={keyPlaceholder}
                  value={it.key}
                  list={keyList}
                  autoCapitalize="off"
                  autoCorrect="off"
                  spellCheck={false}
                  onChange={(e) => update(i, { key: e.target.value })}
                />
                <input
                  className="field-sm mono min-w-0 flex-1"
                  placeholder={valuePlaceholder}
                  value={it.value}
                  list={valueList}
                  autoCapitalize="off"
                  autoCorrect="off"
                  spellCheck={false}
                  onChange={(e) => update(i, { value: e.target.value })}
                />
              </div>
              {notice && (
                <div className="inline-flex max-w-full items-center gap-1.5 self-start rounded-md border border-warn-border bg-warn-bg px-2 py-0.5 text-[11px] font-medium text-warn-fg">
                  <AlertTriangle size={12} className="shrink-0 text-warn" />
                  <span className="min-w-0 break-words">{notice}</span>
                </div>
              )}
            </div>
            <button className="btn-ghost shrink-0 text-muted hover:text-danger" onClick={() => remove(i)} aria-label="Remove">
              <Trash2 size={16} />
            </button>
          </div>
        )
      })}
      <button className="btn-outline self-start" onClick={add}>
        <Plus size={16} /> {addLabel}
      </button>
    </div>
  )
}
