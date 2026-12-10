// A practical JSONPath subset, mirroring internal/jsonpath on the server:
// $  .name  ['name']  [0] [-1]  [1:3] [::2]  *  ..name  ['a','b'] [0,2]
// [?(@.price < 10 && @.tag == 'x')]  [?(@.isbn)]  [?(!@.isbn)]

type Json = unknown
type Selector =
  | { t: 'name'; name: string }
  | { t: 'wild' }
  | { t: 'index'; i: number }
  | { t: 'slice'; start?: number; end?: number; step?: number }
  | { t: 'filter'; expr: OrExpr }
interface Segment {
  recursive: boolean
  sels: Selector[]
}
type Operand = { path: Segment[]; absolute: boolean } | { literal: Json }
interface Comparison {
  left: Operand
  op: string
  right?: Operand
  not: boolean
}
type OrExpr = Comparison[][]

export class JsonPathError extends Error {}

const isObj = (v: Json): v is Record<string, Json> => typeof v === 'object' && v !== null && !Array.isArray(v)

class Parser {
  src: string
  pos = 0
  constructor(src: string) {
    this.src = src
  }
  err(msg: string): never {
    throw new JsonPathError(`${msg} at position ${this.pos}`)
  }
  peek() {
    return this.src[this.pos] ?? ''
  }
  skip() {
    while (/\s/.test(this.peek())) this.pos++
  }
  segments(): Segment[] {
    const segs: Segment[] = []
    while (this.pos < this.src.length) {
      if (this.src.startsWith('..', this.pos)) {
        this.pos += 2
        if (this.peek() === '[') segs.push({ recursive: true, sels: this.bracket() })
        else if (this.peek() === '*') {
          this.pos++
          segs.push({ recursive: true, sels: [{ t: 'wild' }] })
        } else {
          const n = this.name()
          if (!n) this.err("expected name after '..'")
          segs.push({ recursive: true, sels: [{ t: 'name', name: n }] })
        }
      } else if (this.peek() === '.') {
        this.pos++
        if (this.peek() === '*') {
          this.pos++
          segs.push({ recursive: false, sels: [{ t: 'wild' }] })
          continue
        }
        const n = this.name()
        if (!n) this.err("expected name after '.'")
        segs.push({ recursive: false, sels: [{ t: 'name', name: n }] })
      } else if (this.peek() === '[') {
        segs.push({ recursive: false, sels: this.bracket() })
      } else this.err(`unexpected character '${this.peek()}'`)
    }
    return segs
  }
  name(): string {
    const start = this.pos
    while (this.pos < this.src.length && !'.[ )=!<>&|,]'.includes(this.src[this.pos])) this.pos++
    return this.src.slice(start, this.pos)
  }
  quoted(): string {
    const q = this.src[this.pos++]
    let out = ''
    while (this.pos < this.src.length) {
      const c = this.src[this.pos]
      if (c === '\\' && this.pos + 1 < this.src.length) {
        const e = this.src[this.pos + 1]
        out += e === 'n' ? '\n' : e === 't' ? '\t' : e
        this.pos += 2
        continue
      }
      if (c === q) {
        this.pos++
        return out
      }
      out += c
      this.pos++
    }
    this.err('unterminated string')
  }
  int(): number | undefined {
    const m = /^[+-]?\d+/.exec(this.src.slice(this.pos))
    if (!m) return undefined
    this.pos += m[0].length
    return parseInt(m[0], 10)
  }
  bracket(): Selector[] {
    this.pos++
    this.skip()
    if (this.peek() === '?') {
      this.pos++
      this.skip()
      const end = findClose(this.src, this.pos)
      if (end < 0) this.err('unterminated filter')
      const body = this.src.slice(this.pos, end).trim()
      this.pos = end + 1
      return [{ t: 'filter', expr: parseFilter(body) }]
    }
    const sels: Selector[] = []
    for (;;) {
      this.skip()
      const c = this.peek()
      if (c === '') this.err("unterminated '['")
      if (c === '*') {
        this.pos++
        sels.push({ t: 'wild' })
      } else if (c === "'" || c === '"') sels.push({ t: 'name', name: this.quoted() })
      else {
        const first = this.int()
        this.skip()
        if (this.peek() !== ':') {
          if (first === undefined) this.err('expected index, slice, * or quoted name')
          sels.push({ t: 'index', i: first })
        } else {
          this.pos++
          this.skip()
          const end = this.int()
          this.skip()
          let step: number | undefined
          if (this.peek() === ':') {
            this.pos++
            this.skip()
            step = this.int()
          }
          sels.push({ t: 'slice', start: first, end, step })
        }
      }
      this.skip()
      if (this.peek() === ',') this.pos++
      else if (this.peek() === ']') {
        this.pos++
        return sels
      } else this.err("expected ',' or ']'")
    }
  }
}

