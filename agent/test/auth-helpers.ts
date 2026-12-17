/**
 * Shared helpers for the B07 auth/management tests. Not a test file itself
 * (no `.test.ts` suffix), so `node --test` never executes it.
 *
 * Signs delegation tokens with the exact B02 §2 wire layout (matching the Go
 * gateway `tokens.go` signer), builds trusted gateway headers, and provides
 * tiny raw-HTTP/SSE clients for the private management server.
 */
import { createHmac } from 'node:crypto';
import {
  request as httpRequest,
  type ClientRequest,
  type IncomingHttpHeaders,
  type IncomingMessage,
  type Server,
} from 'node:http';
import type { AddressInfo } from 'node:net';

export const TEST_DELEGATION_KEY = 'b07-test-delegation-key-0123456789';
export const TEST_NOW = new Date('2026-12-17T12:00:00.000Z');
export const TEST_NOW_SECONDS = Math.floor(TEST_NOW.getTime() / 1000);

export const HEADER_CONTRACT = 'X-Bashart-Agent-Contract-Version';
export const HEADER_USER = 'X-Bashart-Agent-User-ID';
export const HEADER_SESSION = 'X-Bashart-Agent-Session-ID';
export const HEADER_DELEGATION = 'X-Bashart-Agent-Delegation';
export const HEADER_REQUEST_ID = 'X-Bashart-Agent-Request-ID';
export const HEADER_APPROVAL_CREDENTIAL = 'X-Bashart-Agent-Approval-Credential';

export function base64url(value: string | Buffer): string {
  return Buffer.from(value).toString('base64url');
}

/** Sign arbitrary header/payload objects with the given key (for negative tests). */
export function signTokenParts(header: unknown, payload: unknown, key: string = TEST_DELEGATION_KEY): string {
  const headerPart = base64url(JSON.stringify(header));
  const payloadPart = base64url(JSON.stringify(payload));
  const signature = createHmac('sha256', Buffer.from(key, 'utf8'))
    .update(`${headerPart}.${payloadPart}`)
    .digest('base64url');
  return `${headerPart}.${payloadPart}.${signature}`;
}

export interface DelegationTokenOptions {
  key?: string;
  sub?: string;
  sid?: string;
  iat?: number;
  exp?: number;
  includeSid?: boolean;
}

/** Sign a valid `AgentDelegation` v1 token in the exact Go gateway field order. */
export function signDelegationToken(options: DelegationTokenOptions = {}): string {
  const header = { alg: 'HS256', typ: 'AgentDelegation', v: 1 };
  const sub = options.sub ?? 'alice';
  const payload: Record<string, unknown> = { v: 1, aud: 'agent-worker', sub };
  if (options.sid !== undefined) payload['sid'] = options.sid;
  payload['scope'] = 'agent';
  payload['iat'] = options.iat ?? TEST_NOW_SECONDS;
  payload['exp'] = options.exp ?? TEST_NOW_SECONDS + 3600;
  return signTokenParts(header, payload, options.key ?? TEST_DELEGATION_KEY);
}

export interface GatewayHeaderOptions extends DelegationTokenOptions {
  /** Trusted user header value; defaults to `sub`. Empty string omits it. */
  user?: string;
  /** Contract version header; `null` omits it. Default "1". */
  version?: string | null;
  sessionId?: string;
  requestId?: string;
  credential?: string;
  /** Raw token override; `null` omits the delegation header. */
  token?: string | null;
  extra?: Record<string, string>;
}

/** Trusted headers the Go gateway adds to a private Node management request. */
export function gatewayHeaders(options: GatewayHeaderOptions = {}): Record<string, string> {
  const sub = options.sub ?? 'alice';
  const token =
    options.token === undefined ? signDelegationToken(options) : options.token;
  const headers: Record<string, string> = {};
  if (options.version !== null) headers[HEADER_CONTRACT] = options.version ?? '1';
  const user = options.user === undefined ? sub : options.user;
  if (user !== '') headers[HEADER_USER] = user;
  if (token !== null && token !== '') headers[HEADER_DELEGATION] = token;
  if (options.sid !== undefined) headers[HEADER_SESSION] = options.sid;
  else if (options.sessionId !== undefined) headers[HEADER_SESSION] = options.sessionId;
  if (options.requestId !== undefined) headers[HEADER_REQUEST_ID] = options.requestId;
  if (options.credential !== undefined) headers[HEADER_APPROVAL_CREDENTIAL] = options.credential;
  if (options.extra) Object.assign(headers, options.extra);
  return headers;
}

export function listen(server: Server): Promise<number> {
  return new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', () => {
      server.removeListener('error', reject);
      resolve((server.address() as AddressInfo).port);
    });
  });
}

export function closeServer(server: Server): Promise<void> {
  return new Promise((resolve) => {
    if (!server.listening) {
      resolve();
      return;
    }
    server.close(() => resolve());
    server.closeAllConnections?.();
  });
}

export interface HttpCallOptions {
  method?: string;
  path: string;
  headers?: Record<string, string>;
  body?: string;
}

export interface HttpCallResult {
  status: number;
  headers: IncomingHttpHeaders;
  body: string;
}

