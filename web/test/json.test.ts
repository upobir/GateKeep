import assert from 'node:assert/strict'
import { test } from 'node:test'
import { indentJSON, objectFields } from '../src/resources/json.ts'

test('indentJSON matches JSON.stringify for ordinary values', () => {
  for (const value of [
    {}, [], null, 'a', 1, [[]], [{}], { a: {} }, { a: [], b: [1, 2, { c: null }], d: 'x{}[],:"\\ y\n' },
    { html: '<b>&</b>', emoji: '🙂', empty: '' },
  ]) {
    assert.equal(indentJSON(JSON.stringify(value)), JSON.stringify(value, null, 2))
    assert.equal(indentJSON(JSON.stringify(value, null, 7)), JSON.stringify(value, null, 2))
  }
})

test('indentJSON keeps numbers and repeated keys as written', () => {
  assert.equal(indentJSON('{"id":1234567890123456789,"n":1.10,"id":2}'), '{\n  "id": 1234567890123456789,\n  "n": 1.10,\n  "id": 2\n}')
})

test('indentJSON decodes escapes and leaves invalid JSON alone', () => {
  assert.equal(indentJSON('"\\u003cb\\u003e"'), '"<b>"')
  assert.equal(indentJSON('{"a":'), '{"a":')
})

test('indentJSON handles a long string', () => {
  const text = JSON.stringify('x"'.repeat(2_000_000))
  assert.equal(indentJSON(text), text)
})

test('objectFields keeps values as written', () => {
  assert.deepEqual(objectFields('{"a": {"b":[1,2]}, "a":"x,}", "n":1234567890123456789}'), [
    ['a', '{"b":[1,2]}'], ['a', '"x,}"'], ['n', '1234567890123456789'],
  ])
  assert.deepEqual(objectFields('{}'), [])
  for (const text of ['[]', 'null', '1', '{']) assert.equal(objectFields(text), null)
})
