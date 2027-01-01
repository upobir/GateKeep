import assert from 'node:assert/strict'
import { test } from 'node:test'
import { showHidden } from '../src/resources/hidden.ts'
import { requestText, responseText } from '../src/resources/httpText.ts'
import { arrayItems } from '../src/resources/json.ts'
import { cellText, csvText, resultSets } from '../src/resources/sqlResult.ts'

test('arrayItems keeps items as written', () => {
  assert.deepEqual(arrayItems(' [1234567890123456789, "a,]", [1,[2]], {"a":[1]}, null ] '), [
    '1234567890123456789', '"a,]"', '[1,[2]]', '{"a":[1]}', 'null',
  ])
  assert.deepEqual(arrayItems('[ ]'), [])
  for (const text of ['{}', 'null', '[1']) assert.equal(arrayItems(text), null)
})

test('resultSets reads one or many result sets', () => {
  const one = { columns: ['id', 'id'], rows: ['[1234567890123456789,null]'] }
  const text = '{"columns":["id","id"],"rows":[[1234567890123456789,null]]}'
  assert.deepEqual(resultSets(text), [one])
  assert.deepEqual(resultSets(`{"results":[${text},{"columns":[],"rows":[]}]}`), [one, { columns: [], rows: [] }])
  for (const other of ['true', '[]', '{}', '{"columns":["a"]}', '{"columns":[1],"rows":[]}', 'nope']) {
    assert.equal(resultSets(other), null)
  }
})

test('cellText separates NULL from text', () => {
  assert.equal(cellText('null'), null)
  assert.equal(cellText('"null"'), 'null')
  assert.equal(cellText('""'), '')
  assert.equal(cellText('1.10'), '1.10')
  assert.equal(cellText('{"a": ["\\u003cb\\u003e", 1234567890123456789]}'), '{"a":["<b>",1234567890123456789]}')
})

test('requestText is not offered for commands GateKeep refuses', () => {
  assert.equal(requestText('{"method":"post","path":"/o","params":{"a":"1"}}', { host: 'h' }), 'POST /o\na=1\n\nHost: h')
  for (const text of [
    '{"method":"GET","path":"/","METHOD":"DELETE"}', '{"method":"GET","path":"/","path":"/x"}',
    '{"method":"GET","path":"/","params":[1]}', '{"method":"GET","path":"/","headers":{"a":1}}', '{"path":"/"}', 'x',
  ]) assert.equal(requestText(text, {}), null)
})

test('responseText shows status, headers and body', () => {
  assert.equal(
    responseText('{"status":200,"headers":{"Content-Type":"application/json"},"body":{"id":1234567890123456789}}'),
    'HTTP 200\nContent-Type: application/json\n\n{\n  "id": 1234567890123456789\n}',
  )
  assert.equal(responseText('{"status":200,"headers":{},"body":"a\\nb"}'), 'HTTP 200\n\na\nb')
  assert.equal(responseText('{"status":200,"headers":{},"body":null,"note":"body left out: binary"}'), 'HTTP 200\n\n(body left out: binary)')
  assert.equal(responseText('{"ok":true}'), null)
})

test('showHidden marks invisible characters only', () => {
  assert.equal(showHidden('a\u202eb\u200bc\u0000'), 'a\\u202eb\\u200bc\\u0000')
  assert.equal(showHidden('a\u200db'), 'a\\u200db')
  for (const text of ['line\n\ttab', '👨‍👩‍👧', 'র‍্যাব', 'می‌خواهم', 'é']) assert.equal(showHidden(text), text)
})

test('csvText quotes fields and separates NULL from empty text', () => {
  const one = JSON.stringify({ columns: ['id', 'a,b'], rows: [[1, null], [2, ''], [3, 'x\n"y"'], [4, { k: [1] }]] }).replace('[1,null]', '[1234567890123456789,null]')
  const csv = 'id,"a,b"\n1234567890123456789,\n2,""\n3,"x\n""y"""\n4,"{""k"":[1]}"'
  assert.equal(csvText(one), csv)
  assert.equal(csvText(`{"results":[${one},{"columns":["z"],"rows":[]}]}`), csv + '\n\nz')
  assert.equal(csvText('{"columns":[],"rows":[]}'), null)
  assert.equal(csvText('true'), null)
})
