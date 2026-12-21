// A helper of the VM test happier-secrets (question 81): it reads or changes the account settings of Happier with
// the functions of the Happier CLI (as setup.mjs). It never prints the value of a secret.
//   read                         prints the backends (id, command, resume, the environment as references) and the
//                                names of the saved secrets, as JSON, and the version of the settings
//   add-secret NAME              adds a saved secret NAME with the value SECRET_VALUE (encrypted as the app does it)
//   set-literal ENTRY KEY VALUE  sets a variable of a backend entry to a literal value
// Environment: HAPPIER_SERVER_URL, HAPPIER_HOME_DIR, DIST, (SECRET_VALUE).
import { randomBytes } from "node:crypto";
import { readdirSync, readFileSync } from "node:fs";

const dist = process.env.DIST;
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
const { readCredentials } = await happierChunk(dist, "persistence", ["readCredentials"]);
const { updateAccountSettingsV2WithRetry: update, deriveSettingsSecretsKeyForCredentials: settingsSecretsKey } =
  await happierChunk(dist, "api", ["updateAccountSettingsV2WithRetry", "deriveSettingsSecretsKeyForCredentials"]);
const creds = await readCredentials();
const [cmd, ...args] = process.argv.slice(2);
let seen = null;
const res = await update({
  credentials: creds,
  mutate: (raw) => {
    if (cmd === "read") {
      seen = raw;
      return raw;
    }
    if (cmd === "add-secret") {
      const key = settingsSecretsKey(creds);
      const nonce = new Uint8Array(randomBytes(24));
      const boxed = nacl.secretbox(new TextEncoder().encode(process.env.SECRET_VALUE), nonce, key);
      const encrypted = { t: "enc-v1", c: Buffer.concat([nonce, boxed]).toString("base64") };
      const secrets = Array.isArray(raw.secrets) ? raw.secrets : [];
      return { ...raw, secrets: [...secrets, { id: "s-" + args[0].toLowerCase(), name: args[0], encryptedValue: { _isSecretValue: true, encryptedValue: encrypted } }] };
    }
    if (cmd === "set-literal") {
      const [entry, key, value] = args;
      const cat = raw.acpCatalogSettingsV1;
      const backends = cat.backends.map((b) => (b.id === entry ? { ...b, env: { ...b.env, [key]: { t: "literal", v: value } }, updatedAt: Date.now() } : b));
      return { ...raw, acpCatalogSettingsV1: { ...cat, backends } };
    }
    throw new Error("usage: read | add-secret NAME | set-literal ENTRY KEY VALUE");
  },
});
if (cmd === "read") {
  const backends = (seen.acpCatalogSettingsV1?.backends ?? []).map((b) => ({
    id: b.id, name: b.name, command: b.command, resume: b.capabilities?.supportsLoadSession ?? false, env: b.env ?? {},
  }));
  const secrets = (seen.secrets ?? []).map((s) => s.name);
  console.log(JSON.stringify({ version: res.version, backends, secrets }));
} else {
  console.log(`${cmd}: done (version ${res.version})`);
}
process.exit(0);
