// Minimal real-browser check for the shapeable whiteboard (Excalidraw fork + desk API).
// PLAYWRIGHT_MODULE=/path/to/playwright/index.mjs WHITEBOARD_BIN=/path/to/whiteboard node browser-test.mjs
// CHROMIUM_PATH may select an existing browser. Fulfills tests/collaboration-e2e/run.py:
// starts the built server, loads /whiteboard/ in Chromium, exercises the desk API via browser fetch,
// writes the barrier .ready marker via hold(), and stays alive until run.py releases it.
import assert from 'node:assert/strict';
import { mkdtemp, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { spawn } from 'node:child_process';
import { hold } from '../../tests/collaboration-e2e/barrier.mjs';
const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || 'playwright');

async function startServer(dir, prefix) {
  const proc = spawn(process.env.WHITEBOARD_BIN || '', ['-data', dir, '-addr', '127.0.0.1:0', '-prefix', prefix], { stdio: ['ignore', 'pipe', 'pipe'] });
  let output = '';
  proc.stdout.on('data', d => output += d);
  proc.stderr.on('data', d => output += d);
  for (let i = 0; i < 100 && !output.includes('Whiteboard listening on'); i++) await new Promise(r => setTimeout(r, 100));
  const m = output.match(/Whiteboard listening on (http:\/\/[^\s]+)/);
  assert.ok(m, 'whiteboard not listening; run: build the server with Go 1.27+ then set WHITEBOARD_BIN to the built binary; output: ' + output);
  return { proc, origin: new URL(m[1]).origin };
}

async function stopServer(proc) {
  try { proc.kill('SIGTERM'); } catch {}
  await new Promise(r => proc.once('exit', r));
}

const dir = await mkdtemp(join(tmpdir(), 'whiteboard-browser-'));
let browser, server;
try {
  server = await startServer(dir, '/whiteboard');
  browser = await chromium.launch({ headless: true, executablePath: process.env.CHROMIUM_PATH || undefined });
  const page = await browser.newPage();
  await page.goto(server.origin + '/whiteboard/', { waitUntil: 'domcontentloaded' });
  await page.waitForLoadState('domcontentloaded');
  const created = await page.evaluate(async () => {
    const r = await fetch('/whiteboard/api/action', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'add', id: 'e2e', body: 'hello' }) });
    if (!r.ok) throw new Error('add failed ' + r.status + ' ' + (await r.text()));
    return await r.json();
  });
  assert.equal(created.id, 'e2e');
  const state = await page.evaluate(async () => {
    const r = await fetch('/whiteboard/api/state?id=e2e');
    if (!r.ok) throw new Error('state ' + r.status);
    return await r.json();
  });
  assert.equal(state.id, 'e2e');
  assert.deepEqual(state.notes, ['hello']);
  await hold('whiteboard', server.origin, '/whiteboard/api/state?id=e2e');
  console.log('PASS: whiteboard minimal browser check, desk board add/state via browser, prefix /whiteboard');
} finally {
  if (browser) try { await browser.close(); } catch {}
  if (server?.proc && !server.proc.killed && server.proc.exitCode === null) try { await stopServer(server.proc); } catch {}
  await rm(dir, { recursive: true, force: true });
}
