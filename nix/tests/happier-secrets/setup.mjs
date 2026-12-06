// Makes a Happier account on the self-hosted server and writes the account settings with a saved secret and a
// custom ACP backend that binds the secret to an environment variable (plan 04, ADR-0014). The app does this in
// real use; the test has no app. It uses the functions of the Happier CLI itself (dist of 0.2.24; the export names
// are pinned to this version). Environment: HAPPIER_SERVER_URL, HAPPIER_HOME_DIR, DIST, SECRET_VALUE,
// BACKEND_COMMAND. Optional SECRET_NAME: the name of the saved secret (default "test"). Optional BACKENDS_JSON: a JSON list of backend entries (id, name, title, command, args, env) in
// place of the one entry `secrettest` (VM test happier-dispatch). The script never prints the secret.
import { randomBytes } from "node:crypto";

const dist = process.env.DIST;
const server = process.env.HAPPIER_SERVER_URL;
const { default: nacl } = await import(dist + "/../node_modules/tweetnacl/nacl-fast.js");
const persistence = await import(dist + "/persistence-De0cH-x-.mjs");
const api = await import(dist + "/api-BvsjtcgS.mjs");
const readCredentials = persistence.a;
const writeCredentialsLegacy = persistence.m;
const updateAccountSettings = api.qS;
const settingsSecretsKey = api.x;
for (const [name, fn] of Object.entries({ readCredentials, writeCredentialsLegacy, updateAccountSettings, settingsSecretsKey })) {
  if (typeof fn !== "function") throw new Error(`the export of ${name} is not a function (another Happier version?)`);
}

// 1. The account: a key-challenge login with a new key pair (anonymous signup).
const seed = new Uint8Array(randomBytes(32));
const kp = nacl.sign.keyPair.fromSeed(seed);
const challenge = new Uint8Array(randomBytes(32));
const signature = nacl.sign.detached(challenge, kp.secretKey);
const b64 = (u) => Buffer.from(u).toString("base64");
const res = await fetch(server + "/v1/auth", {
  method: "POST",
  headers: { "content-type": "application/json" },
  body: JSON.stringify({ publicKey: b64(kp.publicKey), challenge: b64(challenge), signature: b64(signature) }),
});
const body = await res.json().catch(() => ({}));
if (!res.ok || !body.token) throw new Error(`POST /v1/auth: HTTP ${res.status}: ${JSON.stringify(Object.keys(body))}`);
await writeCredentialsLegacy({ secret: seed, token: body.token });
const creds = await readCredentials();
if (!creds) throw new Error("readCredentials gives nothing after the write");
console.log("account: made, credentials written");

// 2. The settings: a saved secret (encrypted as the app does it) and the custom backend `secrettest`.
const key = settingsSecretsKey(creds);
const nonce = new Uint8Array(randomBytes(24));
const boxed = nacl.secretbox(new TextEncoder().encode(process.env.SECRET_VALUE), nonce, key);
const encrypted = { t: "enc-v1", c: Buffer.concat([nonce, boxed]).toString("base64") };
const now = Date.now();
const backends = process.env.BACKENDS_JSON
  ? JSON.parse(process.env.BACKENDS_JSON).map((b) => ({ args: [], ...b, createdAt: now, updatedAt: now }))
  : [
      {
        id: "secrettest",
        name: "secrettest",
        title: "Secret test",
        command: process.env.BACKEND_COMMAND,
        args: [],
        env: { HAPPIEST_TEST: { t: "savedSecret", secretId: "s1" } },
        createdAt: now,
        updatedAt: now,
      },
    ];
await updateAccountSettings({
  credentials: creds,
  mutate: (raw) => ({
    ...raw,
    secrets: [{ id: "s1", name: process.env.SECRET_NAME || "test", encryptedValue: { _isSecretValue: true, encryptedValue: encrypted } }],
    acpCatalogSettingsV1: {
      v: 2,
      backends,
    },
  }),
});
console.log(`settings: written (saved secret s1, backends ${backends.map((b) => b.id).join(", ")})`);
process.exit(0);
