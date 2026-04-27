// Preload with:
//   NODE_OPTIONS="--require /path/to/hooks/gemini-http-hook.cjs" gemini
//
// Sends redacted HTTP observations to CLI_SIDECAR_HOOK_URL, for example:
//   CLI_SIDECAR_HOOK_URL=http://127.0.0.1:8830/api/hooks/http
//   CLI_SIDECAR_HOOK_AUTH=<optional auth_token>

'use strict';

const http = require('node:http');
const https = require('node:https');
const diagnostics = require('node:diagnostics_channel');
const { URL } = require('node:url');

const hookURL = process.env.CLI_SIDECAR_HOOK_URL || '';
const hookAuth = process.env.CLI_SIDECAR_HOOK_AUTH || '';
const maxBodyBytes = Number.parseInt(process.env.CLI_SIDECAR_HOOK_MAX_BODY || '65536', 10);
const source = process.env.CLI_SIDECAR_HOOK_SOURCE || 'gemini-cli';

let nextID = 0;
let posting = false;

function requestID() {
  nextID += 1;
  return `${Date.now().toString(36)}-${nextID.toString(36)}`;
}

function now() {
  return new Date().toISOString();
}

function collectHeaders(headers) {
  if (!headers) return undefined;
  const out = {};
  const entries = headers instanceof Headers ? headers.entries() : Object.entries(headers);
  for (const [key, value] of entries) {
    out[key] = value;
  }
  return out;
}

function bodyPreview(body) {
  if (body == null) return { body: '', truncated: false };
  if (typeof body === 'string') return truncate(body);
  if (Buffer.isBuffer(body)) return truncate(body.toString('utf8'));
  if (body instanceof URLSearchParams) return truncate(body.toString());
  if (typeof body === 'object' && typeof body.toString === 'function' && body.constructor?.name !== 'ReadableStream') {
    const text = body.toString();
    if (text !== '[object Object]') return truncate(text);
  }
  return { body: `<${body.constructor?.name || typeof body}>`, truncated: false };
}

function truncate(text) {
  if (typeof text !== 'string') text = String(text);
  const bytes = Buffer.byteLength(text);
  if (bytes <= maxBodyBytes) return { body: text, truncated: false };
  return {
    body: Buffer.from(text).subarray(0, maxBodyBytes).toString('utf8'),
    truncated: true,
  };
}

function normalizeURL(input, options) {
  try {
    if (typeof input === 'string') return input;
    if (input instanceof URL) return input.toString();
    if (input?.url) return input.url;
    if (input?.href) return input.href;
    if (options) {
      const protocol = options.protocol || 'http:';
      const host = options.hostname || options.host || 'localhost';
      const path = options.path || '/';
      return `${protocol}//${host}${path}`;
    }
  } catch {
    // fall through
  }
  return String(input);
}

function shouldSkip(url) {
  if (!hookURL || !url) return true;
  try {
    return new URL(url).origin === new URL(hookURL).origin && new URL(url).pathname === new URL(hookURL).pathname;
  } catch {
    return false;
  }
}

function send(event) {
  if (!hookURL || posting) return;
  posting = true;
  try {
    const payload = JSON.stringify({
      time: now(),
      source,
      ...event,
    });
    const url = new URL(hookURL);
    const client = url.protocol === 'https:' ? https : http;
    const req = client.request({
      method: 'POST',
      protocol: url.protocol,
      hostname: url.hostname,
      port: url.port,
      path: `${url.pathname}${url.search}`,
      headers: {
        'content-type': 'application/json',
        'content-length': Buffer.byteLength(payload),
        ...(hookAuth ? { authorization: `Bearer ${hookAuth}` } : {}),
      },
    });
    req.on('error', () => {});
    req.end(payload);
  } catch {
    // Hooks must never break the wrapped process.
  } finally {
    posting = false;
  }
}

