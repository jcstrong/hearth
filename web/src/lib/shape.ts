// Fixture shape comparison. The Go side (internal/api/shape_test.go) has a
// twin with the same rules; keep the two in step.
//
//  - Types compared: null, boolean, number, string, array, object.
//  - Object: a key of `actual` that is neither in the fixture nor listed in
//    `optional` is an unknown field. A fixture key missing from `actual` is an
//    error unless its path is optional. A key listed in `optional` but absent
//    from the fixture is only checked for not being null.
//  - Array: an empty fixture array checks nothing; otherwise every element of
//    `actual` is compared with the fixture's first element, path + "[]".
//  - Fixture non-null but actual null: fine only if the path is nullable.
//  - Paths are dot separated; array elements are "[]", so a top-level array
//    element field reads "[].title".

export interface ShapeRules {
  optional: string[]
  nullable: string[]
}

type JsonKind = 'null' | 'boolean' | 'number' | 'string' | 'array' | 'object'

function kindOf(v: unknown): JsonKind | 'other' {
  if (v === null) return 'null'
  if (Array.isArray(v)) return 'array'
  switch (typeof v) {
    case 'boolean':
      return 'boolean'
    case 'number':
      return 'number'
    case 'string':
      return 'string'
    case 'object':
      return 'object'
    default:
      return 'other'
  }
}

const join = (path: string, key: string): string => (path === '' ? key : `${path}.${key}`)
const show = (path: string): string => (path === '' ? '(root)' : path)

/** Returns one message per mismatch, each starting with its path; empty means the shapes agree. */
export function compareShape(fixture: unknown, actual: unknown, rules: ShapeRules): string[] {
  const optional = new Set(rules.optional)
  const nullable = new Set(rules.nullable)
  const errs: string[] = []

  const walk = (fx: unknown, act: unknown, path: string): void => {
    const fk = kindOf(fx)
    const ak = kindOf(act)
    if (ak === 'null' && fk !== 'null') {
      if (!nullable.has(path)) errs.push(`${show(path)}: null where the fixture has ${fk}`)
      return
    }
    if (fk !== ak) {
      errs.push(`${show(path)}: type ${ak}, fixture has ${fk}`)
      return
    }
    if (fk === 'array') {
      const fa = fx as unknown[]
      if (fa.length === 0) return
      for (const el of act as unknown[]) walk(fa[0], el, path + '[]')
      return
    }
    if (fk !== 'object') return
    const fo = fx as Record<string, unknown>
    const ao = act as Record<string, unknown>
    for (const key of Object.keys(ao)) {
      if (Object.hasOwn(fo, key)) continue
      const p = join(path, key)
      if (!optional.has(p)) errs.push(`${p}: unknown field`)
      else if (ao[key] === null) errs.push(`${p}: null for an optional field`)
    }
    for (const key of Object.keys(fo)) {
      const p = join(path, key)
      if (!Object.hasOwn(ao, key)) {
        if (!optional.has(p)) errs.push(`${p}: missing`)
        continue
      }
      walk(fo[key], ao[key], p)
    }
  }

  walk(fixture, actual, '')
  return errs
}
