// Checks how a model is found among thousands (src/modelSearch.ts): by words
// of its name, provider or ID in any order, whatever separates their parts;
// what is likeliest first; and quickly enough to type (Vite strips its
// types, as not every Node can).
//   node scripts/model-search-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/modelSearch.ts')
const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
const { byProvider, hitsIn, priceText, recentModels, searchModels, tokens, typedModel, usd } = await import('data:text/javascript,' + encodeURIComponent(code))

const cases = []
const check = (name, fn) => cases.push([name, fn])
const model = (id, label, provider) => ({ id, label, provider })
const models = [
  model('anthropic/claude-opus-5-6', 'Claude Opus 5.6', 'Anthropic'),
  model('deepinfra/anthropic/claude-opus-5-6', 'Claude Opus 5.6', 'Deep Infra'),
  model('deepinfra/zai-org/GLM-5.3', 'GLM-5.3', 'Deep Infra'),
  model('deepinfra/zai-org/GLM-5.3-Turbo', 'GLM-5.3 Turbo', 'Deep Infra'),
  model('openrouter/z-ai/glm-5.3', 'Z.AI: GLM 5.3', 'OpenRouter'),
  model('openrouter/openai/gpt-6', 'OpenAI: GPT-6', 'OpenRouter'),
  model('openai/gpt-6', 'GPT-6', 'OpenAI'),
]
const ids = (list) => list.map((m) => m.id)
const found = (q, recent) => ids(searchModels(models, q, recent))

check('words in any order, of the name, the provider or the ID', () => {
  assert.deepEqual(found('deepinfra glm'), ['deepinfra/zai-org/GLM-5.3', 'deepinfra/zai-org/GLM-5.3-Turbo'])
  assert.deepEqual(found('glm deep'), found('deep glm'))
  assert.deepEqual(found('zai-org turbo'), ['deepinfra/zai-org/GLM-5.3-Turbo'])
  assert.deepEqual(found('nothing glm'), [])
})
check('whatever separates the parts', () => {
  for (const q of ['glm5.3', 'glm 5.3', 'GLM-53', 'glm_5_3']) assert.equal(found(q).length, 3, q)
  assert.deepEqual(found('opus5.6 deep'), ['deepinfra/anthropic/claude-opus-5-6'])
  assert.deepEqual(found('ｇｐｔ６'), found('gpt6'), 'as an input method types it')
  assert.deepEqual(found('infraglm'), [], 'not across the provider and the name')
})
check('the likeliest first', () => {
  assert.equal(found('glm')[0], 'deepinfra/zai-org/GLM-5.3', 'the name itself before a longer one')
  assert.equal(found('gpt-6')[0], 'openai/gpt-6')
  assert.equal(found('openai')[0], 'openrouter/openai/gpt-6', 'in the name before only in the provider')
  assert.equal(found('claude', ['deepinfra/anthropic/claude-opus-5-6'])[0], 'deepinfra/anthropic/claude-opus-5-6', 'of equals, the one used last')
  assert.equal(found('openai/gpt-6')[0], 'openai/gpt-6', 'an ID pasted')
})
check('nothing typed is all of them', () => assert.equal(found('  ').length, models.length))
check('the words are highlighted where they are', () => {
  const show = (text, q) => {
    const at = new Set(hitsIn(text, q))
    return Array.from(text).map((c, i) => (at.has(i) ? c.toUpperCase() : c)).join('')
  }
  assert.equal(show('claude opus 5.6', 'opus5.6'), 'claude OPUS 5.6')
  assert.deepEqual(hitsIn('glm-5.3', 'glm53'), [0, 1, 2, 4, 6])
  assert.deepEqual(hitsIn('🐕 dog', 'dog'), [2, 3, 4], 'by character')
  assert.deepEqual(hitsIn('claude', 'gpt'), [])
})
check('by provider, each in its order', () => {
  assert.deepEqual(byProvider(models).map((g) => [g.name, g.models.length]), [['Anthropic', 1], ['Deep Infra', 3], ['OpenAI', 1], ['OpenRouter', 2]])
})
check('the models used last, each once, that are still there', () => {
  const s = (model, createdAt, agent = 'opencode') => ({ agent, model, createdAt })
  const sessions = [s('openai/gpt-6', 1), s('deepinfra/zai-org/GLM-5.3', 5), s('openai/gpt-6', 9), s('gone/model', 20), s('anthropic/claude-opus-5-6', 30, 'claude'), s('', 40)]
  assert.deepEqual(ids(recentModels(sessions, 'opencode', models)), ['openai/gpt-6', 'deepinfra/zai-org/GLM-5.3'])
  assert.deepEqual(ids(recentModels(sessions, 'opencode', models, 1)), ['openai/gpt-6'])
})
check('an ID typed for one that is not listed', () => {
  assert.equal(typedModel(' mine/some-model ', models, true), 'mine/some-model')
  for (const q of ['openai/gpt-6', 'glm', 'two words/x', 'mine/', '/x', '']) assert.equal(typedModel(q, models, true), '', q)
  assert.equal(typedModel('claude-next', models, false), 'claude-next')
})
check('prices and sizes, short', () => {
  assert.deepEqual([0.05, 0.0375, 2, 2.5, 15, 1.234].map(usd), ['$0.05', '$0.0375', '$2', '$2.5', '$15', '$1.23'])
  assert.deepEqual([512, 8192, 200000, 1048576, 1500000].map(tokens), ['512', '8K', '200K', '1M', '1.5M'])
  assert.equal(priceText({ id: 'x', label: 'x', price: { in: 0, out: 0 } }), '', 'not free: unknown')
  assert.equal(priceText({ id: 'x', label: 'x', price: { in: 0.5, out: 2 } }), '$0.5 / $2')
})
check('10,000 models are searched while one types', () => {
  const many = Array.from({ length: 10000 }, (_, i) => model(`provider-${i % 90}/maker-${i % 300}/Some-Model-${i}-Instruct`, `Some Model ${i} Instruct`, `Provider ${i % 90}`))
  searchModels(many, 'warm')
  const start = performance.now()
  for (const q of ['s', 'so', 'some', 'some 99', 'provider 7 model', 'zzz']) searchModels(many, q)
  const each = (performance.now() - start) / 6
  assert.ok(each < 200, `${each.toFixed(0)} ms a letter`)
  console.log(`  (${each.toFixed(1)} ms a letter among 10,000)`)
})

let failed = 0
for (const [name, fn] of cases) {
  try {
    fn()
  } catch (e) {
    failed++
    console.error(`✗ ${name}\n${e.message}`)
  }
}
if (failed) process.exit(1)
console.log(`model search: ${cases.length} checks passed`)