function skipQuoted(s: string, i: number): number {
  const q = s[i]
  for (i++; i < s.length && s[i] !== q; i++) if (s[i] === '\\') i++
  return i
}

function findClose(s: string, from: number): number {
  let depth = 0
  for (let i = from; i < s.length; i++) {
    const c = s[i]
    if (c === "'" || c === '"') i = skipQuoted(s, i)
    else if (c === '(' || c === '[') depth++
    else if (c === ')') depth--
    else if (c === ']') {
      if (depth === 0) return i
      depth--
    }
  }
  return -1
}

function splitTop(s: string, sep: string): string[] {
  const parts: string[] = []
  let depth = 0
  let last = 0
  for (let i = 0; i < s.length; i++) {
    const c = s[i]
    if (c === "'" || c === '"') i = skipQuoted(s, i)
    else if (c === '(' || c === '[') depth++
    else if (c === ')' || c === ']') depth--
    else if (depth === 0 && s.startsWith(sep, i)) {
      parts.push(s.slice(last, i))
      i += sep.length - 1
      last = i + 1
    }
  }
  parts.push(s.slice(last))
  return parts
}

function stripParens(s: string): string {
  s = s.trim()
  while (s.length >= 2 && s[0] === '(' && s[s.length - 1] === ')') {
    let depth = 0
    let wraps = true
    for (let i = 0; i < s.length; i++) {
      if (s[i] === '(') depth++
      else if (s[i] === ')') {
        depth--
        if (depth === 0 && i !== s.length - 1) {
          wraps = false
          break
        }
      }
    }
    if (!wraps) break
    s = s.slice(1, -1).trim()
  }
  return s
}

const OPS = ['==', '!=', '<=', '>=', '<', '>']

function parseFilter(src: string): OrExpr {
  src = stripParens(src)
  if (!src) throw new JsonPathError('empty filter')
  return splitTop(src, '||').map((o) => splitTop(o, '&&').map((a) => parseComparison(stripParens(a))))
}

function parseComparison(s: string): Comparison {
  let not = false
  if (s.startsWith('!') && !s.startsWith('!=')) {
    not = true
    s = s.slice(1).trim()
  }
  for (let i = 0; i < s.length; i++) {
    if (s[i] === "'" || s[i] === '"') {
      i = skipQuoted(s, i)
      continue
    }
    const op = OPS.find((o) => s.startsWith(o, i))
    if (op) {
      if (not) throw new JsonPathError("'!' only applies to existence tests")
      return { left: parseOperand(s.slice(0, i)), op, right: parseOperand(s.slice(i + op.length)), not }
    }
  }
  return { left: parseOperand(s), op: '', not }
}

function parseOperand(s: string): Operand {
  s = s.trim()
  if (!s) throw new JsonPathError('missing operand in filter')
  if (s[0] === '@' || s[0] === '$') {
    const p = new Parser(s)
    p.pos = 1
    return { path: p.segments(), absolute: s[0] === '$' }
  }
  if (s[0] === "'" || s[0] === '"') return { literal: new Parser(s).quoted() }
  if (s === 'true') return { literal: true }
  if (s === 'false') return { literal: false }
  if (s === 'null') return { literal: null }
  const n = Number(s)
  if (!Number.isNaN(n)) return { literal: n }
  throw new JsonPathError(`invalid operand ${s}`)
}

// --- evaluation ---

function descendants(n: Json, out: Json[]) {
  out.push(n)
  if (Array.isArray(n)) n.forEach((c) => descendants(c, out))
  else if (isObj(n)) Object.values(n).forEach((c) => descendants(c, out))
}

