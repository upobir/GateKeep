import assert from 'node:assert/strict'
import { test } from 'node:test'
import { createEventParser, type StreamEvent } from '../src/events.ts'

const stream = 'event: status\ndata: {"database":"up"}\n\n: ping\n\nevent: approvals\ndata: {"id":1}\n\n'
const expected = [
  { name: 'status', data: '{"database":"up"}' },
  { name: 'approvals', data: '{"id":1}' },
]

function parse(chunks: string[]): StreamEvent[] {
  const events: StreamEvent[] = []
  const push = createEventParser((event) => events.push(event))
  chunks.forEach(push)
  return events
}

test('events parse the same however the stream is split', () => {
  assert.deepEqual(parse([stream]), expected)
  assert.deepEqual(parse([...stream]), expected)
  assert.deepEqual(parse([...stream.replaceAll('\n', '\r\n')]), expected)
})

test('an unfinished event is not reported', () => {
  assert.deepEqual(parse(['event: auth\ndata: {"state":"locked"}\n']), [])
})

test('data may span lines and the name resets between events', () => {
  assert.deepEqual(parse(['event: a\ndata: 1\ndata: 2\n\ndata: 3\n\n']), [
    { name: 'a', data: '1\n2' },
    { name: 'message', data: '3' },
  ])
})
