import { format } from 'sql-formatter'

export function formatSQL(command: string, language: 'mysql' | 'postgresql' | 'clickhouse') {
  const trimmed = command.trim()
  if (trimmed === '') {
    return command
  }
  try {
    return format(trimmed, { language, tabWidth: 2 })
  } catch {
    return command
  }
}
