import { lazy, Suspense, type ComponentProps } from 'react'
import type CodeEditorType from './CodeEditor'

const CodeEditor = lazy(() => import('./CodeEditor'))

/** CodeMirror loaded on demand so the first paint stays small on phones. */
export default function Code(props: ComponentProps<typeof CodeEditorType>) {
  return (
    <Suspense fallback={<pre className={`${props.className ?? ''} mono overflow-auto bg-panel-2 p-2 text-[13px] whitespace-pre-wrap`}>{props.value}</pre>}>
      <CodeEditor {...props} />
    </Suspense>
  )
}
