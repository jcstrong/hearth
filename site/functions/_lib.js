// Behind /releases/… of the published site (see site-snapshot.sh for what it
// holds).
//
// What the snapshot holds is handed out from there first, so it does not
// depend on GitHub being up or reachable from where the visitor is. What it
// does not hold (a release older than the newest one) is passed straight
// through from GitHub, kept in Cloudflare's cache, and the last copy kept is
// served while GitHub does not answer.
//
// A Function stands in front of the files under its address: without the look
// at the snapshot first, every download would go to GitHub.

const DAY = 86400;
const UA = 'hearth-site (+https://github.com/jcstrong/hearth)';

// answered(context): the snapshot's answer to this very request, GET, HEAD or
// a Range, or null when the snapshot has no such file. Pages answers with a
// page of HTML where a file is missing, so HTML is never taken for a file.
export async function answered(context) {
  const { request: req, env } = context;
  if (!env || !env.ASSETS) return null;
  const asset = await env.ASSETS.fetch(req);
  return isFile(asset) ? asset : null;
}

function isFile(res) {
  if (res.status !== 200 && res.status !== 206) return false;
  return !/text\/html/i.test(res.headers.get('content-type') || '');
}

function preferZH(req) {
  const al = (req.headers.get('accept-language') || '').toLowerCase();
  return al.startsWith('zh') || al.includes(',zh');
}

export function isFetch(req) {
  return req.method === 'GET' || req.method === 'HEAD';
}

// asType(res, type, head): the same bytes under another content type.
export function asType(res, type, head) {
  const headers = new Headers();
  for (const name of ['cache-control', 'etag', 'last-modified', 'content-length', 'content-encoding', 'content-range', 'accept-ranges', 'vary']) {
    if (res.headers.has(name)) headers.set(name, res.headers.get(name));
  }
  headers.set('Content-Type', type);
  headers.set('X-Content-Type-Options', 'nosniff');
  headers.set('Access-Control-Allow-Origin', '*');
  return new Response(head ? null : res.body, { status: res.status, headers });
}

export function plain(text, status, extra) {
  const headers = new Headers({
    'Content-Type': 'text/plain; charset=utf-8',
    'Cache-Control': 'no-store',
    'X-Content-Type-Options': 'nosniff',
    'Access-Control-Allow-Origin': '*',
  });
  for (const [name, value] of Object.entries(extra || {})) headers.set(name, value);
  return new Response(text, { status, headers });
}

// mirror(context, upstream, { ttl, type }): GitHub's `upstream`, as `type`,
// from the cache while the copy there is younger than `ttl` seconds and from
// GitHub otherwise. A request with a Range header is passed to GitHub
// untouched. When GitHub does not answer, the last copy kept is served.
export async function mirror(context, upstream, { ttl, type }) {
  const { request: req, waitUntil } = context;
  if (!isFetch(req)) return plain('method not allowed\n', 405, { Allow: 'GET, HEAD' });
  if (req.headers.get('range')) {
    const up = await fetch(upstream, { headers: { Range: req.headers.get('range'), 'User-Agent': UA } });
    const headers = new Headers({ 'Cache-Control': 'no-store', 'Access-Control-Allow-Origin': '*' });
    for (const name of ['content-type', 'content-length', 'content-range', 'content-disposition', 'etag', 'last-modified', 'accept-ranges']) {
      if (up.headers.has(name)) headers.set(name, up.headers.get(name));
    }
    return new Response(req.method === 'HEAD' ? null : up.body, { status: up.status, headers });
  }

  const cache = caches.default;
  const key = new Request(req.url.split('?')[0]);
  const hit = await cache.match(key);
  const age = hit ? (Date.now() - Number(hit.headers.get('x-stored-at') || 0)) / 1000 : Infinity;
  if (hit && age <= ttl) {
    return asType(hit, type, req.method === 'HEAD');
  }

  let up = null;
  try {
    up = await fetch(upstream, { headers: { 'User-Agent': UA, Accept: '*/*' } });
    if (up.status === 404) {
      return plain(
        preferZH(req) ? `GitHub 上没有这个文件：${upstream}\n` : `File not found on GitHub: ${upstream}\n`,
        404,
      );
    }
    if (!up.ok) throw new Error(`HTTP ${up.status}`);
    const stored = new Response(up.body, { status: 200, headers: { 'Cache-Control': `public, max-age=${Math.min(ttl, 300)}` } });
    stored.headers.set('x-stored-at', String(Date.now()));
    // Kept for a day after it has gone stale: that is the copy that is
    // served while GitHub is down.
    waitUntil(cache.put(key, stored.clone(), { expirationTtl: ttl + DAY }).catch(() => {}));
    return asType(stored, type, req.method === 'HEAD');
  } catch (err) {
    if (hit) {
      const res = asType(hit, type, req.method === 'HEAD');
      res.headers.set('Cache-Control', 'public, max-age=60');
      res.headers.set('X-Hearth-Stale', 'yes');
      return res;
    }
    if (preferZH(req)) {
      return plain(
        `GitHub 没有应答（${err && err.message ? err.message : '连接失败'}），这个地址上还没有可用的副本。\n` +
          `请稍后重试，或改用 GitHub 原始地址：${upstream}\n`,
        502,
      );
    }
    return plain(
      `GitHub did not respond (${err && err.message ? err.message : 'connection failed'}), and no cached copy is available at this address.\n` +
        `Please try again later or use the original GitHub URL: ${upstream}\n`,
      502,
    );
  }
}
