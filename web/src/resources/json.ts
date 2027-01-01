// These helpers work on the JSON text itself. Going through JSON.parse and
// JSON.stringify would round large numbers and drop repeated keys, so needed.

type Token = { text: string; start: number; end: number }

// tokens splits valid JSON into strings, punctuation, numbers and words.
function* tokens(json: string): Generator<Token> {
  let at = 0
  while (at < json.length) {
    const start = at
    const char = json[at++]
    if (/\s/.test(char)) {
      continue
    }
    if (char === '"') {
      while (json[at] !== '"') {
        at += json[at] === '\\' ? 2 : 1
      }
      at++
    } else if (!'{}[],:'.includes(char)) {
      while (at < json.length && !/[\s{}[\],:]/.test(json[at])) {
        at++
      }
    }
    yield { text: json.slice(start, at), start, end: at }
  }
}

export function indentJSON(text: string) {
  try {
    JSON.parse(text)
  } catch {
    return text
  }
  const out: string[] = []
  let depth = 0
  let previous = ''
  const newline = () => out.push('\n' + '  '.repeat(depth))
  for (const { text: token } of tokens(text)) {
    const closing = token === '}' || token === ']'
    if (closing) {
      depth--
    }
    const opened = previous === '{' || previous === '['
    // An empty {} or [] stays on one line.
    if (previous === ',' || opened !== closing) {
      newline()
    }
    // Decode escapes like \u003c so strings stay readable.
    out.push(token[0] === '"' ? JSON.stringify(JSON.parse(token)) : token === ':' ? ': ' : token)
    if (token === '{' || token === '[') {
      depth++
    }
    previous = token
  }
  return out.join('')
}

// compactJSON puts valid JSON on one line, with readable strings.
export function compactJSON(text: string) {
  let out = ''
  for (const { text: token } of tokens(text)) {
    out += token[0] === '"' ? JSON.stringify(JSON.parse(token)) : token
  }
  return out
}

// objectFields lists an object's own fields in order, with each value as
// written. Repeated names are kept. It returns null for anything else.
export function objectFields(text: string): [string, string][] | null {
  try {
    const value: unknown = JSON.parse(text)
    if (!value || typeof value !== 'object' || Array.isArray(value)) {
      return null
    }
  } catch {
    return null
  }
  const fields: [string, string][] = []
  let depth = 0
  let name = ''
  let valueStart = -1
  for (const token of tokens(text)) {
    if (depth === 1 && valueStart < 0 && token.text[0] === '"') {
      name = JSON.parse(token.text) as string
    } else if (depth === 1 && token.text === ':') {
      valueStart = token.end
    } else if (depth === 1 && valueStart >= 0 && (token.text === ',' || token.text === '}')) {
      fields.push([name, text.slice(valueStart, token.start).trim()])
      valueStart = -1
    }
    if (token.text === '{' || token.text === '[') {
      depth++
    } else if (token.text === '}' || token.text === ']') {
      depth--
    }
  }
  return fields
}

// arrayItems lists an array's own items as written, or null for anything else.
export function arrayItems(text: string): string[] | null {
  try {
    if (!Array.isArray(JSON.parse(text))) {
      return null
    }
  } catch {
    return null
  }
  const items: string[] = []
  let depth = 0
  let start = 0
  for (const token of tokens(text)) {
    if (depth === 1 && (token.text === ',' || token.text === ']')) {
      const item = text.slice(start, token.start).trim()
      if (item) {
        items.push(item)
      }
      start = token.end
    }
    if (token.text === '{' || token.text === '[') {
      depth++
      if (depth === 1) {
        start = token.end
      }
    } else if (token.text === '}' || token.text === ']') {
      depth--
    }
  }
  return items
}
