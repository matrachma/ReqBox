import { useEffect, useState } from 'react'
import { ArrowLeft, Check, Eye, EyeOff, KeyRound, Lock, Plus, Trash2, Variable as VarIcon } from 'lucide-react'
import { api } from '../api'
import { confirmAction, promptText, useApp } from '../store'
import type { Environment, Variable } from '../types'
import { Checkbox, cx, Empty } from './ui'

export function EnvSelector({ className }: { className?: string }) {
  const envs = useApp((s) => s.envs)
  const activeEnvId = useApp((s) => s.activeEnvId)
  const setActiveEnv = useApp((s) => s.setActiveEnv)
  return (
    <select
      aria-label="Active environment"
      className={cx('min-h-10 min-w-0 max-w-[34vw] sm:max-w-[180px] truncate rounded-lg border border-line bg-panel-2 px-2 py-2 text-sm outline-none', className)}
      value={activeEnvId ?? ''}
      onChange={(e) => setActiveEnv(e.target.value ? Number(e.target.value) : null)}
    >
      <option value="">No environment</option>
      {envs.map((e) => (
        <option key={e.id} value={e.id}>
          {e.name}
        </option>
      ))}
    </select>
  )
}

export default function EnvironmentsPanel() {
  const envs = useApp((s) => s.envs)
  const activeEnvId = useApp((s) => s.activeEnvId)
  const setActiveEnv = useApp((s) => s.setActiveEnv)
  const refreshEnvs = useApp((s) => s.refreshEnvs)
  const toast = useApp((s) => s.toast)
  const [editing, setEditing] = useState<number | null>(null)

  const create = async () => {
    const name = await promptText('New environment', '', 'Development')
    if (!name) return
    try {
      const e = await api.createEnvironment(name)
      await refreshEnvs()
      if (activeEnvId == null) await setActiveEnv(e.id)
      setEditing(e.id)
    } catch (err) {
      toast(String(err), 'error')
    }
  }

  const env = envs.find((e) => e.id === editing)
  if (env) return <EnvEditor env={env} onBack={() => setEditing(null)} />

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex items-center gap-2 border-b border-line p-2 pl-3">
        <span className="flex-1 text-sm text-muted">Use variables as {'{{name}}'} anywhere in a request.</span>
        <button className="btn-ghost" onClick={create} aria-label="New environment" title="New environment">
          <Plus size={20} />
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto">
        {envs.length === 0 ? (
          <Empty
            icon={<VarIcon size={36} />}
            title="No environments"
            hint="Create one to store base URLs, tokens and other variables. Extraction rules write into the active environment."
            action={
              <button className="btn-primary mt-2" onClick={create}>
                <Plus size={16} /> New environment
              </button>
            }
          />
        ) : (
          envs.map((e) => (
            <div key={e.id} className="flex items-center border-b border-line/40 pr-1">
              <button
                className="flex h-14 w-12 shrink-0 items-center justify-center"
                onClick={() => setActiveEnv(activeEnvId === e.id ? null : e.id)}
                aria-label={activeEnvId === e.id ? 'Deactivate' : 'Activate'}
              >
                <span
                  className={cx(
                    'flex h-5 w-5 items-center justify-center rounded-full border',
                    activeEnvId === e.id ? 'border-accent bg-accent text-on-accent' : 'border-control-border',
                  )}
                >
                  {activeEnvId === e.id && <Check size={12} strokeWidth={3} />}
                </span>
              </button>
              <button className="flex min-h-14 min-w-0 flex-1 flex-col justify-center text-left" onClick={() => setEditing(e.id)}>
                <span className="truncate text-sm font-medium">{e.name}</span>
                <span className="text-xs text-muted">
                  {e.variables.length} variable{e.variables.length === 1 ? '' : 's'}
                  {e.variables.some((v) => v.secret) && ' · has secrets'}
                </span>
              </button>
            </div>
          ))
        )}
      </div>
    </div>
  )
}

const blankVar = (): Variable => ({ key: '', value: '', secret: false, enabled: true })
const withBlank = (vs: Variable[]) => (vs.length ? vs : [blankVar()])

