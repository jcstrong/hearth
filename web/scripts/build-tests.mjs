// Bundles every src/**/*.test.ts into one file, ../bin/tests/web.test.mjs, so
// the tests can run on a machine that has Node but no npm install:
//   node --test bin/tests/web.test.mjs
// JSON (the shared Go test vectors) is inlined by esbuild.
// TEST_OUT names another file to write to (relative to web/), for when several
// people or sessions work in one checkout at the same time:
//   TEST_OUT=../bin/tests/web.mine.test.mjs npm run build:tests
import { readdirSync } from 'node:fs'
import { join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { build } from 'esbuild'

const src = fileURLToPath(new URL('../src', import.meta.url))
const out = process.env.TEST_OUT
  ? resolve(process.env.TEST_OUT)
  : fileURLToPath(new URL('../../bin/tests/web.test.mjs', import.meta.url))

function* walk(dir) {
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    const p = join(dir, e.name)
    if (e.isDirectory()) yield* walk(p)
    else if (e.name.endsWith('.test.ts')) yield p
  }
}

const tests = [...walk(src)].sort()
if (tests.length === 0) {
  console.error('build:tests: no *.test.ts files under src/')
  process.exit(1)
}

const contents = tests
  .map((f) => `import ${JSON.stringify('./' + relative(src, f).split('\\').join('/'))}`)
  .join('\n')

await build({
  stdin: { contents, resolveDir: src, sourcefile: 'all-tests.ts', loader: 'ts' },
  bundle: true,
  platform: 'node',
  format: 'esm',
  target: 'node20',
  outfile: out,
  loader: { '.json': 'json' },
  logLevel: 'warning',
})
console.log(`build:tests: ${tests.length} test file(s) -> ${relative(process.cwd(), out)}`)
