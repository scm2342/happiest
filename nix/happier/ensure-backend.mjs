// happiest-ensure-backend (question 81, plan 06 "How a session reaches the service"): the daemon makes the backend
// entry `happiest` in the account settings of Happier, and binds each saved secret whose name begins with HAPPIEST_
// to the variable of the same name. It never removes or changes an existing value: it adds a missing entry, and
// missing bindings of such secrets in an existing entry. Without a change it writes nothing.
//
// It uses functions of the Happier CLI itself (the account settings are encrypted with the key of the account; only
// Happier knows the format). It finds them by their names in the source (happierChunk below), as the VM test
// happier-secrets does; an update of Happier that removes or renames them makes this script fail, and the VM test
// happier-secrets fails with it. Seen to load with Happier 0.2.24 and 0.2.28. On a failure the daemon continues; the user can make the entry manually (the portal
// shows the values).
//
// Environment: DIST (the dist directory of the Happier CLI), and the normal environment of the Happier CLI
// (HAPPIER_HOME_DIR, HAPPIER_SERVER_URL). Optional HAPPIEST_BACKEND_COMMAND (default /bin/happiest-launch). The script
// never reads or prints the value of a secret.
import { readdirSync, readFileSync } from "node:fs";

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

const ENTRY = "happiest";
const SECRET_NAME = /^HAPPIEST_[A-Z0-9_]+$/;

function fail(msg) {
  console.log(`happiest-backend: failed: ${msg}; make the backend "happiest" manually (the portal shows the values)`);
  process.exit(1);
}

const dist = process.env.DIST;
if (!dist) fail("DIST is not set");
let readCredentials, updateAccountSettings;
try {
  ({ readCredentials } = await happierChunk(dist, "persistence", ["readCredentials"]));
  ({ updateAccountSettingsV2WithRetry: updateAccountSettings } = await happierChunk(dist, "api", ["updateAccountSettingsV2WithRetry"]));
} catch (e) {
  fail(`cannot load the Happier CLI (another version?): ${e.message}`);
}

let creds;
try {
  creds = await readCredentials();
} catch (e) {
  fail(`cannot read the Happier login: ${e.message}`);
}
if (!creds) fail("Happier is not logged in");

const command = process.env.HAPPIEST_BACKEND_COMMAND || "/bin/happiest-launch";
let report = "nothing to do";

// mutate gets the current settings. It returns them unchanged when nothing is missing: then Happier writes nothing.
// It can run more than once (a retry after a concurrent change): it only reads `raw`.
function mutate(raw) {
  const secrets = Array.isArray(raw.secrets) ? raw.secrets : [];
  const wanted = [];
  for (const s of secrets) {
    if (s && typeof s.id === "string" && typeof s.name === "string" && SECRET_NAME.test(s.name) && !wanted.some((w) => w.name === s.name)) {
      wanted.push({ name: s.name, id: s.id });
    }
  }
  const cat = raw.acpCatalogSettingsV1 && typeof raw.acpCatalogSettingsV1 === "object" ? raw.acpCatalogSettingsV1 : {};
  const backends = Array.isArray(cat.backends) ? cat.backends : [];
  const now = Date.now();
  const i = backends.findIndex((b) => b && b.id === ENTRY);
  if (i < 0) {
    if (backends.some((b) => b && b.name === ENTRY)) {
      report = `another backend has the name "${ENTRY}": nothing changed`;
      return raw;
    }
    const env = {};
    for (const w of wanted) env[w.name] = { t: "savedSecret", secretId: w.id };
    const entry = {
      id: ENTRY,
      name: ENTRY,
      title: "happiest (Claude Code in a sandbox)",
      command,
      args: [],
      env,
      capabilities: { supportsLoadSession: true },
      createdAt: now,
      updatedAt: now,
    };
    report = `made the backend "${ENTRY}" (bound: ${wanted.map((w) => w.name).join(", ") || "none"})`;
    return { ...raw, acpCatalogSettingsV1: { ...cat, v: 2, backends: [...backends, entry] } };
  }
  const entry = backends[i];
  const env = entry.env && typeof entry.env === "object" ? entry.env : {};
  const missing = wanted.filter((w) => !Object.prototype.hasOwnProperty.call(env, w.name));
  if (missing.length === 0) {
    report = "nothing to do";
    return raw;
  }
  const nextEnv = { ...env };
  for (const w of missing) nextEnv[w.name] = { t: "savedSecret", secretId: w.id };
  const next = [...backends];
  next[i] = { ...entry, env: nextEnv, updatedAt: now };
  report = `bound in the backend "${ENTRY}": ${missing.map((w) => w.name).join(", ")}`;
  return { ...raw, acpCatalogSettingsV1: { ...cat, backends: next } };
}

try {
  await updateAccountSettings({ credentials: creds, mutate });
} catch (e) {
  fail(`cannot write the account settings: ${e.message}`);
}
console.log(`happiest-backend: ${report}`);
process.exit(0);
