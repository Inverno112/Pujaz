import type { IncomingMessage, ServerResponse } from 'node:http';
import { Readable } from 'node:stream';
import type { ReadableStream as WebReadableStream } from 'node:stream/web';

const DEFAULT_TIMEOUT_MS = 5000;
const PREFIX = '/lotes/';

// Solo nombres simples (sin carpetas ni ".."), igual que valida el catálogo.
export const PHOTO_NAME = /^[a-z0-9-]+\.(jpg|jpeg|png|webp)$/;

// Cabeceras de la respuesta del catálogo que llegan al cliente.
const RESPONSE_HEADERS = ['content-type', 'content-length', 'cache-control', 'etag', 'last-modified'];
// Cabeceras del cliente que se pasan al catálogo para que pueda responder 304.
const REQUEST_HEADERS = ['if-none-match', 'if-modified-since'];

export interface PhotoHandlerOptions {
  timeoutMs?: number;
  fetchFn?: typeof fetch;
}

// Devuelve true si la petición era de /lotes/ y ya se respondió.
export type PhotoHandler = (req: IncomingMessage, res: ServerResponse) => boolean;

// Fotos de las piezas (/lotes/<archivo>, las rutas del campo images). No son GraphQL: se
// reenvían tal cual al catálogo (por el balanceador), con el cuerpo en streaming.
// Solo hay fotos semilla; validar fotos subidas por usuarios queda fuera de este alcance.
// catalogUrl es null con USE_MOCKS=true: los clientes falsos usan URLs completas y no hay catálogo.
export function createPhotoHandler(catalogUrl: string | null, options: PhotoHandlerOptions = {}): PhotoHandler {
  const baseUrl = catalogUrl?.replace(/\/+$/, '') ?? null;
  const timeoutMs = options.timeoutMs ?? DEFAULT_TIMEOUT_MS;
  const fetchFn = options.fetchFn ?? fetch;

  return (req, res) => {
    const path = (req.url ?? '/').split('?')[0]!;
    if (!path.startsWith(PREFIX)) return false;

    if (req.method !== 'GET' && req.method !== 'HEAD') {
      reply(res, 405, 'Método no permitido.', { allow: 'GET, HEAD' });
      return true;
    }
    const name = path.slice(PREFIX.length);
    if (!PHOTO_NAME.test(name) || !baseUrl) {
      reply(res, 404, 'No encontrado.');
      return true;
    }
    void forward(`${baseUrl}${PREFIX}${name}`, req, res, fetchFn, timeoutMs);
    return true;
  };
}

async function forward(
  url: string,
  req: IncomingMessage,
  res: ServerResponse,
  fetchFn: typeof fetch,
  timeoutMs: number,
): Promise<void> {
  // El tiempo máximo cuenta hasta tener las cabeceras; el cuerpo puede tardar más.
  // Si el cliente se va, se corta también la petición al catálogo.
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  res.once('close', () => controller.abort());

  const headers: Record<string, string> = { 'accept-encoding': 'identity' };
  for (const name of REQUEST_HEADERS) {
    const value = req.headers[name];
    if (typeof value === 'string') headers[name] = value;
  }

  let response: Response;
  try {
    response = await fetchFn(url, { method: req.method, headers, redirect: 'manual', signal: controller.signal });
  } catch (error) {
    if (!res.destroyed) {
      console.error(`[gateway] foto ${url}: el catálogo no responde (${describe(error)})`);
      reply(res, 502, 'El catálogo no responde.');
    }
    return;
  } finally {
    clearTimeout(timer);
  }

  if (response.status >= 500) {
    console.error(`[gateway] foto ${url}: el catálogo respondió ${response.status}`);
    await response.body?.cancel();
    reply(res, 502, 'El catálogo no responde.');
    return;
  }

  for (const name of RESPONSE_HEADERS) {
    const value = response.headers.get(name);
    if (value !== null) res.setHeader(name, value);
  }
  res.statusCode = response.status;
  if (!response.body || req.method === 'HEAD') {
    await response.body?.cancel();
    res.end();
    return;
  }
  Readable.fromWeb(response.body as WebReadableStream<Uint8Array>)
    .on('error', () => res.destroy())
    .pipe(res);
}

function reply(res: ServerResponse, status: number, message: string, extra: Record<string, string> = {}): void {
  res.writeHead(status, { 'content-type': 'text/plain; charset=utf-8', ...extra });
  res.end(message);
}

function describe(error: unknown): string {
  if (error instanceof Error) {
    const cause = (error as Error & { cause?: { code?: string } }).cause;
    return cause?.code ?? error.name;
  }
  return String(error);
}
