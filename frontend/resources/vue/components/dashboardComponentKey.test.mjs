import test from 'node:test'
import assert from 'node:assert/strict'
import { dashboardComponentKey } from './dashboardComponentKey.mjs'

test('expanded entity actions with the same title get distinct keys', () => {
  const first = { type: 'link', title: 'Open valve', action: { bindingId: 'b1' } }
  const second = { type: 'link', title: 'Open valve', action: { bindingId: 'b2' } }

  assert.notEqual(dashboardComponentKey(first), dashboardComponentKey(second))
})

test('an action binding id cannot collide with a sibling title', () => {
  const action = { type: 'link', title: 'Restart', action: { bindingId: 'cpu' } }
  const display = { type: 'display', title: 'cpu' }

  assert.notEqual(dashboardComponentKey(action), dashboardComponentKey(display))
})

test('an action key changes when its rendered title changes', () => {
  const before = { type: 'link', title: 'Open closed', action: { bindingId: 'b1' } }
  const after = { type: 'link', title: 'Open open', action: { bindingId: 'b1' } }

  assert.notEqual(dashboardComponentKey(before), dashboardComponentKey(after))
})

test('binding ids and titles containing colons do not produce the same key', () => {
  const first = { type: 'link', title: 'b:c', action: { bindingId: 'a' } }
  const second = { type: 'link', title: 'c', action: { bindingId: 'a:b' } }

  assert.notEqual(dashboardComponentKey(first), dashboardComponentKey(second))
})

test('items without a title fall back to their type', () => {
  assert.equal(dashboardComponentKey({ type: 'stdout-most-recent-execution' }), 'type:stdout-most-recent-execution')
})

test('a title cannot collide with the type of an untitled sibling', () => {
  const titled = { type: 'display', title: 'stdout-most-recent-execution' }
  const untitled = { type: 'stdout-most-recent-execution' }

  assert.notEqual(dashboardComponentKey(titled), dashboardComponentKey(untitled))
})

test('repeated references to the same action get distinct keys', () => {
  const reference = { type: 'link', title: 'Open valve', action: { bindingId: 'b1' } }
  const siblings = [reference, { ...reference }]

  const keys = siblings.map((component, index) => dashboardComponentKey(component, index, siblings))

  assert.equal(new Set(keys).size, 2)
  assert.equal(keys[0], dashboardComponentKey(reference))
})
