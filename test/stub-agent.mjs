#!/usr/bin/env node
// A stub ACP agent for the VM tests (plan 03, level "VM"). It has no model: each prompt is a command, and the reply
// is the result. Thus, a test can examine the sandbox from the inside without network access and without Claude.
//
// Commands (the text of a prompt):
//   echo TEXT        -> TEXT
//   read PATH        -> the content of the file, or ERR:<code>
//   write PATH TEXT  -> OK, or ERR:<code>
//   ls PATH          -> the names, or ERR:<code>
//   kernel           -> the content of /proc/version
//   id               -> <uid>:<gid>
//   env NAME         -> the value, or UNSET
//   mcp NAME         -> the result of the tool get_host_word of the MCP server NAME (HTTP), or ERR:<message>
//   history          -> the earlier prompts of this session, separated by " | "
//
// The sessions are kept in $CLAUDE_CONFIG_DIR/stub-sessions/<id>.json, as Claude Code keeps its sessions in its
// configuration directory. Thus, session/load in a new container works only with the same configuration directory.
// The agent stops when stdin closes, as claude-agent-acp does.
import { createInterface } from 'node:readline';
import { randomUUID } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';

const dir = path.join(process.env.CLAUDE_CONFIG_DIR ?? '/tmp', 'stub-sessions');
const sessions = new Map(); // id -> { mcp: [...], history: [...] }

const send = (msg) => process.stdout.write(JSON.stringify({ jsonrpc: '2.0', ...msg }) + '\n');
const save = (id) => {
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, `${id}.json`), JSON.stringify({ history: sessions.get(id).history }));
};
const err = (e) => `ERR:${e.code ?? e.message}`;

async function callMcp(server) {
  const post = async (id, method, params) => {
    const r = await fetch(server.url, {
      method: 'POST',
      headers: { 'content-type': 'application/json', accept: 'application/json, text/event-stream' },
      body: JSON.stringify({ jsonrpc: '2.0', id, method, params }),
      signal: AbortSignal.timeout(10000),
    });
    return r.json();
  };
  await post(1, 'initialize', { protocolVersion: '2025-06-18', capabilities: {}, clientInfo: { name: 'stub', version: '1' } });
  const r = await post(2, 'tools/call', { name: 'get_host_word', arguments: {} });
  return r.result.content[0].text;
}

async function run(session, text) {
  const [cmd, ...rest] = text.trim().split(' ');
  const arg = rest.join(' ');
  try {
    switch (cmd) {
      case 'echo': return arg;
      case 'read': return fs.readFileSync(arg, 'utf8').trim();
      case 'write': { const [p, ...t] = rest; fs.writeFileSync(p, t.join(' ')); return 'OK'; }
      case 'ls': return fs.readdirSync(arg).sort().join(' ');
      case 'kernel': return fs.readFileSync('/proc/version', 'utf8').trim();
      case 'id': return `${process.getuid()}:${process.getgid()}`;
      case 'env': return process.env[arg] ?? 'UNSET';
      case 'history': return session.history.slice(0, -1).join(' | ');
      case 'mcp': {
        const server = session.mcp.find((s) => s.name === arg);
        return server ? await callMcp(server) : 'ERR:no such server';
      }
      default: return `ERR:unknown command ${cmd}`;
    }
  } catch (e) {
    return err(e);
  }
}

async function handle(msg) {
  const { id, method, params } = msg;
  switch (method) {
    case 'initialize':
      return send({ id, result: { protocolVersion: 1, agentInfo: { name: 'stub-agent', version: '1' },
        agentCapabilities: { loadSession: true, mcpCapabilities: { http: true, sse: false } }, authMethods: [] } });
    case 'session/new': {
      const sid = randomUUID();
      sessions.set(sid, { mcp: params.mcpServers ?? [], history: [] });
      save(sid);
      return send({ id, result: { sessionId: sid } });
    }
    case 'session/load': {
      try {
        const stored = JSON.parse(fs.readFileSync(path.join(dir, `${params.sessionId}.json`), 'utf8'));
        sessions.set(params.sessionId, { mcp: params.mcpServers ?? [], history: stored.history });
        return send({ id, result: {} });
      } catch (e) {
        return send({ id, error: { code: -32002, message: `session not found: ${err(e)}` } });
      }
    }
    case 'session/prompt': {
      const session = sessions.get(params.sessionId);
      if (!session) return send({ id, error: { code: -32002, message: 'unknown session' } });
      const text = params.prompt.filter((p) => p.type === 'text').map((p) => p.text).join('');
      session.history.push(text);
      save(params.sessionId);
      const reply = await run(session, text);
      send({ method: 'session/update', params: { sessionId: params.sessionId,
        update: { sessionUpdate: 'agent_message_chunk', content: { type: 'text', text: reply } } } });
      return send({ id, result: { stopReason: 'end_turn' } });
    }
    default:
      if (id !== undefined) send({ id, error: { code: -32601, message: `unknown method ${method}` } });
  }
}

const rl = createInterface({ input: process.stdin });
rl.on('line', (line) => { if (line.trim()) handle(JSON.parse(line)); });
rl.on('close', () => process.exit(0));
