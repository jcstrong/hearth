import { test } from 'node:test'
import assert from 'node:assert/strict'
import { compareShape, type ShapeRules } from './shape'

const NONE: ShapeRules = { optional: [], nullable: [] }

test('shape: compareShape', () => {
  const fixture = { id: 'a', n: 1, ok: true, tags: ['x'], icon: { type: 'glyph', src: '/i' }, list: [{ k: 'v', o: 1 }] }
  const table: { name: string; fixture: unknown; actual: unknown; rules?: ShapeRules; want: string[] }[] = [
    {
      name: 'identical shape, different values',
      fixture,
      actual: { id: 'b', n: 2, ok: false, tags: ['y', 'z'], icon: { type: 'image', src: '/j' }, list: [{ k: 'w', o: 3 }] },
      want: [],
    },
    {
      name: 'unknown field',
      fixture: { id: 'a' },
      actual: { id: 'a', extra: 1 },
      want: ['extra: unknown field'],
    },
    {
      name: 'missing required field',
      fixture: { id: 'a', name: 'n' },
      actual: { id: 'a' },
      want: ['name: missing'],
    },
    {
      name: 'missing optional field',
      fixture: { id: 'a', icon: { type: 'image', src: '/i' } },
      actual: { id: 'a', icon: { type: 'glyph' } },
      rules: { optional: ['icon.src'], nullable: [] },
      want: [],
    },
    {
      name: 'optional key absent from the fixture is allowed, but not as null',
      fixture: [{ id: 'port:1' }],
      actual: [{ id: 'docker:x:1', container: 'x' }, { id: 'docker:y:2', container: null }, { id: 'port:3', image: 'i' }],
      rules: { optional: ['[].container'], nullable: [] },
      want: ['[].container: null for an optional field', '[].image: unknown field'],
    },
    {
      name: 'null only where nullable',
      fixture: { exposure: { remote_url: 'u' }, notify: { key_hint: 'k' } },
      actual: { exposure: null, notify: null },
      rules: { optional: [], nullable: ['exposure'] },
      want: ['notify: null where the fixture has object'],
    },
    {
      name: 'array elements compared with the first fixture element',
      fixture: { items: [{ key: 'a', size: 'm' }, { other: true }] },
      actual: { items: [{ key: 'a', size: 'm' }, { key: 'b', size: 1 }, { key: 'c' }] },
      want: ['items[].size: type number, fixture has string', 'items[].size: missing'],
    },
    {
      name: 'empty fixture array checks nothing',
      fixture: { hidden: [] },
      actual: { hidden: ['x', 1, { y: null }] },
      want: [],
    },
    {
      name: 'different scalar and container types',
      fixture: { a: 'x', b: 1, c: true, d: [], e: {} },
      actual: { a: 1, b: '1', c: 'true', d: {}, e: [] },
      want: [
        'a: type number, fixture has string',
        'b: type string, fixture has number',
        'c: type string, fixture has boolean',
        'd: type object, fixture has array',
        'e: type array, fixture has object',
      ],
    },
    {
      name: 'root type mismatch names the root',
      fixture: [],
      actual: {},
      want: ['(root): type object, fixture has array'],
    },
    {
      name: 'nested paths are dot separated',
      fixture: { app: { icon: { glyph: { light: { bg: '' } } } } },
      actual: { app: { icon: { glyph: { light: { bg: '', fg: '' } } } } },
      want: ['app.icon.glyph.light.fg: unknown field'],
    },
  ]
  for (const t of table) assert.deepEqual(compareShape(t.fixture, t.actual, t.rules ?? NONE), t.want, t.name)
})
