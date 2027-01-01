import { format } from 'sql-formatter'

// formatSQL returns null when the statement cannot be formatted.
export function formatSQL(command: string, language: 'mysql' | 'postgresql' | 'clickhouse') {
  const trimmed = command.trim()
  if (trimmed === '') {
    return null
  }
  try {
    return format(trimmed, { language, tabWidth: 2 })
  } catch {
    return null
  }
}
