import { createReadStream, statSync } from 'node:fs';
import { createServer, type ServerResponse } from 'node:http';
import { extname, join, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';

export interface RunningStaticSite {
  /** Absolute URL of the site root, always ending in `/` (e.g. `http://127.0.0.1:PORT/cockpit-board/`). */
  baseUrl: string;
  close: () => Promise<void>;
}

const siteRoot = resolve(fileURLToPath(new URL('../../site/', import.meta.url)));

const contentTypes: Record<string, string> = {
  '.html': 'text/html; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.ico': 'image/x-icon',
  '.txt': 'text/plain; charset=utf-8',
};

type Resolved = { kind: 'file'; path: string } | { kind: 'directory-without-slash' } | { kind: 'missing' };

function resolveInSite(relativePath: string): Resolved {
  const candidate = resolve(siteRoot, `.${sep}${decodeURIComponent(relativePath)}`);
  if (candidate !== siteRoot && !candidate.startsWith(siteRoot + sep)) {
    return { kind: 'missing' };
  }
  try {
    const stats = statSync(candidate);
    if (stats.isFile()) {
      return { kind: 'file', path: candidate };
    }
    if (!stats.isDirectory()) {
      return { kind: 'missing' };
    }
    if (relativePath !== '' && !relativePath.endsWith('/')) {
      return { kind: 'directory-without-slash' };
    }
    const index = join(candidate, 'index.html');
    return statSync(index).isFile() ? { kind: 'file', path: index } : { kind: 'missing' };
  } catch {
    return { kind: 'missing' };
  }
}

function notFound(res: ServerResponse): void {
  res.writeHead(404, { 'Content-Type': 'text/plain; charset=utf-8' });
  res.end('Not found');
}

/**
 * Serves `site/` the way GitHub Pages would, mounted at `basePath` (`/` or `/cockpit-board/`).
 * Any path outside `basePath` answers 404, so an absolute path (e.g. `/img/x.png`)
 * breaks under the subpath exactly as it would in production.
 */
export async function startStaticSite(basePath: '/' | '/cockpit-board/'): Promise<RunningStaticSite> {
  const server = createServer((req, res) => {
    const { pathname } = new URL(req.url ?? '/', 'http://localhost');

    if (basePath !== '/' && pathname === basePath.slice(0, -1)) {
      res.writeHead(301, { Location: basePath });
      res.end();
      return;
    }
    if (!pathname.startsWith(basePath)) {
      notFound(res);
      return;
    }

    const resolved = resolveInSite(pathname.slice(basePath.length));
    if (resolved.kind === 'directory-without-slash') {
      res.writeHead(301, { Location: `${pathname}/` });
      res.end();
      return;
    }
    if (resolved.kind === 'missing') {
      notFound(res);
      return;
    }

    res.writeHead(200, {
      'Content-Type': contentTypes[extname(resolved.path).toLowerCase()] ?? 'application/octet-stream',
      'Cache-Control': 'no-store',
    });
    createReadStream(resolved.path).pipe(res);
  });

  await new Promise<void>((resolveListen, rejectListen) => {
    server.once('error', rejectListen);
    server.listen(0, '127.0.0.1', () => resolveListen());
  });
  const address = server.address();
  if (!address || typeof address === 'string') {
    server.close();
    throw new Error('falha ao abrir o servidor estático do site');
  }

  return {
    baseUrl: `http://127.0.0.1:${address.port}${basePath}`,
    close: () =>
      new Promise<void>((resolveClose) => {
        server.closeAllConnections();
        server.close(() => resolveClose());
      }),
  };
}
