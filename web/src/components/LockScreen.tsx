import { useState } from 'react'
import { Delete, Loader2, Lock } from 'lucide-react'
import { api } from '../api'
import { useApp } from '../store'
import { cx } from './ui'

export default function LockScreen() {
  const [pin, setPin] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (value = pin) => {
    if (!value) return
    setBusy(true)
    setErr('')
    try {
      await api.login(value)
      useApp.setState({ locked: false })
      await useApp.getState().loadAll()
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e))
      setPin('')
    } finally {
      setBusy(false)
    }
  }

  const press = (d: string) => setPin((p) => (p + d).slice(0, 32))
  const keys = ['1', '2', '3', '4', '5', '6', '7', '8', '9']

  return (
    <div className="flex min-h-full flex-col items-center justify-center gap-6 p-6">
      <div className="flex flex-col items-center gap-2">
        <div className="flex h-14 w-14 items-center justify-center rounded-2xl bg-accent/15 text-accent">
          <Lock size={26} />
        </div>
        <h1 className="text-lg font-semibold">ReqBox is locked</h1>
        <p className="text-sm text-muted">Enter the PIN set via REQBOX_PIN</p>
      </div>
      <form
        className="w-full max-w-xs"
        onSubmit={(e) => {
          e.preventDefault()
          void submit()
        }}
      >
        <input
          className="field mono text-center text-2xl tracking-[0.4em]"
          type="password"
          inputMode="numeric"
          autoComplete="current-password"
          aria-label="PIN"
          value={pin}
          autoFocus
          onChange={(e) => setPin(e.target.value)}
        />
      </form>
      {err && <p className="text-sm text-red-400">{err}</p>}
      <div className="grid w-full max-w-xs grid-cols-3 gap-3">
        {keys.map((k) => (
          <button key={k} className="btn-outline h-14 text-xl" onClick={() => press(k)}>
            {k}
          </button>
        ))}
        <button className="btn-ghost h-14" onClick={() => setPin((p) => p.slice(0, -1))} aria-label="Delete digit">
          <Delete size={22} />
        </button>
        <button className="btn-outline h-14 text-xl" onClick={() => press('0')}>
          0
        </button>
        <button className={cx('btn-primary h-14')} disabled={busy || !pin} onClick={() => submit()}>
          {busy ? <Loader2 className="animate-spin" size={20} /> : 'Unlock'}
        </button>
      </div>
    </div>
  )
}