function applySel(root: Json, sel: Selector, node: Json, out: Json[]) {
  switch (sel.t) {
    case 'name':
      if (isObj(node) && Object.prototype.hasOwnProperty.call(node, sel.name)) out.push(node[sel.name])
      break
    case 'wild':
      if (Array.isArray(node)) out.push(...node)
      else if (isObj(node)) out.push(...Object.values(node))
      break
    case 'index':
      if (Array.isArray(node)) {
        const i = sel.i < 0 ? sel.i + node.length : sel.i
        if (i >= 0 && i < node.length) out.push(node[i])
      }
      break
    case 'slice': {
      if (!Array.isArray(node)) break
      const n = node.length
      const step = sel.step ?? 1
      if (step === 0) break
      const norm = (v: number | undefined, d: number) => (v === undefined ? d : v < 0 ? v + n : v)
      if (step > 0) {
        for (let i = Math.max(norm(sel.start, 0), 0); i < Math.min(norm(sel.end, n), n); i += step) out.push(node[i])
      } else {
        for (let i = Math.min(norm(sel.start, n - 1), n - 1); i > Math.max(norm(sel.end, -n - 1), -1); i += step)
          out.push(node[i])
      }
      break
    }
    case 'filter': {
      const items = Array.isArray(node) ? node : isObj(node) ? Object.values(node) : []
      for (const c of items) if (sel.expr.some((and) => and.every((cmp) => evalCmp(root, cmp, c)))) out.push(c)
      break
    }
  }
}

function evalSegments(root: Json, start: Json, segs: Segment[]): Json[] {
  let nodes: Json[] = [start]
  for (const seg of segs) {
    if (seg.recursive) {
      const all: Json[] = []
      nodes.forEach((n) => descendants(n, all))
      nodes = all
    }
    const next: Json[] = []
    for (const n of nodes) for (const s of seg.sels) applySel(root, s, n, next)
    nodes = next
    if (!nodes.length) break
  }
  return nodes
}

function operandValue(root: Json, o: Operand, cur: Json): { ok: boolean; v: Json } {
  if ('literal' in o) return { ok: true, v: o.literal }
  const r = evalSegments(root, o.absolute ? root : cur, o.path)
  return r.length ? { ok: true, v: r[0] } : { ok: false, v: undefined }
}

function evalCmp(root: Json, c: Comparison, cur: Json): boolean {
  const l = operandValue(root, c.left, cur)
  if (!c.op) {
    const res = 'literal' in c.left ? !!l.v : l.ok
    return res !== c.not
  }
  const r = operandValue(root, c.right!, cur)
  if (!l.ok || !r.ok) return c.op === '!=' && l.ok !== r.ok
  const a = l.v
  const b = r.v
  const sameKind = typeof a === typeof b && (typeof a !== 'object' || (a === null && b === null))
  switch (c.op) {
    case '==':
      return sameKind && a === b
    case '!=':
      return !sameKind || a !== b
  }
  const ordered = (typeof a === 'number' && typeof b === 'number') || (typeof a === 'string' && typeof b === 'string')
  if (!ordered) return false
  const x = a as number | string
  const y = b as number | string
  switch (c.op) {
    case '<':
      return x < y
    case '<=':
      return x <= y
    case '>':
      return x > y
    case '>=':
      return x >= y
  }
  return false
}

export function compile(expr: string): Segment[] {
  let src = expr.trim()
  if (!src) throw new JsonPathError('empty expression')
  let pos = 0
  if (src[0] === '$') pos = 1
  else if (src[0] !== '.' && src[0] !== '[') {
    src = '$.' + src
    pos = 1
  }
  const p = new Parser(src)
  p.pos = pos
  return p.segments()
}

export function query(doc: Json, expr: string): Json[] {
  return evalSegments(doc, doc, compile(expr))
}

const IDENT = /^[A-Za-z_$][\w$-]*$/

/** Build a JSONPath expression from a key/index chain. Keep in step with FormatMember in internal/jsonpath/jsonpath.go. */
export function pathFromKeys(keys: (string | number)[]): string {
  return (
    '$' +
    keys
      .map((k) =>
        typeof k === 'number'
          ? `[${k}]`
          : IDENT.test(k)
            ? `.${k}`
            : `['${k.replace(/\\/g, '\\\\').replace(/'/g, "\\'").replace(/\n/g, '\\n').replace(/\r/g, '\\r').replace(/\t/g, '\\t')}']`,
      )
      .join('')
  )
}
