// Release downloads under the addresses scripts/install.sh uses:
//
//   /releases/latest/download/<file>   the newest release
//   /releases/download/<tag>/<file>    that release
//
// Both are first answered from the snapshot, which holds the newest release
// under both of its addresses. Anything else (an older --version) is passed
// straight through from GitHub. Only Hearth's own files are passed, so the
// address cannot be used as a general GitHub proxy, and the bytes are
// GitHub's either way: nothing here differs from the release page.
import { answered, isFetch, mirror, asType, plain } from '../_lib.js';

const ORIGIN = 'https://github.com/jcstrong/hearth/releases';
const ARCHIVES = ['hearth-linux-amd64.tar.gz', 'hearth-linux-arm64.tar.gz'];
const TAG = /^v[A-Za-z0-9][A-Za-z0-9._-]*$/;

export async function onRequest(context) {
  const req = context.request;
  if (!isFetch(req)) return plain('method not allowed\n', 405, { Allow: 'GET, HEAD' });
  const parts = (context.params.path || []).filter(Boolean);
  const name = parts[2];
  let upstream = null;
  let ttl = 0;
  if (parts.length === 3 && parts[0] === 'latest' && parts[1] === 'download' && isReleaseFile(name)) {
    // The newest release changes only when one is published; five minutes of
    // cache keeps archive and checksum in step across a release.
    upstream = `${ORIGIN}/latest/download/${name}`;
    ttl = 300;
  } else if (parts.length === 3 && parts[0] === 'download' && TAG.test(parts[1]) && isReleaseFile(name)) {
    // A tagged release never changes.
    upstream = `${ORIGIN}/download/${parts[1]}/${name}`;
    ttl = 30 * 86400;
  }
  if (!upstream) {
    return plain('not found\n', 404);
  }
  const type = name.endsWith('.sha256') ? 'text/plain; charset=utf-8' : 'application/gzip';
  const asset = await answered(context);
  if (asset) return name.endsWith('.sha256') ? asType(asset, type, req.method === 'HEAD') : asset;
  return mirror(context, upstream, { ttl, type });
}

function isReleaseFile(name) {
  return ARCHIVES.some((a) => name === a || name === `${a}.sha256`);
}
