// happiest-ensure-backend (question 81, plan 06 "How a session reaches the service"): the daemon makes the backend
// entry `happiest` in the account settings of Happier, and binds each saved secret whose name begins with HAPPIEST_
// to the variable of the same name. It never removes or changes an existing value: it adds a missing entry, and
// missing bindings of such secrets in an existing entry. Without a change it writes nothing.
//
// It uses functions of the Happier CLI itself (the account settings are encrypted with the key of the account; only
// Happier knows the format). The export names are pinned to the Happier version of the flake (0.2.24), as in the VM
// test happier-secrets; an update of Happier that changes them makes this script fail, and the VM test
// happier-secrets fails with it. On a failure the daemon continues; the user can make the entry manually (the portal
// shows the values).
//
// Environment: DIST (the dist directory of the Happier CLI), and the normal environment of the Happier CLI
// (HAPPIER_HOME_DIR, HAPPIER_SERVER_URL). Optional HAPPIEST_BACKEND_COMMAND (default /bin/happiest-launch). The script
// never reads or prints the value of a secret.
const ENTRY = "happiest";
const SECRET_NAME = /^HAPPIEST_[A-Z0-9_]+$/;

function fail(msg) {
  console.log(`happiest-backend: failed: ${msg}; make the backend "happiest" manually (the portal shows the values)`);
  process.exit(1);
}

const dist = process.env.DIST;
if (!dist) fail("DIST is not set");
let persistence, api;
try {
  persistence = await import(dist + "/persistence-De0cH-x-.mjs");
  api = await import(dist + "/api-BvsjtcgS.mjs");
} catch (e) {
  fail(`cannot load the Happier CLI (another version?): ${e.message}`);
}
const readCredentials = persistence.a;
const updateAccountSettings = api.qS;
for (const [name, fn] of Object.entries({ readCredentials, updateAccountSettings })) {
  if (typeof fn !== "function") fail(`the export of ${name} is not a function (another Happier version?)`);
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
