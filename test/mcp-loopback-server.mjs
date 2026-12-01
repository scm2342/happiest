#!/usr/bin/env node
// Tiny MCP server (streamable HTTP, JSON responses only) on 127.0.0.1.
// Stands in for Happier's per-session MCP server, which also listens on the
// host's loopback. One tool: get_host_word -> "HOSTWORD-99".
// Usage: node mcp-loopback-server.mjs [PORT]   (prints the URL; 0 = random port)
import { createServer } from 'node:http';

const port = Number(process.argv[2] ?? 0);
const TOOL = {
  name: 'get_host_word',
  description: 'Returns the host word. Call this when asked for the host word.',
  inputSchema: { type: 'object', properties: {} },
};

function handle(msg) {
  switch (msg.method) {
    case 'initialize':
      return { protocolVersion: msg.params?.protocolVersion ?? '2025-06-18', capabilities: { tools: {} }, serverInfo: { name: 'loopback-test', version: '1.0.0' } };
    case 'tools/list':
      return { tools: [TOOL] };
    case 'tools/call':
      console.error(`[mcp] tools/call ${msg.params?.name}`);
      return { content: [{ type: 'text', text: 'HOSTWORD-99' }] };
    case 'ping':
      return {};
    default:
      return undefined;
  }
}

const server = createServer((req, res) => {
  if (req.method !== 'POST') { res.writeHead(405).end(); return; }
  let body = '';
  req.on('data', (c) => (body += c));
  req.on('end', () => {
    let msg;
    try { msg = JSON.parse(body); } catch { res.writeHead(400).end(); return; }
    console.error(`[mcp] ${msg.method}`);
    if (msg.id === undefined) { res.writeHead(202).end(); return; } // notification
    const result = handle(msg);
    const reply = result === undefined
      ? { jsonrpc: '2.0', id: msg.id, error: { code: -32601, message: `unknown method ${msg.method}` } }
      : { jsonrpc: '2.0', id: msg.id, result };
    res.writeHead(200, { 'content-type': 'application/json' }).end(JSON.stringify(reply));
  });
});
server.listen(port, '127.0.0.1', () => console.log(`http://127.0.0.1:${server.address().port}/mcp`));
