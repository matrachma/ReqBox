import { useEffect, useRef } from 'react'
import { EditorView, basicSetup } from 'codemirror'
import { Compartment, EditorState, type Extension } from '@codemirror/state'
import { Decoration, MatchDecorator, ViewPlugin, type DecorationSet, type ViewUpdate, keymap } from '@codemirror/view'
import { indentWithTab } from '@codemirror/commands'
import { json } from '@codemirror/lang-json'
import { xml } from '@codemirror/lang-xml'
import { html } from '@codemirror/lang-html'
import { oneDark } from '@codemirror/theme-one-dark'
import { currentTheme, onThemeChange, type Theme } from '../lib/theme'

export type EditorLanguage = 'json' | 'xml' | 'html' | 'text'

const varMatcher = new MatchDecorator({
  regexp: /\{\{[^{}]+\}\}/g,
  decoration: Decoration.mark({ class: 'cm-var' }),
})

// Highlights {{variables}} in any language.
const varHighlighter = ViewPlugin.fromClass(
  class {
    decorations: DecorationSet
    constructor(view: EditorView) {
      this.decorations = varMatcher.createDeco(view)
    }
    update(u: ViewUpdate) {
      this.decorations = varMatcher.updateDeco(u, this.decorations)
    }
  },
  { decorations: (v) => v.decorations },
)

function langExt(lang: EditorLanguage): Extension {
  switch (lang) {
    case 'json':
      return json()
    case 'xml':
      return xml()
    case 'html':
      return html()
  }
  return []
}

// Colours come from the CSS theme variables, so this works in both themes.
const theme = EditorView.theme({
  '&': { backgroundColor: 'var(--color-panel-2)', color: 'var(--color-fg)' },
  '.cm-gutters': { backgroundColor: 'var(--color-panel-2)', color: 'var(--color-faint)', borderRight: '1px solid var(--color-line)' },
  '.cm-content': { padding: '8px 0', caretColor: 'var(--color-accent)' },
  '.cm-cursor, .cm-dropCursor': { borderLeftColor: 'var(--color-accent)' },
  '.cm-activeLine, .cm-activeLineGutter': { backgroundColor: 'color-mix(in srgb, var(--color-tint) 4%, transparent)' },
  '&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground, ::selection': {
    backgroundColor: 'color-mix(in srgb, var(--color-accent) 25%, transparent)',
  },
})

// oneDark in dark mode. In light mode, basicSetup's built-in fallback
// highlight style applies.
function themeExt(t: Theme): Extension {
  return t === 'dark' ? oneDark : []
}

export default function CodeEditor({
  value,
  onChange,
  language = 'text',
  readOnly = false,
  wrap = true,
  className,
  placeholder,
}: {
  value: string
  onChange?: (v: string) => void
  language?: EditorLanguage
  readOnly?: boolean
  wrap?: boolean
  className?: string
  placeholder?: string
}) {
  const host = useRef<HTMLDivElement>(null)
  const view = useRef<EditorView | null>(null)
  const onChangeRef = useRef(onChange)
  onChangeRef.current = onChange
  const langComp = useRef(new Compartment())
  const wrapComp = useRef(new Compartment())
  const roComp = useRef(new Compartment())
  const themeComp = useRef(new Compartment())

  useEffect(() => {
    const v = new EditorView({
      parent: host.current!,
      state: EditorState.create({
        doc: value,
        extensions: [
          basicSetup,
          keymap.of([indentWithTab]),
          themeComp.current.of(themeExt(currentTheme())),
          theme,
          varHighlighter,
          langComp.current.of(langExt(language)),
          wrapComp.current.of(wrap ? EditorView.lineWrapping : []),
          roComp.current.of([EditorState.readOnly.of(readOnly), EditorView.editable.of(!readOnly)]),
          EditorView.contentAttributes.of({ 'aria-label': placeholder ?? 'code editor', autocapitalize: 'off', autocorrect: 'off', spellcheck: 'false' }),
          EditorView.updateListener.of((u) => {
            if (u.docChanged) onChangeRef.current?.(u.state.doc.toString())
          }),
        ],
      }),
    })
    view.current = v
    const off = onThemeChange((t) => v.dispatch({ effects: themeComp.current.reconfigure(themeExt(t)) }))
    return () => {
      off()
      v.destroy()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useEffect(() => {
    const v = view.current
    if (v && v.state.doc.toString() !== value) {
      v.dispatch({ changes: { from: 0, to: v.state.doc.length, insert: value } })
    }
  }, [value])

  useEffect(() => {
    view.current?.dispatch({ effects: langComp.current.reconfigure(langExt(language)) })
  }, [language])
  useEffect(() => {
    view.current?.dispatch({ effects: wrapComp.current.reconfigure(wrap ? EditorView.lineWrapping : []) })
  }, [wrap])
  useEffect(() => {
    view.current?.dispatch({
      effects: roComp.current.reconfigure([EditorState.readOnly.of(readOnly), EditorView.editable.of(!readOnly)]),
    })
  }, [readOnly])

  return <div ref={host} className={className} />
}
