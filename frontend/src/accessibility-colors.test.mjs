import test from 'node:test'
import assert from 'node:assert/strict'
import { absoluteColor, absoluteGradient, absoluteLegend, cellColor, color, unreachableColor } from './accessibility-colors.ts'

test('fixed travel-time colors in seconds, including five-minute plateau and 60+ cap', () => {
  assert.equal(absoluteColor(0, true), 'rgb(34,197,94)')
  assert.equal(absoluteColor(299, true), 'rgb(34,197,94)')
  assert.equal(absoluteColor(300, true), 'rgb(34,197,94)')
  assert.equal(absoluteColor(900, true), 'rgb(234,179,8)')
  assert.equal(absoluteColor(1800, true), 'rgb(249,115,22)')
  assert.equal(absoluteColor(2700, true), 'rgb(239,68,68)')
  assert.equal(absoluteColor(3600, true), 'rgb(147,51,234)')
  assert.equal(absoluteColor(7200, true), 'rgb(147,51,234)')
})
test('smooth color interpolation between time stops', () => {
  assert.equal(absoluteColor(600, true), 'rgb(134,188,51)')
  assert.equal(absoluteColor(1350, true), 'rgb(242,147,15)')
  assert.equal(absoluteColor(2250, true), 'rgb(244,92,45)')
  assert.equal(absoluteColor(3150, true), 'rgb(193,60,151)')
})
test('unreachable and invalid values never appear as fast or slow reachable trips', () => {
  for (const seconds of [0, 60, 3600, 10000]) assert.equal(absoluteColor(seconds, false), unreachableColor)
  for (const seconds of [-1, NaN, Infinity, -Infinity]) assert.equal(absoluteColor(seconds, true), unreachableColor)
})
test('absolute coloring is independent of normalized scores and relative mode remains available', () => {
  assert.equal(cellColor('absolute', 1800, 0, true), cellColor('absolute', 1800, 1, true))
  assert.notEqual(cellColor('relative', 1800, 0, true), cellColor('relative', 1800, 1, true))
  assert.equal(cellColor('relative', 60, .75, true), cellColor('relative', 7200, .75, true))
  assert.equal(color(1, true), 'rgb(45,232,65)')
  assert.equal(color(0, true), 'rgb(215,73,65)')
})
test('legend describes the same fixed minute scale as the cells', () => {
  assert.deepEqual(absoluteLegend.map(stop => stop.label), ['0–5', '15', '30', '45', '60+'])
  assert.deepEqual(absoluteLegend.map(stop => stop.percent), [0, 25, 50, 75, 100])
  assert.ok(absoluteGradient.includes('rgb(34,197,94) 0%'))
  assert.ok(absoluteGradient.includes('rgb(234,179,8) 25%'))
  assert.ok(absoluteGradient.includes('rgb(147,51,234) 100%'))
})
