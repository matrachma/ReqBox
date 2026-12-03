import { memo, useState } from 'react'
import { ChevronRight } from 'lucide-react'
import { cx } from './ui'

type Key = string | number
const PAGE = 100

function isContainer(v: unknown): v is Record<string, unknown> | unknown[] {
  return typeof v === 'object' && v !== null
}

/** Prune a JSON value to the parts whose keys or primitive values match q. */
export function filterJson(v: unknown, q: string): unknown {
  const needle = q.toLowerCase()
  const walk = (x: unknown): { keep: boolean; val: unknown } => {
    if (Array.isArray(x)) {
      const out: unknown[] = []
      for (const c of x) {
        const r = walk(c)
        if (r.keep) out.push(r.val)
      }
      return { keep: out.length > 0, val: out }
    }
    if (isContainer(x)) {
      const out: Record<string, unknown> = {}
      let keep = false
      for (const [k, c] of Object.entries(x)) {
        if (k.toLowerCase().includes(needle)) {
          out[k] = c
          keep = true
          continue
        }
        const r = walk(c)
        if (r.keep) {
          out[k] = r.val
          keep = true
        }
      }
      return { keep, val: out }
    }
    return { keep: String(x).toLowerCase().includes(needle), val: x }
  }
  const r = walk(v)
  return r.keep ? r.val : undefined
}

function Primitive({ v }: { v: unknown }) {
  if (v === null) return <span className="text-zinc-500">null</span>
  switch (typeof v) {
    case 'string':
      return <span className="break-all text-emerald-300">"{v}"</span>
    case 'number':
      return <span className="text-sky-300">{String(v)}</span>
    case 'boolean':
      return <span className="text-violet-300">{String(v)}</span>
  }
  return <span>{String(v)}</span>
}

const Node = memo(function Node({
  name,
  value,
  path,
  depth,
  expandAll,
  selected,
  onSelect,
}: {
  name: Key | null
  value: unknown
  path: Key[]
  depth: number
  expandAll: boolean
  selected: string
  onSelect: (path: Key[]) => void
}) {
  const [open, setOpen] = useState(expandAll || depth < 2)
  const [limit, setLimit] = useState(PAGE)
  const container = isContainer(value)
  const isArr = Array.isArray(value)
  const entries: [Key, unknown][] = container
    ? isArr
      ? (value as unknown[]).map((v, i) => [i, v])
      : Object.entries(value as Record<string, unknown>)
    : []
  const pathKey = JSON.stringify(path)
  const label =
    name === null ? null : (
      <button
        className={cx(
          'mono shrink-0 rounded px-0.5 text-left',
          typeof name === 'number' ? 'text-zinc-500' : 'text-orange-300',
          selected === pathKey && 'bg-accent/25',
        )}
        onClick={(e) => {
          e.stopPropagation()
          onSelect(path)
        }}
      >
        {typeof name === 'number' ? name : `"${name}"`}
        <span className="text-zinc-500">:</span>
      </button>
    )

  if (!container) {
    return (
      <div className="flex min-h-7 items-start gap-1.5 py-0.5" style={{ paddingLeft: depth * 14 + 18 }}>
        {label}
        <span className="mono min-w-0">
          <Primitive v={value} />
        </span>
      </div>
    )
  }
  return (
    <div>
      <div
        className="flex min-h-7 cursor-pointer items-center gap-1 py-0.5 hover:bg-white/[0.03]"
        style={{ paddingLeft: depth * 14 }}
        onClick={() => setOpen(!open)}
      >
        <ChevronRight size={14} className={cx('shrink-0 text-zinc-500 transition-transform', open && 'rotate-90')} />
        {label}
        <span className="mono text-zinc-500">
          {isArr ? '[' : '{'}
          {!open && (
            <>
              <span className="px-1 text-xs">{entries.length} {isArr ? 'items' : 'keys'}</span>
              {isArr ? ']' : '}'}
            </>
          )}
        </span>
      </div>
      {open && (
        <>
          {entries.slice(0, limit).map(([k, v]) => (
            <Node
              key={String(k)}
              name={k}
              value={v}
              path={[...path, k]}
              depth={depth + 1}
              expandAll={expandAll}
              selected={selected}
              onSelect={onSelect}
            />
          ))}
          {entries.length > limit && (
            <button className="btn-ghost min-h-8 text-xs text-accent" style={{ marginLeft: (depth + 1) * 14 + 18 }} onClick={() => setLimit(limit + PAGE * 5)}>
              Show more ({entries.length - limit} remaining)
            </button>
          )}
          <div className="mono text-zinc-500" style={{ paddingLeft: depth * 14 + 18 }}>
            {isArr ? ']' : '}'}
          </div>
        </>
      )}
    </div>
  )
})

export default function JsonTree({
  data,
  expandAll = false,
  selected,
  onSelect,
}: {
  data: unknown
  expandAll?: boolean
  selected: Key[] | null
  onSelect: (path: Key[]) => void
}) {
  return (
    <div className="text-[13px] leading-5">
      <Node name={null} value={data} path={[]} depth={0} expandAll={expandAll} selected={selected ? JSON.stringify(selected) : ''} onSelect={onSelect} />
    </div>
  )
}
