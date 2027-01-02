export type StreamEvent = { name: string; data: string }

// createEventParser reads a text/event-stream body. Pass it each decoded chunk;
// an event split across chunks is held until the rest arrives.
export function createEventParser(onEvent: (event: StreamEvent) => void): (chunk: string) => void {
  let buffer = ''
  let name = ''
  let data: string[] = []

  function line(text: string) {
    if (text === '') {
      if (data.length > 0) {
        onEvent({ name: name || 'message', data: data.join('\n') })
      }
      name = ''
      data = []
      return
    }
    const colon = text.indexOf(':')
    const field = colon < 0 ? text : text.slice(0, colon)
    const value = colon < 0 ? '' : text.slice(colon + 1).replace(/^ /, '')
    if (field === 'event') {
      name = value
    } else if (field === 'data') {
      data.push(value)
    }
  }

  return (chunk) => {
    buffer += chunk
    const lines = buffer.split('\n')
    buffer = lines.pop() ?? ''
    for (const text of lines) {
      line(text.replace(/\r$/, ''))
    }
  }
}
