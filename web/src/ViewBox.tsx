import { useMemo, useState } from 'react'
import { showHidden } from './resources/hidden.ts'
import type { View } from './resources/views.tsx'

const noConfig: Record<string, string> = {}

// ViewBox shows one text with a tab for each view that can display it.
// With rememberAs, the chosen view is kept in this browser under that name.
export function ViewBox({
  label,
  className,
  text,
  config = noConfig,
  views,
  rememberAs,
}: {
  label: string
  className: string
  text: string
  config?: Record<string, string>
  views: View[]
  rememberAs?: string
}) {
  const [chosen, setChosen] = useState(() => (rememberAs ? savedView(rememberAs) : ''))
  const offered = useMemo(
    () => views.map((view) => ({ ...view, content: view.render(text, config) })).filter((view) => view.content != null),
    [views, text, config],
  )
  const current = offered.find((view) => view.id === chosen) ?? offered[0]
  if (!current) {
    return <pre className={className}>{showHidden(text)}</pre>
  }

  function choose(id: string) {
    setChosen(id)
    if (rememberAs) {
      saveView(rememberAs, id)
    }
  }

  return (
    <div className="view-box">
      {offered.length > 1 ? (
        <div className="view-tabs" role="group" aria-label={`${label} view`}>
          {offered.map((view) => (
            <button key={view.id} type="button" aria-pressed={view === current} onClick={() => choose(view.id)}>
              {view.label}
            </button>
          ))}
        </div>
      ) : null}
      {typeof current.content === 'string' ? (
        <pre className={className}>{showHidden(current.content)}</pre>
      ) : (
        <div className={className}>{current.content}</div>
      )}
    </div>
  )
}

function savedView(name: string) {
  try {
    return localStorage.getItem(`view:${name}`) ?? ''
  } catch {
    return ''
  }
}

function saveView(name: string, id: string) {
  try {
    localStorage.setItem(`view:${name}`, id)
  } catch {
    // The choice still applies to this box.
  }
}
