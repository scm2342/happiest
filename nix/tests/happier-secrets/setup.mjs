// Makes a Happier account on the self-hosted server and writes the account settings with a saved secret and a
// custom ACP backend that binds the secret to an environment variable (plan 04, ADR-0014). The app does this in
// real use; the test has no app. It uses the functions of the Happier CLI itself (found by their names in the
// source, refer to happierChunk). Environment: HAPPIER_SERVER_URL, HAPPIER_HOME_DIR, DIST, SECRET_VALUE,
// BACKEND_COMMAND. Optional SECRET_NAME: the name of the saved secret (default "test"). Optional BACKENDS_JSON: a JSON list of backend entries (id, name, title, command, args, env) in
// place of the one entry `secrettest` (VM test happier-dispatch). The script never prints the secret.
import { randomBytes } from "node:crypto";
import { readdirSync, readFileSync } from "node:fs";

const dist = process.env.DIST;
const server = process.env.HAPPIER_SERVER_URL;
const { default: nacl } = await import(dist + "/../node_modules/tweetnacl/nacl-fast.js");
// The files of the Happier CLI have a hash in their name, and their exports have short names that change with each
// version ("readCredentials as a"). Thus the file is found by its prefix, and a function by its name in the source.
async function happierChunk(dist, prefix, names) {
  const files = readdirSync(dist).filter((f) => f.startsWith(prefix + "-") && f.endsWith(".mjs"));
  if (files.length !== 1) throw new Error(`${files.length} files ${prefix}-*.mjs in ${dist}`);
  const file = dist + "/" + files[0];
  const text = readFileSync(file, "utf8");
  const list = text.slice(text.lastIndexOf("export {"));
  const mod = await import(file);
  const out = {};
  for (const name of names) {
    const m = list.match(new RegExp("[{,\\s]" + name.replace(/\$/g, "\\$") + " as ([A-Za-z0-9_$]+)[,\\s}]"));
    const fn = m ? mod[m[1]] : mod[name];
    if (typeof fn !== "function") throw new Error(`no function ${name} in ${files[0]}`);
    out[name] = fn;
  }
  return out;
}
const { readCredentials, writeCredentialsLegacy } = await happierChunk(dist, "persistence", ["readCredentials", "writeCredentialsLegacy"]);
const { updateAccountSettingsV2WithRetry: updateAccountSettings, deriveSettingsSecretsKeyForCredentials: settingsSecretsKey } =
  await happierChunk(dist, "api", ["updateAccountSettingsV2WithRetry", "deriveSettingsSecretsKeyForCredentials"]);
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
