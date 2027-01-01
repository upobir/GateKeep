import type { ReactNode } from 'react'
import { indentJSON } from './json.ts'
import { SQLTables } from './SQLTable.tsx'
import { csvText, resultSets } from './sqlResult.ts'
import { formatSQL } from './text.ts'

// View is one way to show a command or a result. render returns null when it
// cannot show this text faithfully, and the view is then not offered.
export type View = {
  id: string
  label: string
  render: (text: string, config: Record<string, string>) => ReactNode
}

// The command as the agent sent it. JSON is indented, other text is untouched.
export const rawJSON: View = { id: 'raw', label: 'Raw', render: indentJSON }
export const rawText: View = { id: 'raw', label: 'Raw', render: (text) => text }

// SQL is sent as one JSON string, so Raw shows it quoted and escaped.
const rawString: View = { id: 'raw', label: 'Raw', render: (text) => JSON.stringify(text) }

export const jsonResult: View = { id: 'json', label: 'JSON', render: indentJSON }

// plainText shows a result that is one string, without quotes and escapes.
export const plainText: View = {
  id: 'text',
  label: 'Plain text',
  render(text) {
    try {
      const value: unknown = JSON.parse(text)
      return typeof value === 'string' ? value : null
    } catch {
      return null
    }
  },
}

export function sqlCommandViews(language: 'mysql' | 'postgresql' | 'clickhouse'): View[] {
  return [{ id: 'sql', label: 'Formatted', render: (text) => formatSQL(text, language) }, rawString]
}

export const sqlResultViews: View[] = [
  {
    id: 'table',
    label: 'Table',
    render(text) {
      const sets = resultSets(text)
      return sets ? <SQLTables sets={sets} /> : null
    },
  },
  jsonResult,
  { id: 'csv', label: 'CSV', render: csvText },
]
