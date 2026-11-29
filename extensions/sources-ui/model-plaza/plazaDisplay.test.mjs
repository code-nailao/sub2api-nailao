import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  buildPlazaRows, formatTimeWindow, paidPrice, sortPlazaRows, tokenIntervals,
} from './plazaDisplay.ts'

const model = (name, overrides = {}) => ({
  name,
  platform: 'openai',
  pricing: {
    billing_mode: 'token', input_price: 4e-6, output_price: 8e-6,
    cache_write_price: null, cache_read_price: null, image_input_price: null,
    image_output_price: null, per_request_price: null, intervals: [],
  },
  official_pricing: null,
  ...overrides,
})
const group = (id, models, rate = 1) => ({
  id, name: `Group ${id}`, description: '', platform: 'openai', subscription_type: 'standard',
  rate_multiplier: rate, peak_rate_enabled: false, peak_start: '', peak_end: '', peak_rate_multiplier: 1,
  is_exclusive: false, image_rate_independent: false, image_rate_multiplier: 1,
  video_rate_independent: false, video_rate_multiplier: 1, long_context_pricing_enabled: true, models,
})

test('the framework-free display module deduplicates offerings and chooses the lowest actual price', () => {
  const shared = model('shared')
  const rows = buildPlazaRows([group(1, [shared], 0.5), group(2, [shared], 0.1)], 'all')
  assert.equal(rows.length, 1)
  assert.equal(rows[0].primary.group.id, 2)
  assert.deepEqual(rows[0].offerings.map((offering) => offering.group.id), [2, 1])
  assert.equal(paidPrice(shared.pricing.input_price, rows[0].primary), '$0.4')
})

test('a chosen group never adds offerings outside the supplied catalog', () => {
  const visible = [group(1, [model('visible')])]
  assert.deepEqual(buildPlazaRows(visible, 999), [])
  assert.deepEqual(buildPlazaRows(visible, 1).map((row) => row.name), ['visible'])
})

test('row order retains token priority, official output price and descending model-name ties', () => {
  const low = model('low', { official_pricing: { output_price: 1e-6 } })
  const highA = model('a-high', { official_pricing: { output_price: 10e-6 } })
  const highZ = model('z-high', { official_pricing: { output_price: 10e-6 } })
  const request = model('request', {
    pricing: { ...low.pricing, billing_mode: 'per_request', per_request_price: 1 },
    official_pricing: { output_price: 100e-6 },
  })
  const rows = buildPlazaRows([group(1, [request, low, highA, highZ])], 'all')
  assert.deepEqual(sortPlazaRows(rows).map((row) => row.name), ['z-high', 'a-high', 'low', 'request'])
  assert.deepEqual(rows.map((row) => row.name), ['request', 'low', 'a-high', 'z-high'])
})

test('shared tier resolution and time labels keep the Main behavior', () => {
  const tiered = model('tiered')
  tiered.pricing.intervals = [{
    min_tokens: 0, max_tokens: 1000, input_price: null, output_price: null,
    cache_write_price: null, cache_read_price: null, per_request_price: null, input_multiplier: 2,
  }]
  assert.equal(tokenIntervals(tiered)[0].input_price, 8e-6)
  assert.equal(tokenIntervals(tiered)[0].output_price, 8e-6)
  assert.equal(formatTimeWindow({ start_time: '09:00:00', end_time: '17:30:00', multiplier: 2 }), '09:00–17:30')
})
