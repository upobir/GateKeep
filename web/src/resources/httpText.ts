import { indentJSON, objectFields } from './json.ts'

const requestFields = ['method', 'path', 'params', 'headers', 'body']

type Request = {
  method?: unknown
  path?: unknown
  params?: unknown
  headers?: unknown
  body?: unknown
}

function isStringMap(value: unknown) {
  return value == null || (typeof value === 'object' && !Array.isArray(value) && Object.values(value).every((item) => typeof item === 'string'))
}

function stringMap(value: unknown): [string, string][] {
  if (!value || typeof value !== 'object' || Array.isArray(value)) {
    return []
  }
  return Object.entries(value as Record<string, unknown>).map(([key, item]) => [
    key,
    typeof item === 'string' ? item : JSON.stringify(item),
  ])
}

// requestText shows the command as an HTTP message with params and form
// fields one per line, decoded. The resource's credentials are never shown.
// It returns null for a command GateKeep would refuse to read.
export function requestText(command: string, config: Record<string, string>) {
  const fields = objectFields(command)
  if (!fields || new Set(fields.map(([name]) => name)).size !== fields.length || fields.some(([name]) => !requestFields.includes(name))) {
    return null
  }
  const call = JSON.parse(command) as Request
  if (typeof call.method !== 'string' || typeof call.path !== 'string' || !isStringMap(call.params) || !isStringMap(call.headers)) {
    return null
  }
  const sections: string[] = []

  const top = [`${call.method.toUpperCase()} ${call.path}`]
  for (const [key, value] of stringMap(call.params)) {
    top.push(`${key}=${value}`)
  }
  sections.push(top.join('\n'))

  const headers = stringMap(call.headers)
  const headerLines = [`Host: ${config.host || '(resource host)'}`]
  const authHeader = config.auth === 'api-key' ? config.apiKeyHeader : config.auth === 'bearer' || config.auth === 'basic' ? 'Authorization' : ''
  if (authHeader) {
    headerLines.push(`${authHeader}: <resource auth>`)
  }
  const hasBody = call.body !== undefined && call.body !== null
  const contentType = headers.find(([key]) => key.toLowerCase() === 'content-type')?.[1]
  for (const [key, value] of headers) {
    headerLines.push(`${key}: ${value}`)
  }
  if (hasBody && !contentType) {
    headerLines.push('Content-Type: text/plain')
  }
  sections.push(headerLines.join('\n'))

  if (hasBody) {
    const rawBody = fields.find(([name]) => name === 'body')?.[1] ?? ''
    sections.push(bodyText(call.body, rawBody, contentType ?? ''))
  }
  return sections.join('\n\n')
}

function bodyText(body: unknown, rawBody: string, contentType: string) {
  const mediaType = contentType.split(';')[0].trim().toLowerCase()
  if (mediaType === 'application/x-www-form-urlencoded') {
    return stringMap(body)
      .map(([key, value]) => `${key}=${value}`)
      .join('\n')
  }
  if (typeof body === 'string') {
    return body
  }
  return indentJSON(rawBody)
}

// responseText lays a result out like an HTTP message. It is not the exact
// response: the plugin keeps no protocol version and joins repeated headers.
export function responseText(result: string) {
  const fields = objectFields(result)
  if (!fields) {
    return null
  }
  const { status, headers, body, note } = JSON.parse(result) as Record<string, unknown>
  if (typeof status !== 'number' || !isStringMap(headers)) {
    return null
  }
  const sections = [[`HTTP ${status}`, ...stringMap(headers).map(([key, value]) => `${key}: ${value}`)].join('\n')]
  if (typeof body === 'string') {
    sections.push(body)
  } else if (body != null) {
    sections.push(indentJSON(fields.find(([name]) => name === 'body')?.[1] ?? ''))
  }
  if (typeof note === 'string') {
    sections.push(`(${note})`)
  }
  return sections.join('\n\n')
}
