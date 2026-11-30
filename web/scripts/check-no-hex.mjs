// Fails when src/**/*.{ts,tsx,css} contains a literal color: components may
// only use semantic tokens (CSS variables). Colors are computed in Go and
// injected as tokens, so the browser code never needs a hex value.
// A line that must keep one can carry a comment containing `allow-color`.
import { readdirSync, readFileSync } from 'node:fs'
import { join, relative, extname } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = fileURLToPath(new URL('../src', import.meta.url))
const exts = new Set(['.ts', '.tsx', '.css'])
const pattern = /#[0-9a-fA-F]{3,8}\b|\brgba?\(|\bhsla?\(|\boklch\(/
const exempt = 'allow-color'

function* walk(dir) {
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    const p = join(dir, e.name)
    if (e.isDirectory()) yield* walk(p)
    else if (exts.has(extname(e.name))) yield p
  }
}

const problems = []
let exempted = 0
for (const file of walk(root)) {
  readFileSync(file, 'utf8')
    .split('\n')
    .forEach((line, i) => {
      if (!pattern.test(line)) return
      if (line.includes(exempt)) {
        exempted++
        return
      }
      problems.push(`${relative(process.cwd(), file)}:${i + 1}: ${line.trim()}`)
    })
}

if (problems.length > 0) {
  console.error('check:hex: literal colors found (use a semantic token, or mark the line with allow-color):')
  for (const p of problems) console.error('  ' + p)
  process.exit(1)
}
console.log(`check:hex: ok (${exempted} exempted line${exempted === 1 ? '' : 's'})`)