/** One-shot raw HTTP request for assertions on status, headers and exact body text. */
export function httpCall(port: number, options: HttpCallOptions): Promise<HttpCallResult> {
  return new Promise((resolve, reject) => {
    const headers: Record<string, string> = { ...(options.headers ?? {}) };
    if (options.body !== undefined && !Object.keys(headers).some((key) => key.toLowerCase() === 'content-length')) {
      headers['content-length'] = String(Buffer.byteLength(options.body, 'utf8'));
    }
    const req = httpRequest(
      {
        host: '127.0.0.1',
        port,
        method: options.method ?? 'GET',
        path: options.path,
        headers,
      },
      (res) => {
        const chunks: Buffer[] = [];
        res.on('data', (chunk: Buffer) => chunks.push(chunk));
        res.on('end', () => {
          resolve({
            status: res.statusCode ?? 0,
            headers: res.headers,
            body: Buffer.concat(chunks).toString('utf8'),
          });
        });
        res.on('error', reject);
      },
    );
    req.on('error', reject);
    if (options.body !== undefined) req.write(options.body);
    req.end();
  });
}

export interface OpenStreamOptions {
  path: string;
  headers?: Record<string, string>;
  method?: string;
}

export interface OpenStream {
  req: ClientRequest;
  res: IncomingMessage;
  status: number;
  headers: IncomingHttpHeaders;
  /** Text received so far. */
  read(): string;
  /** Resolve once accumulated text satisfies `predicate`. */
  waitFor(predicate: (text: string) => boolean, timeoutMs?: number): Promise<string>;
  /** Resolve when the server ends the response; rejects on timeout. */
  waitEnd(timeoutMs?: number): Promise<string>;
  /** Abort from the client side (connection destroyed). */
  abort(): void;
}

/** Open a streaming (SSE) request and resolve as soon as response headers arrive. */
export function openStream(port: number, options: OpenStreamOptions): Promise<OpenStream> {
  return new Promise((resolve, reject) => {
    const req = httpRequest(
      {
        host: '127.0.0.1',
        port,
        method: options.method ?? 'GET',
        path: options.path,
        headers: options.headers,
      },
      (res) => {
        let text = '';
        let ended = false;
        const chunkWaiters: Array<{ predicate: (text: string) => boolean; resolve: (text: string) => void }> = [];
        const endWaiters: Array<(text: string) => void> = [];
        const notifyChunks = (): void => {
          for (let i = chunkWaiters.length - 1; i >= 0; i -= 1) {
            const waiter = chunkWaiters[i]!;
            if (waiter.predicate(text)) {
              chunkWaiters.splice(i, 1);
              waiter.resolve(text);
            }
          }
        };
        const finish = (): void => {
          if (ended) return;
          ended = true;
          for (const waiter of chunkWaiters.splice(0)) waiter.resolve(text);
          for (const waiter of endWaiters.splice(0)) waiter(text);
        };
        res.setEncoding('utf8');
        res.on('data', (chunk: string) => {
          text += chunk;
          notifyChunks();
        });
        res.on('end', finish);
        res.on('close', finish);
        res.on('error', finish);

        const stream: OpenStream = {
          req,
          res,
          status: res.statusCode ?? 0,
          headers: res.headers,
          read: () => text,
          waitFor: (predicate, timeoutMs = 5000) => {
            if (predicate(text)) return Promise.resolve(text);
            return new Promise((resolveWait, rejectWait) => {
              const waiter = {
                predicate,
                resolve: (value: string) => {
                  clearTimeout(timer);
                  resolveWait(value);
                },
              };
              const timer = setTimeout(() => {
                const index = chunkWaiters.indexOf(waiter);
                if (index >= 0) chunkWaiters.splice(index, 1);
                rejectWait(new Error(`timed out waiting for stream condition; received ${JSON.stringify(text.slice(-500))}`));
              }, timeoutMs);
              chunkWaiters.push(waiter);
            });
          },
          waitEnd: (timeoutMs = 5000) => {
            if (ended) return Promise.resolve(text);
            return new Promise((resolveWait, rejectWait) => {
              const timer = setTimeout(() => {
                rejectWait(new Error(`timed out waiting for stream end; received ${JSON.stringify(text.slice(-500))}`));
              }, timeoutMs);
              endWaiters.push((value) => {
                clearTimeout(timer);
                resolveWait(value);
              });
            });
          },
          abort: () => {
            req.destroy();
            res.destroy();
          },
        };
        resolve(stream);
      },
    );
    req.on('error', reject);
    req.end();
  });
}

export interface SseFrame {
  id?: string;
  event: string;
  /** Parsed JSON data (falls back to the raw string when not JSON). */
  data: unknown;
  rawData: string;
}

/** Split accumulated SSE text into frames (`id:` optional, `event:`, `data:`). */
export function parseSseFrames(text: string): SseFrame[] {
  const frames: SseFrame[] = [];
  for (const block of text.split('\n\n')) {
    if (block.trim() === '') continue;
    let id: string | undefined;
    let event = '';
    let rawData = '';
    for (const line of block.split('\n')) {
      if (line.startsWith('id: ')) id = line.slice(4);
      else if (line.startsWith('event: ')) event = line.slice(7);
      else if (line.startsWith('data: ')) rawData = line.slice(6);
    }
    if (event === '' && rawData === '') continue;
    let data: unknown = rawData;
    try {
      data = JSON.parse(rawData);
    } catch {
      // Leave raw text for diagnostics.
    }
    frames.push(id === undefined ? { event, data, rawData } : { id, event, data, rawData });
  }
  return frames;
}

export function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}
