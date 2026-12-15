import { createServer, type RequestListener, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createPhotoHandler, type PhotoHandlerOptions } from '../../src/infrastructure/http/lotes.js';

// Un JPEG mínimo: bytes que no son texto, para ver que llegan intactos.
const PHOTO = Buffer.from([0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 0x4a, 0x46, 0x49, 0x46, 0x00, 0x01, 0xff, 0xd9]);

const servers: Server[] = [];

async function listen(handler: RequestListener): Promise<string> {
  const server = createServer(handler);
  servers.push(server);
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  return `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
}

// Catálogo falso: sirve /lotes/reloj.jpg y anota lo que le llega.
function fakeCatalog(seen: string[]): RequestListener {
  return (req, res) => {
    seen.push(`${req.method} ${req.url} ${req.headers['if-none-match'] ?? ''}`.trim());
    if (req.url === '/lotes/reloj.jpg') {
      if (req.headers['if-none-match'] === '"v1"') {
        res.writeHead(304, { etag: '"v1"' });
        res.end();
        return;
      }
      res.writeHead(200, {
        'content-type': 'image/jpeg',
        'content-length': String(PHOTO.length),
        'cache-control': 'public, max-age=86400',
        etag: '"v1"',
        'last-modified': 'Mon, 14 Dec 2026 10:00:00 GMT',
        'x-interna': 'no-sale',
      });
      res.end(req.method === 'HEAD' ? undefined : PHOTO);
      return;
    }
    if (req.url === '/lotes/roto.jpg') {
      res.writeHead(500);
      res.end('boom');
      return;
    }
    res.writeHead(404, { 'content-type': 'application/json' });
    res.end('{"detail":"Foto no encontrada"}');
  };
}

// Gateway mínimo: fotos primero y, si no, lo que haría Yoga (aquí un 418 para reconocerlo).
async function gateway(catalogUrl: string | null, options?: PhotoHandlerOptions): Promise<string> {
  const servePhoto = createPhotoHandler(catalogUrl, options);
  return listen((req, res) => {
    if (servePhoto(req, res)) return;
    res.writeHead(418);
    res.end('yoga');
  });
}

afterEach(async () => {
  vi.restoreAllMocks();
  await Promise.all(servers.splice(0).map((s) => new Promise((resolve) => s.close(resolve))));
});

describe('fotos de los lotes (/lotes/<archivo>)', () => {
  it('reenvía la foto al catálogo con sus bytes y cabeceras', async () => {
    const seen: string[] = [];
    const url = await gateway(`${await listen(fakeCatalog(seen))}/`);
    const response = await fetch(`${url}/lotes/reloj.jpg?v=2`);
    expect(response.status).toBe(200);
    expect(Buffer.from(await response.arrayBuffer())).toEqual(PHOTO);
    expect(response.headers.get('content-type')).toBe('image/jpeg');
    expect(response.headers.get('content-length')).toBe(String(PHOTO.length));
    expect(response.headers.get('cache-control')).toBe('public, max-age=86400');
    expect(response.headers.get('etag')).toBe('"v1"');
    expect(response.headers.get('last-modified')).toBe('Mon, 14 Dec 2026 10:00:00 GMT');
    expect(response.headers.get('x-interna')).toBeNull();
    // La query no se reenvía: el catálogo solo ve el nombre validado.
    expect(seen).toEqual(['GET /lotes/reloj.jpg']);
  });

  it('HEAD devuelve las cabeceras sin cuerpo', async () => {
    const seen: string[] = [];
    const url = await gateway(await listen(fakeCatalog(seen)));
    const response = await fetch(`${url}/lotes/reloj.jpg`, { method: 'HEAD' });
    expect(response.status).toBe(200);
    expect(response.headers.get('content-length')).toBe(String(PHOTO.length));
    expect(await response.text()).toBe('');
    expect(seen).toEqual(['HEAD /lotes/reloj.jpg']);
  });

  it('pasa If-None-Match y devuelve el 304 del catálogo', async () => {
    const seen: string[] = [];
    const url = await gateway(await listen(fakeCatalog(seen)));
    const response = await fetch(`${url}/lotes/reloj.jpg`, { headers: { 'if-none-match': '"v1"' } });
    expect(response.status).toBe(304);
    expect(seen).toEqual(['GET /lotes/reloj.jpg "v1"']);
  });

  it('el 404 del catálogo llega como 404', async () => {
    const url = await gateway(await listen(fakeCatalog([])));
    expect((await fetch(`${url}/lotes/no-existe.jpg`)).status).toBe(404);
  });

  it('un nombre inválido da 404 sin llamar al catálogo', async () => {
    const seen: string[] = [];
    const url = await gateway(await listen(fakeCatalog(seen)));
    for (const name of ['CREDITOS.md', 'Reloj.jpg', 'reloj.gif', '..%2F..%2Fetc%2Fpasswd', 'a%2Fb.jpg', 'a/b.jpg', '']) {
      expect((await fetch(`${url}/lotes/${name}`)).status, name).toBe(404);
    }
    expect(seen).toEqual([]);
  });

  it('solo GET y HEAD', async () => {
    const url = await gateway(await listen(fakeCatalog([])));
    const response = await fetch(`${url}/lotes/reloj.jpg`, { method: 'POST', body: 'x' });
    expect(response.status).toBe(405);
    expect(response.headers.get('allow')).toBe('GET, HEAD');
  });

  it('si el catálogo falla o no responde, 502', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const url = await gateway(await listen(fakeCatalog([])));
    expect((await fetch(`${url}/lotes/roto.jpg`)).status).toBe(502);

    const down = await gateway('http://127.0.0.1:1');
    expect((await fetch(`${down}/lotes/reloj.jpg`)).status).toBe(502);

    const slow = await listen(() => {}); // nunca responde
    const late = await gateway(slow, { timeoutMs: 50 });
    expect((await fetch(`${late}/lotes/reloj.jpg`)).status).toBe(502);
  });

  it('con USE_MOCKS (sin catálogo) responde 404', async () => {
    const url = await gateway(null);
    expect((await fetch(`${url}/lotes/reloj.jpg`)).status).toBe(404);
  });

  it('lo que no es /lotes/ sigue hacia Yoga', async () => {
    const url = await gateway('http://127.0.0.1:1');
    for (const path of ['/graphql', '/lotes', '/lotesx/a.jpg', '/']) {
      expect((await fetch(`${url}${path}`)).status, path).toBe(418);
    }
  });
});
