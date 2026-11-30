import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'

const isMock = process.env.VITE_MOCK === '1'

function mockBuiltinMiddleware(): Plugin {
  return {
    name: 'hearth-mock-builtin-pages',
    configureServer(server) {
      server.middlewares.use(async (req, res, next) => {
        const rawUrl = req.url || '/'
        const url = new URL(rawUrl, 'http://localhost')
        if (req.method === 'GET' && (url.pathname === '/apps/system/' || url.pathname === '/apps/containers/')) {
          const id = url.pathname === '/apps/system/' ? 'system' : 'containers'
          const file = resolve(__dirname, `../internal/builtin/pages/${id}/index.html`)
          res.statusCode = 200
          res.setHeader('Content-Type', 'text/html; charset=utf-8')
          res.setHeader('Cache-Control', 'no-cache')
          res.end(readFileSync(file, 'utf8'))
          return
        }
        if (req.method === 'GET' && (url.pathname === '/api/theme' || /^\/apps\/[^/]+\/api\/metrics$/.test(url.pathname))) {
          const mod = await server.ssrLoadModule('/src/lib/mock.ts')
          const out = await mod.mockRequest('GET', url.pathname + url.search)
          res.statusCode = out.status
          res.setHeader('Content-Type', 'application/json; charset=utf-8')
          res.setHeader('Cache-Control', 'no-store')
          res.end(typeof out.body === 'string' ? out.body : JSON.stringify(out.body))
          return
        }
        if (req.method === 'GET' && url.pathname === '/w/_kit/kit.css') {
          const mod = await server.ssrLoadModule('/src/lib/mock.ts')
          const th = (await mod.mockRequest('GET', '/api/theme')).body as { tokens?: Record<string, Record<string, string>> }
          const mode = url.searchParams.get('mode') || 'dark'
          const tokens = th?.tokens?.[mode] || th?.tokens?.dark || {}
          const vars = Object.entries(tokens)
            .map(([k, v]) => `--${k}:${v};`)
            .join('')
          const pad = url.searchParams.get('device') === 'phone' ? '--pad:12px;--hero:32px;' : '--pad:16px;--hero:40px;'
          res.statusCode = 200
          res.setHeader('Content-Type', 'text/css; charset=utf-8')
          res.setHeader('Cache-Control', 'no-cache')
          res.end(`:root{color-scheme:${mode === 'light' ? 'light' : 'dark'};${vars}${pad}}`)
          return
        }
        next()
      })
    },
  }
}

// Vite writes to dist/app/; web/embed.go embeds everything under dist/.
// `npm run dev:mock` sets VITE_MOCK=1 and needs no backend. Without it the dev
// server proxies /api and /apps (the official apps' pages and data) to a
// local `hearth serve` (default 127.0.0.1:7700).
export default defineConfig({
  plugins: [react(), ...(isMock ? [mockBuiltinMiddleware()] : [])],
  build: { outDir: 'dist/app', emptyOutDir: true },
  server: {
    proxy: isMock ? undefined : { '/api': 'http://127.0.0.1:7700', '/apps': 'http://127.0.0.1:7700' },
    // mock.ts reads the Go test vectors under ../internal/uikit/testdata.
    fs: { allow: ['..'] },
  },
})
