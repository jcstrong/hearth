import assert from 'node:assert/strict'
import test from 'node:test'
import { toCrop } from './crop'
import {
  applySchemeToBothModes,
  applyUniformEdgeColor,
  harmonizeEdges,
  initialSchemesForCrop,
  manualFromScheme,
  resolveCropScheme,
  schemePreviewBg,
} from './cropColor'

const C_LIGHT = '#EEEEFF' // allow-color
const C_LIGHT_A = '#ECECFF' // allow-color
const C_LIGHT_B = '#F0F0FF' // allow-color
const C_DARK = '#0F1217' // allow-color
const C_DARK_LOWER = '#0f1217' // allow-color
const C_WHITE = '#FFFFFF' // allow-color
const C_OUTLIER = '#111111' // allow-color
const C_OUTLIER_2 = '#222222' // allow-color
const C_LEGACY = '#112233' // allow-color

test('harmonizeEdges: unifies all four edges and corners when 3 of 4 edges match', () => {
  const res = harmonizeEdges(
    {
      n: { kind: 'flat', c: C_OUTLIER },
      s: { kind: 'flat', c: C_LIGHT },
      w: { kind: 'flat', c: C_LIGHT_A },
      e: { kind: 'flat', c: C_LIGHT_B },
    },
    { nw: C_OUTLIER, ne: C_OUTLIER_2, sw: C_LIGHT, se: C_LIGHT_B },
  )
  assert.deepEqual(res.edges, {
    n: { kind: 'flat', c: C_LIGHT },
    s: { kind: 'flat', c: C_LIGHT },
    w: { kind: 'flat', c: C_LIGHT },
    e: { kind: 'flat', c: C_LIGHT },
  })
  assert.deepEqual(res.corners, {
    nw: C_LIGHT,
    ne: C_LIGHT,
    sw: C_LIGHT,
    se: C_LIGHT,
  })
})

test('harmonizeEdges: leaves distinct edges alone when fewer than 3 match', () => {
  const edges = {
    n: { kind: 'flat' as const, c: C_WHITE },
    s: { kind: 'flat' as const, c: C_WHITE },
    w: { kind: 'flat' as const, c: C_DARK },
    e: { kind: 'flat' as const, c: C_DARK },
  }
  const corners = { nw: C_WHITE, ne: C_WHITE, sw: C_DARK, se: C_DARK }
  const res = harmonizeEdges(edges, corners)
  assert.deepEqual(res.edges, edges)
  assert.deepEqual(res.corners, corners)
})

test('applyUniformEdgeColor: sets all four edges and corners to one uppercase hex', () => {
  const res = applyUniformEdgeColor(C_DARK_LOWER)
  assert.deepEqual(res.edges, {
    n: { kind: 'flat', c: C_DARK },
    s: { kind: 'flat', c: C_DARK },
    w: { kind: 'flat', c: C_DARK },
    e: { kind: 'flat', c: C_DARK },
  })
  assert.deepEqual(res.corners, {
    nw: C_DARK,
    ne: C_DARK,
    sw: C_DARK,
    se: C_DARK,
  })
  assert.deepEqual(res.manual, { n: C_DARK, s: C_DARK, w: C_DARK, e: C_DARK })
})

test('resolveCropScheme: picks active system scheme and falls back to empty when opposite is unset', () => {
  const lightOnly = {
    schemes: {
      light: {
        edges: { n: { kind: 'flat' as const, c: C_LIGHT } },
        corners: { nw: C_LIGHT },
        source: 'manual' as const,
      },
    },
  }
  assert.deepEqual(resolveCropScheme(lightOnly, 'light'), {
    edges: { n: { kind: 'flat', c: C_LIGHT } },
    corners: { nw: C_LIGHT },
  })
  // Unset dark mode must return empty so CropFrame uses the card background dynamically.
  assert.deepEqual(resolveCropScheme(lightOnly, 'dark'), {})

  // Legacy crops without schemes continue to work in both modes.
  const legacy = {
    edges: { n: { kind: 'flat' as const, c: C_LEGACY } },
    corners: { nw: C_LEGACY },
  }
  assert.deepEqual(resolveCropScheme(legacy, 'dark'), legacy)
})

test('initialSchemesForCrop and toCrop serialize light/dark schemes cleanly', () => {
  const migrated = initialSchemesForCrop({ edges: { n: { kind: 'flat', c: C_LIGHT } } }, 'light')
  assert.equal(migrated.light?.source, 'manual')
  assert.equal(migrated.dark, undefined)

  const crop = toCrop({ x: 10, y: 20, w: 150, h: 120 }, 390, 'contain', {
    fill: 'edge',
    schemes: {
      light: { edges: { n: { kind: 'flat', c: C_LIGHT } }, corners: { nw: C_LIGHT }, source: 'manual' },
      dark: { edges: {}, source: 'auto' },
    },
  })
  assert.deepEqual(crop.schemes, {
    light: { edges: { n: { kind: 'flat', c: C_LIGHT } }, corners: { nw: C_LIGHT }, source: 'manual' },
  })
  assert.equal(crop.edges, undefined)
  assert.equal(schemePreviewBg(crop.schemes?.light), C_LIGHT)
  assert.equal(schemePreviewBg(crop.schemes?.dark), 'var(--card-2)')
})

test('manualFromScheme extracts flat edges only for manual schemes', () => {
  assert.deepEqual(
    manualFromScheme({
      edges: {
        n: { kind: 'flat', c: C_LIGHT },
        s: { kind: 'grad', stops: [{ p: 0, c: C_LIGHT }, { p: 1, c: C_DARK }] },
        w: { kind: 'flat', c: C_DARK },
      },
      source: 'manual',
    }),
    { n: C_LIGHT, w: C_DARK },
  )
  assert.deepEqual(
    manualFromScheme({
      edges: { n: { kind: 'flat', c: C_LIGHT } },
      source: 'auto',
    }),
    {},
  )
  assert.deepEqual(manualFromScheme(undefined), {})
})

test('applySchemeToBothModes clones active scheme to both light and dark', () => {
  const base = {
    light: {
      edges: { n: { kind: 'flat' as const, c: C_LIGHT }, s: { kind: 'flat' as const, c: C_LIGHT } },
      corners: { nw: C_LIGHT, ne: C_LIGHT },
      source: 'manual' as const,
    },
  }
  const merged = applySchemeToBothModes(base, 'light')
  assert.deepEqual(merged.light, base.light)
  assert.deepEqual(merged.dark, base.light)
  assert.notEqual(merged.light?.edges, merged.dark?.edges)
  assert.notEqual(merged.light?.corners, merged.dark?.corners)

  // Unchanged when active mode has no edges.
  assert.equal(applySchemeToBothModes(base, 'dark'), base)
})