function EnvEditor({ env, onBack }: { env: Environment; onBack: () => void }) {
  const refreshEnvs = useApp((s) => s.refreshEnvs)
  const toast = useApp((s) => s.toast)
  const [name, setName] = useState(env.name)
  const [vars, setVars] = useState<Variable[]>(withBlank(env.variables))
  const [reveal, setReveal] = useState<Record<number, boolean>>({})
  const [dirty, setDirty] = useState(false)

  // Pick up changes made by extraction while the editor is open (if untouched).
  useEffect(() => {
    if (!dirty) {
      setName(env.name)
      setVars(withBlank(env.variables))
    }
  }, [env, dirty])

  const patch = (i: number, p: Partial<Variable>) => {
    setVars(vars.map((v, j) => (j === i ? { ...v, ...p } : v)))
    setDirty(true)
  }
  const save = async () => {
    try {
      await api.updateEnvironment(env.id, name, vars)
      await refreshEnvs()
      setDirty(false)
      toast('Environment saved', 'success')
    } catch (e) {
      toast(String(e), 'error')
    }
  }
  const remove = async () => {
    if (!(await confirmAction(`Delete environment “${env.name}”?`))) return
    await api.deleteEnvironment(env.id)
    await refreshEnvs()
    onBack()
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex items-center gap-1 border-b border-line p-1">
        <button className="btn-ghost" onClick={onBack} aria-label="Back">
          <ArrowLeft size={18} />
        </button>
        <input
          className="min-h-11 min-w-0 flex-1 rounded-md bg-transparent px-2 font-medium outline-none focus:bg-panel-2"
          value={name}
          onChange={(e) => {
            setName(e.target.value)
            setDirty(true)
          }}
        />
        <button className="btn-ghost text-danger" onClick={remove} aria-label="Delete environment">
          <Trash2 size={18} />
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto p-3">
        <div className="flex flex-col gap-2">
          {vars.map((v, i) => (
            <div key={i} className="flex items-start gap-1 rounded-lg border border-line/60 bg-panel/60 p-1">
              <Checkbox checked={v.enabled} onChange={(enabled) => patch(i, { enabled })} />
              <div className="flex min-w-0 flex-1 flex-col gap-1 sm:flex-row">
                <input
                  className="field-sm mono sm:w-2/5"
                  placeholder="name"
                  value={v.key}
                  autoCapitalize="off"
                  spellCheck={false}
                  onChange={(e) => patch(i, { key: e.target.value.replace(/[{}\s]/g, '') })}
                />
                <div className="flex flex-1 gap-1">
                  <input
                    className="field-sm mono flex-1"
                    placeholder="value"
                    type={v.secret && !reveal[i] ? 'password' : 'text'}
                    autoComplete="off"
                    autoCapitalize="off"
                    spellCheck={false}
                    value={v.value}
                    onChange={(e) => patch(i, { value: e.target.value })}
                  />
                  {v.secret && (
                    <button className="btn-ghost min-w-10 px-2" onClick={() => setReveal({ ...reveal, [i]: !reveal[i] })} aria-label="Reveal">
                      {reveal[i] ? <EyeOff size={16} /> : <Eye size={16} />}
                    </button>
                  )}
                </div>
              </div>
              <button
                className={cx('btn-ghost min-w-10 px-2', v.secret ? 'text-accent' : 'text-muted')}
                onClick={() => patch(i, { secret: !v.secret })}
                title={v.secret ? 'Secret (masked)' : 'Mark as secret'}
                aria-label="Toggle secret"
              >
                {v.secret ? <Lock size={16} /> : <KeyRound size={16} />}
              </button>
              <button
                className="btn-ghost min-w-10 px-2 text-muted hover:text-danger"
                onClick={() => {
                  setVars(vars.filter((_, j) => j !== i))
                  setDirty(true)
                }}
                aria-label="Remove variable"
              >
                <Trash2 size={16} />
              </button>
            </div>
          ))}
          <button
            className="btn-outline self-start"
            onClick={() => {
              setVars([...vars, blankVar()])
              setDirty(true)
            }}
          >
            <Plus size={16} /> Add variable
          </button>
        </div>
      </div>
      <div className="safe-bottom flex justify-end gap-2 border-t border-line p-2">
        <button className="btn-ghost" onClick={onBack}>
          Close
        </button>
        <button className="btn-primary" disabled={!dirty} onClick={save}>
          Save
        </button>
      </div>
    </div>
  )
}
