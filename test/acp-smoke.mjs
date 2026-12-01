#!/usr/bin/env node
// Minimal ACP client for smoke tests. Speaks newline-delimited JSON-RPC over
// the child's stdin/stdout, like Happier's custom ACP runtime does.
//
// Usage:
//   node acp-smoke.mjs --cwd DIR [--load SESSION_ID] [--mcp-http NAME=URL]...
//                      [--allow] --prompt TEXT [--prompt TEXT]... -- COMMAND [ARGS...]
//
// Prints one JSON summary line at the end (sessionId, replies, tool calls,
// permission requests, stop reasons, timings). Exit code 0 = every prompt ended
// with stopReason "end_turn".
import { spawn } from 'node:child_process';
import { createInterface } from 'node:readline';

const argv = process.argv.slice(2);
const sep = argv.indexOf('--');
if (sep < 0) { console.error('missing -- COMMAND'); process.exit(2); }
const opts = { prompts: [], mcp: [], allow: false, load: null, cwd: process.cwd(), timeoutMs: 600000 };
for (let i = 0; i < sep; i++) {
  const a = argv[i];
  if (a === '--cwd') opts.cwd = argv[++i];
  else if (a === '--load') opts.load = argv[++i];
  else if (a === '--prompt') opts.prompts.push(argv[++i]);
  else if (a === '--allow') opts.allow = true;
  else if (a === '--timeout-ms') opts.timeoutMs = Number(argv[++i]);
  else if (a === '--mcp-http') { const [name, url] = argv[++i].split(/=(.*)/s); opts.mcp.push({ type: 'http', name, url, headers: [] }); }
  else { console.error(`unknown option ${a}`); process.exit(2); }
}
const [cmd, ...cmdArgs] = argv.slice(sep + 1);
const t0 = performance.now();
const ms = () => Math.round(performance.now() - t0);

const child = spawn(cmd, cmdArgs, { cwd: opts.cwd, stdio: ['pipe', 'pipe', 'inherit'] });
const summary = { cmd: [cmd, ...cmdArgs].join(' '), cwd: opts.cwd, events: [], replies: [], toolCalls: [], permissionRequests: [], stopReasons: [] };
let nextId = 1;
const pending = new Map();
let currentReply = '';

function send(msg) { child.stdin.write(JSON.stringify({ jsonrpc: '2.0', ...msg }) + '\n'); }
function request(method, params) {
  if (exited) return Promise.reject(new Error(`${method}: agent is gone`));
  const id = nextId++;
  send({ id, method, params });
  return new Promise((resolve, reject) => pending.set(id, { resolve, reject, method }));
}

createInterface({ input: child.stdout }).on('line', (line) => {
  let msg;
  try { msg = JSON.parse(line); } catch { summary.events.push({ t: ms(), nonJson: line.slice(0, 200) }); return; }
  if (msg.id !== undefined && msg.method === undefined) {           // response to us
    const p = pending.get(msg.id); pending.delete(msg.id);
    if (!p) return;
    msg.error ? p.reject(Object.assign(new Error(`${p.method}: ${msg.error.message}`), { rpc: msg.error })) : p.resolve(msg.result);
    return;
  }
  if (msg.method === 'session/update') {
    const u = msg.params.update;
    if (u.sessionUpdate === 'agent_message_chunk' && u.content?.type === 'text') currentReply += u.content.text;
    else if (u.sessionUpdate === 'tool_call') summary.toolCalls.push({ t: ms(), title: u.title, kind: u.kind, status: u.status });
    return;
  }
  if (msg.method === 'session/request_permission') {                // agent -> client request
    const options = msg.params.options ?? [];
    const pick = options.find((o) => (opts.allow ? o.kind?.startsWith('allow') : o.kind?.startsWith('reject')));
    summary.permissionRequests.push({ t: ms(), tool: msg.params.toolCall?.title, answered: pick?.kind ?? 'cancelled' });
    send({ id: msg.id, result: { outcome: pick ? { outcome: 'selected', optionId: pick.optionId } : { outcome: 'cancelled' } } });
    return;
  }
  if (msg.id !== undefined) {                                       // other agent -> client requests: refuse
    send({ id: msg.id, error: { code: -32601, message: `client does not implement ${msg.method}` } });
    summary.events.push({ t: ms(), refusedClientMethod: msg.method });
  }
});

const timer = setTimeout(() => { summary.error = `timeout after ${opts.timeoutMs} ms`; finish(1); }, opts.timeoutMs);
// An agent that exits (or cannot start) fails the open requests at once, instead of a wait for the timeout.
let exited = false;
function agentGone(reason) {
  exited = true;
  for (const [id, p] of pending) { pending.delete(id); p.reject(new Error(`${p.method}: ${reason}`)); }
}
child.on('exit', (code, sig) => {
  summary.events.push({ t: ms(), childExit: code, signal: sig });
  agentGone(`agent exited (code ${code}, signal ${sig}) before the answer`);
});
child.on('error', (e) => { summary.events.push({ t: ms(), spawnError: e.message }); agentGone(`agent did not start: ${e.message}`); });

function finish(code) {
  clearTimeout(timer);
  summary.totalMs = ms();
  console.log(JSON.stringify(summary, null, 2));
  if (exited) process.exit(code);
  child.stdin.end();
  const killer = setTimeout(() => child.kill('SIGKILL'), 3000);
  child.on('exit', () => { clearTimeout(killer); process.exit(code); });
  child.kill('SIGTERM');
}

try {
  const init = await request('initialize', {
    protocolVersion: 1,
    clientCapabilities: { fs: { readTextFile: false, writeTextFile: false }, terminal: false },
  });
  summary.initializeMs = ms();
  summary.agentInfo = init.agentInfo;
  summary.loadSession = init.agentCapabilities?.loadSession ?? false;
  summary.mcpCapabilities = init.agentCapabilities?.mcpCapabilities;
  summary.authMethods = (init.authMethods ?? []).map((m) => m.id);

  let sessionId;
  if (opts.load) {
    await request('session/load', { sessionId: opts.load, cwd: opts.cwd, mcpServers: opts.mcp });
    sessionId = opts.load;
    summary.loaded = true;
  } else {
    const s = await request('session/new', { cwd: opts.cwd, mcpServers: opts.mcp });
    sessionId = s.sessionId;
  }
  summary.sessionId = sessionId;
  summary.sessionReadyMs = ms();

  for (const text of opts.prompts) {
    currentReply = '';
    const r = await request('session/prompt', { sessionId, prompt: [{ type: 'text', text }] });
    summary.stopReasons.push(r.stopReason);
    summary.replies.push(currentReply);
  }
  finish(summary.stopReasons.every((s) => s === 'end_turn') ? 0 : 1);
} catch (e) {
  summary.error = e.message;
  summary.rpcError = e.rpc;
  finish(1);
}