function hookFetch() {
  if (typeof globalThis.fetch !== 'function') return;
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async function hookedFetch(input, init = {}) {
    const id = requestID();
    const url = normalizeURL(input);
    const method = init?.method || input?.method || 'GET';
    if (!shouldSkip(url)) {
      const preview = bodyPreview(init?.body);
      send({
        layer: 'fetch',
        phase: 'request',
        request_id: id,
        method,
        url,
        headers: collectHeaders(init?.headers || input?.headers),
        body: preview.body,
        truncated: preview.truncated,
      });
    }
    try {
      const response = await originalFetch.apply(this, arguments);
      if (!shouldSkip(url)) {
        send({
          layer: 'fetch',
          phase: 'response',
          request_id: id,
          method,
          url,
          status: response.status,
          headers: collectHeaders(response.headers),
        });
        response.clone().text().then((text) => {
          const preview = truncate(text);
          send({
            layer: 'fetch',
            phase: 'response_body',
            request_id: id,
            method,
            url,
            status: response.status,
            body: preview.body,
            truncated: preview.truncated,
          });
        }).catch(() => {});
      }
      return response;
    } catch (error) {
      if (!shouldSkip(url)) {
        send({
          layer: 'fetch',
          phase: 'error',
          request_id: id,
          method,
          url,
          error: error?.message || String(error),
        });
      }
      throw error;
    }
  };
}

function hookRequestModule(moduleName, mod) {
  const originalRequest = mod.request;
  mod.request = function hookedRequest(input, options, callback) {
    const id = requestID();
    const url = normalizeURL(input, typeof options === 'object' ? options : undefined);
    const opts = typeof options === 'object' ? options : {};
    const method = opts.method || input?.method || 'GET';
    const req = originalRequest.apply(this, arguments);
    const chunks = [];

    if (!shouldSkip(url)) {
      send({
        layer: moduleName,
        phase: 'request',
        request_id: id,
        method,
        url,
        headers: collectHeaders(opts.headers || input?.headers),
      });
    }

    const originalWrite = req.write;
    req.write = function hookedWrite(chunk, encoding, cb) {
      if (chunk && !shouldSkip(url)) chunks.push(Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk, encoding));
      return originalWrite.apply(this, arguments);
    };
    const originalEnd = req.end;
    req.end = function hookedEnd(chunk, encoding, cb) {
      if (chunk && !shouldSkip(url)) chunks.push(Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk, encoding));
      if (!shouldSkip(url) && chunks.length) {
        const preview = truncate(Buffer.concat(chunks).toString('utf8'));
        send({
          layer: moduleName,
          phase: 'request_body',
          request_id: id,
          method,
          url,
          body: preview.body,
          truncated: preview.truncated,
        });
      }
      return originalEnd.apply(this, arguments);
    };

    req.on('response', (res) => {
      if (shouldSkip(url)) return;
      send({
        layer: moduleName,
        phase: 'response',
        request_id: id,
        method,
        url,
        status: res.statusCode,
        headers: collectHeaders(res.headers),
      });
      const resChunks = [];
      res.on('data', (chunk) => {
        if (Buffer.concat(resChunks).length < maxBodyBytes) resChunks.push(Buffer.from(chunk));
      });
      res.on('end', () => {
        const preview = truncate(Buffer.concat(resChunks).toString('utf8'));
        send({
          layer: moduleName,
          phase: 'response_body',
          request_id: id,
          method,
          url,
          status: res.statusCode,
          body: preview.body,
          truncated: preview.truncated,
        });
      });
    });
    req.on('error', (error) => {
      if (shouldSkip(url)) return;
      send({
        layer: moduleName,
        phase: 'error',
        request_id: id,
        method,
        url,
        error: error?.message || String(error),
      });
    });
    return req;
  };
}

function hookUndiciDiagnostics() {
  for (const name of [
    'undici:request:create',
    'undici:request:headers',
    'undici:request:trailers',
    'undici:request:error',
    'undici:client:sendHeaders',
  ]) {
    try {
      diagnostics.channel(name).subscribe((message) => {
        const request = message?.request;
        const url = request?.origin && request?.path ? `${request.origin}${request.path}` : '';
        if (shouldSkip(url)) return;
        send({
          layer: 'undici',
          phase: name.split(':').at(-1),
          request_id: request?.id ? String(request.id) : undefined,
          method: request?.method,
          url,
          status: message?.response?.statusCode,
          error: message?.error?.message,
        });
      });
    } catch {
      // ignore diagnostics channel differences across Node versions
    }
  }
}

hookFetch();
hookRequestModule('http', http);
hookRequestModule('https', https);
hookUndiciDiagnostics();

process.emitWarning?.('cli-sidecar Gemini HTTP hook loaded', { code: 'CLI_SIDECAR_HOOK' });
