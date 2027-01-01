import { arrayItems, compactJSON, objectFields } from './json.ts'

// Rows and values stay as JSON text, so numbers are shown as written.
export type ResultSet = { columns: string[]; rows: string[] }

// resultSets reads what the SQL plugins return: {"columns", "rows"}, or
// {"results"} with one of those for each result set.
export function resultSets(text: string): ResultSet[] | null {
  const results = field(text, 'results')
  const sets = results === undefined ? [text] : arrayItems(results)
  if (!sets) {
    return null
  }
  const out: ResultSet[] = []
  for (const set of sets) {
    const columns = JSON.parse(field(set, 'columns') ?? 'null') as unknown
    const rows = arrayItems(field(set, 'rows') ?? 'null')
    if (!Array.isArray(columns) || !columns.every((name) => typeof name === 'string') || !rows) {
      return null
    }
    out.push({ columns, rows })
  }
  return out
}

function field(text: string, name: string) {
  return objectFields(text)?.find(([key]) => key === name)?.[1]
}

// cellText is null only for SQL NULL. Strings lose their quotes.
export function cellText(value: string) {
  if (value === 'null') {
    return null
  }
  return value.startsWith('"') ? (JSON.parse(value) as string) : compactJSON(value)
}

// csvText writes the rows as CSV, with a blank line between result sets. NULL
// is an empty field and an empty string is "", as in PostgreSQL. It returns
// null when no result set has columns.
export function csvText(text: string) {
  const sets = resultSets(text)?.filter((set) => set.columns.length > 0)
  if (!sets?.length) {
    return null
  }
  return sets
    .map(({ columns, rows }) =>
      [columns, ...rows.map((row) => (arrayItems(row) ?? []).map(cellText))]
        .map((row) => row.map(csvField).join(','))
        .join('\n'),
    )
    .join('\n\n')
}

function csvField(value: string | null) {
  if (value === null) {
    return ''
  }
  return value === '' || /[",\r\n]/.test(value) ? `"${value.replaceAll('"', '""')}"` : value
}
