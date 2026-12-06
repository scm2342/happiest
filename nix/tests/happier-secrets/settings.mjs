// A helper of the VM test happier-secrets (question 81): it reads or changes the account settings of Happier with
// the functions of the Happier CLI (as setup.mjs). It never prints the value of a secret.
//   read                         prints the backends (id, command, resume, the environment as references) and the
//                                names of the saved secrets, as JSON, and the version of the settings
//   add-secret NAME              adds a saved secret NAME with the value SECRET_VALUE (encrypted as the app does it)
//   set-literal ENTRY KEY VALUE  sets a variable of a backend entry to a literal value
// Environment: HAPPIER_SERVER_URL, HAPPIER_HOME_DIR, DIST, (SECRET_VALUE).
import { randomBytes } from "node:crypto";

const dist = process.env.DIST;
const { default: nacl } = await import(dist + "/../node_modules/tweetnacl/nacl-fast.js");
const persistence = await import(dist + "/persistence-De0cH-x-.mjs");
const api = await import(dist + "/api-BvsjtcgS.mjs");
const creds = await persistence.a();
const update = api.qS;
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
      const key = api.x(creds);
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
