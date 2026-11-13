import test from 'node:test'
import assert from 'node:assert/strict'
import { resolveLanguage, saveLanguage } from '../src/i18n/language.js'

test('saved selection wins; Chinese browser variants are recognized', () => {
  assert.equal(resolveLanguage({ getItem: () => 'en' }, 'zh-CN'), 'en')
  assert.equal(resolveLanguage({ getItem: () => 'zh-CN' }, 'en-US'), 'zh-CN')
  assert.equal(resolveLanguage({ getItem: () => 'invalid' }, 'zh-TW'), 'zh-CN')
  assert.equal(resolveLanguage(null, 'en-US'), 'en')
})

test('disabled storage does not prevent language switching', () => {
  const storage = { getItem() { throw new Error('disabled') }, setItem() { throw new Error('disabled') } }
  assert.equal(resolveLanguage(storage, 'zh'), 'zh-CN')
  assert.equal(saveLanguage(storage, 'en'), 'en')
})

test('only supported language preferences are persisted', () => {
  const writes = []
  assert.equal(saveLanguage({ setItem: (...args) => writes.push(args) }, 'zh-CN'), 'zh-CN')
  assert.deepEqual(writes, [['rttys.language', 'zh-CN']])
  assert.throws(() => saveLanguage(null, 'invalid'), /Unsupported/)
})
