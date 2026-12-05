# happiest: guide for a new user

This guide takes you from nothing to your first Claude Code session on dc1. You need no access to the cluster and
no command line on the cluster. Each section starts with a skip rule: if it applies to you, go to the section it
names.

happiest is in an early state. If a step does not work as written here, tell the admin. The names of menus in the
Happier app can be slightly different from this guide.

dc1 runs two instances of happiest:

| Instance | For whom | Onboarding |
|----------|----------|------------|
| `happiest` | All users | Steps 0 to 9 of this guide (with the portal) |
| `happiest-next` | The members of the Keycloak group `happiest-users` (after the deploy of the provisioning; before it, only the users of its Nix list) | The section [The work funnel](#the-work-funnel-instance-happiest-next), after steps 1, 2, 5 and 6 |

Each instance is a separate machine in your Happier account. The work in one instance is not visible in the other.

## What you get

- Claude Code sessions that run on dc1 (each in its own sandbox), not on your laptop.
- You control them with the Happier app from your phone, the web or the desktop. They continue when your laptop is
  off.
- Claude uses **your** Claude subscription.

## Overview

| Step | What | Where | Skip it when |
|------|------|-------|--------------|
| 0 | Prerequisites | | |
| 1 | Make a Happier account | Happier app | you have a Happier account |
| 2 | Connect more devices to Happier (optional) | Happier app | you use only one device |
| 3 | Log in to the happiest portal | Browser | you logged in to the portal before |
| 4 | Approve your daemon | Portal and Happier | the portal says "Your daemon is logged in" |
| 5 | Get a Claude setup token | Laptop | you have a valid setup token |
| 6 | Save the token in Happier | Happier app | the saved secret exists |
| 7 | Add the backend "happiest" | Happier app | the backend exists and has the token |
| 8 | Start your first session | Happier app | |
| 9 | Check that it works | Portal | |

## Step 0: Prerequisites

You need:

- **A happiest account from the admin.** The admin adds you to the user list of dc1 and to Keycloak, and gives you
  your user name and a first password. Without this, the portal says "There is no happiest daemon for you". Ask the
  admin.
- **A Claude subscription** (Pro or Max) of your own. happiest does not give you one.
- **A browser.** Recommended: also a phone (iOS or Android) for the Happier app.
- **For step 5 only: a laptop** with a terminal, once a year.

## Step 1: Make a Happier account

> **Skip:** if you have a Happier account, go to step 2.

Happier has no password. Your account is a key that lives on your devices. If you lose all devices and the backup
of the key, you lose the account (also your sessions on dc1).

1. Install the Happier app on your phone (App Store or Google Play: "Happier"). Recommended: start on the phone; it
   makes it easy to connect more devices later. Without a phone: use the web app at <https://cloud.happier.dev>.
2. Open the app and select **Create account**. Keep the server "Happier Cloud" (the default).
3. When the app shows the **recovery key** (or "secret key"): write it down or save it in your password manager.
   Do this now. It is the only way back into your account.

## Step 2: Connect more devices to Happier (optional)

> **Skip:** if you use only one device, or your devices are already connected, go to step 3.

Connect each device with the same account. Do not make a second account.

1. On the new device (for example the web app at <https://cloud.happier.dev> on your laptop), select **Sign in**.
2. The new device shows a QR code. On your phone, in the Happier app, scan it (or use **Add device** / **Link
   device** in the settings) and confirm.
3. The new device now shows the same account.

## Step 3: Log in to the happiest portal

> **Skip:** if you logged in to the portal before and you know your password, go to step 4.

1. Open <https://dc1.example.org/happiest> in your browser.
2. The browser goes to the login page of Keycloak (realm "happiest"). Enter the user name and the first password
   from the admin.
3. Keycloak asks for a new password. Set it.
4. You are back on the portal. It shows "Logged in as <your name>" and the section **Your daemon**.

If the portal says "your account is not in the group happiest-users", tell the admin.

## Step 4: Approve your daemon

> **Skip:** if the portal says "Your daemon is logged in to Happier", go to step 5.

Your daemon is the part of happiest on dc1 that is your "machine" in Happier. It must be connected to your Happier
account once.

1. On the portal, under **Your daemon**, there are two buttons:
   - **Approve in the Happier web app**: use this on a computer where the Happier web app is logged in (step 2).
   - **Approve in the Happier app (on the phone)**: use this when you opened the portal on your phone.
2. Select one. Happier asks whether you want to connect this machine (terminal). Confirm.
3. Wait 10 to 20 seconds, then reload the portal. It shows "Your daemon is logged in to Happier".
4. In the Happier app, the list of machines now has a machine whose name starts with `happier-daemon-<your name>`.

Important:

- **Do not give these links to another person.** The first account that approves gets your daemon.
- The links are valid for about 14 minutes. If they are too old, reload the portal: it shows new links.

## Step 5: Get a Claude setup token

> **Skip:** if you have a valid Claude setup token (it starts with `sk-ant-oat01-` and is less than one year old),
> go to step 6.

The token lets happiest use your Claude subscription. You make it once with Claude Code on your laptop. It is valid
for one year.

1. Install Claude Code on your laptop, if you do not have it: refer to
   <https://docs.claude.com/en/docs/claude-code/setup> (for example `npm install -g @anthropic-ai/claude-code`).
2. In a terminal, run:

   ```sh
   claude setup-token
   ```

3. A browser window opens. Log in with your Claude account and confirm.
4. The terminal shows the token (`sk-ant-oat01-…`). Copy it for step 6.

Keep the token secret, like a password. Do not put it into a chat, a file in git or a ticket. To make it invalid,
log out the token in your Claude account.

## Step 6: Save the token in Happier

> **Skip:** if you saved the token as a saved secret before (and it is still valid), go to step 7.

The Happier app encrypts a saved secret on your device. The Happier server cannot read it; only your devices and your
daemon can.

The phone app and the web app have the same screens.

1. In the Happier app, open **Settings** → **Features** and switch on **AI Profiles**. Without it, the app does
   not show **Secrets**.
2. Go back to **Settings**. Under **Profile & Account**, open **Secrets**.
3. Add a secret. Name: `Claude setup token`. Value: the token from step 5.
4. Save.

Alternative: in step 7, when you select **Saved secret** for the variable, the picker can also add a new secret.

## Step 7: Add the backend "happiest"

> **Skip:** if the backend "happiest" exists and its environment has `HAPPIEST_CLAUDE_TOKEN` with your saved secret,
> go to step 8.

The backend tells Happier to start Claude Code in a sandbox on dc1. It is stored in your account, thus you do this
only once (also for a new daemon). The app shows each backend for each of your machines.

1. In the Happier app, open **Settings** → **AI backends** (or "ACP backends") → **Add ACP backend**.
2. Enter:

   | Field | Value |
   |-------|-------|
   | ID | `happiest` |
   | Name | `happiest` |
   | Title | `happiest (Claude Code on dc1)` |
   | Command | `/bin/happiest-launch` |
   | Arguments | (none) |
   | Session resume | on |

3. In **Environment variables**, add a variable:
   - Name: `HAPPIEST_CLAUDE_TOKEN`
   - Value: select **Saved secret** and the secret `Claude setup token` from step 6. Do not paste the token as plain
     text.
4. Optional, for git (private repositories, push): add a variable `HAPPIEST_GIT_TOKEN_<HOST>` for each git host.
   You can also do this later; the section [Git](#git) has the details.
5. Save.

## Step 8: Start your first session

1. In the Happier app, start a **new session**.
2. Machine: your daemon (`happier-daemon-<your name>…`).
3. Agent / backend: **happiest** (the generic ACP icon).
4. Folder: a **workspace**, `/workspaces/<name>`. Each workspace has its own volume, and a session sees only its
   own workspace. Make one in the terminal of the machine (in the app): `happiest-workspace new first-steps`. The
   daemon restarts once (about a minute); then start the session in `/workspaces/first-steps`. To get a repository
   into it, ask the agent to clone it (section [Git](#git)).
   A session in another folder works in a temporary folder, and its files are lost when the session ends.
5. Send a first message, for example "Which folder are you in? List the files."

The first answer can take some seconds: happiest starts a sandbox for the session. With the first message, your
daemon also gets the Claude token from your saved secret.

## Step 9: Check that it works

1. Reload the portal. Under **Your daemon** it shows "The proxy has a Claude token".
2. The session answers your message.

If the session says that there is no Claude token: check step 7 (the variable name must be exactly
`HAPPIEST_CLAUDE_TOKEN`, the value a saved secret), then start a new session.

## Git

A session has no SSH keys and no token of its own. All git traffic to the hosts that the admin configured (default:
GitHub and GitLab) goes through the happiest proxy of your daemon, which adds your token. The session never sees the
token.

### Set up a token (once for each host)

1. Make a token at the host. Give it only the repositories that the agent may use:
   - **GitHub:** a fine-grained personal access token. Repository access: "Only select repositories". Permissions:
     **Contents: Read and write** (Metadata: Read is added automatically).
   - **GitLab:** a project or group access token, role **Developer**, scopes **read_repository** and
     **write_repository**.
   - **Gitea (if the admin added it):** an access token with repository read and write.
   For read-only use (clone, pull), give read permissions only; a push then fails at the host.
2. Save it as a saved secret in Happier (as in step 6), for example `GitHub token`.
3. In the backend **happiest** (step 7), add a variable: name `HAPPIEST_GIT_TOKEN_<HOST>` (for example
   `HAPPIEST_GIT_TOKEN_GITHUB`, `HAPPIEST_GIT_TOKEN_GITLAB`; the admin tells you the names), value **Saved secret**
   and your secret. The value is the token alone; for Gitea it is `user:token`.
4. Optional plain variables: `HAPPIEST_GIT_NAME` and `HAPPIEST_GIT_EMAIL`, the author of the commits of the agent.
   Without them the author is `<your name>` and `<your name>@happiest`.
5. Start a **new** session. A running session keeps the variables it started with.

### Use it

- **Clone:** ask the agent, for example "Clone `git@github.com:me/app.git` into this workspace". The normal URL
  works: `https://github.com/…`, `git@github.com:…` and `ssh://git@github.com/…` all go through the proxy.
  Clone in a session, not in the terminal of the machine: the terminal has no token, thus only public repositories
  work there.
- **Fetch and pull:** all branches and tags, as usual.
- **Push:** only to branches that start with `happiest/`, for example `happiest/fix-login`. A push to another branch
  or a tag fails with `remote: happiest: push refused for …`. Tell the agent the branch name, or tell it to use a
  `happiest/` branch. To get the work into `main`, open a pull request or merge request in the web interface of the
  host and merge it there.
- **Not available in a session:** pull requests, merge requests, issues and CI. They use the API of the host, not
  git, and the session has no token for the API (`gh` and `glab` do not work).
- **Other hosts** (not in the list of the admin): public repositories can be cloned directly; private repositories
  and pushes do not work.
- **Sync with your laptop:** Syncthing does not copy `.git`. Use git (push to `happiest/…`, fetch on the laptop) to
  move commits.

## Project tools (`.envrc` and `flake.nix`)

A session starts with a small set of tools (git, Nix, direnv, the usual shell tools). The tools of a project come
from the project itself, with the same files as on your laptop: a `.envrc` for [direnv](https://direnv.net), for
example with a Nix flake.

### With a flake

1. In the repository, have a `flake.nix` with a devShell, for example:

   ```nix
   {
     inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
     outputs = { nixpkgs, ... }:
       let pkgs = nixpkgs.legacyPackages.x86_64-linux;
       in {
         devShells.x86_64-linux.default = pkgs.mkShell {
           packages = [ pkgs.go pkgs.golangci-lint ];
         };
       };
   }
   ```

2. Next to it, a `.envrc` with one line: `use flake` (or `use flake .#name` for another devShell). Commit
   `flake.lock` too: the session then gets the same versions as your laptop.
3. Add `.direnv/` to `.gitignore`.
4. Start a session in the repository folder (or a folder below it). The `.envrc` can be in the session folder or
   in a folder above it, up to the workspace.

What happens:

- The session starts at once. The environment loads in the background. The **first** load builds or downloads the
  devShell and can take some minutes. While it loads, each command of the agent shows a line that the environment is
  not ready; the agent can wait or work on without the tools.
- Then each Bash command of the agent has the tools and variables of the devShell.
- Your daemon has **one Nix store** for all your sessions, and it stays. The next session with the same `flake.lock`
  is ready in seconds.
- After a change of `flake.nix`, `flake.lock` or `.envrc`, ask the agent to run `happiest-env-load`. New sessions
  load the new state automatically.
- The agent can also run `nix build`, `nix flake check`, `nix run` and `nix develop -c …` itself.

Limits:

- Packages come from `cache.nixos.org`, or are built on your Nix builder. The `nixConfig` of a flake (extra caches and
  keys) is ignored, thus packages that only a private cache has are built from source (slow).
- Flake inputs from public sources (`github:`, `https://` tarballs) work. Private inputs (a private repository as an
  input) do not work yet: the token of the git proxy is not given to Nix.
- Only `x86_64-linux`.
- Builds run without the sandbox of Nix, but inside the gVisor sandbox of your Nix builder. A build can read all your
  workspaces (not the workspaces of other users).

### Without a flake

A `.envrc` can also use `use devenv`, `use mise`, `dotenv`, or plain `export` lines. A workspace without `.envrc`
gets only the tools of the session.

### Parts that only work on your laptop

In a session, `HAPPIEST=1` is set. Use it to skip parts of `.envrc` that need your laptop, for example a password
manager:

```sh
use flake
if [ -z "${HAPPIEST:-}" ]; then
  export API_KEY=$(pass show my-app/api-key)
fi
```

You do not need `direnv allow` in a session.

If the environment fails, the agent says so, and the session works without it. The log is in
`/tmp/happiest-env/log` of the session: ask the agent to show it.

## Sync a workspace with your laptop

Optional. Your daemon runs [Syncthing](https://syncthing.net). It can keep a workspace and a folder on your laptop
the same, in both directions: you edit in your IDE, the agent sees the change, and the other way around. The files
go directly between the two devices (or through a public Syncthing relay, encrypted); the Happier server does not
see them.

You run the `happiest-sync` commands in the **terminal of the machine** (Happier app: your machine → terminal).

### Once: pair the laptop

1. Install Syncthing on the laptop and open its web interface (usually <http://127.0.0.1:8384>).
2. Get the device ID of your daemon: the portal shows it under **Your daemon**, or run `happiest-sync id`.
3. In Syncthing on the laptop: **Add Remote Device**. Device ID: the ID from step 2. Name: for example
   `happiest`. Save.
4. Get the device ID of the laptop: in Syncthing on the laptop, **Actions** → **Show ID**.
5. In the terminal of the machine:

   ```sh
   happiest-sync pair <device ID of the laptop> --name laptop
   ```

6. After about a minute, `happiest-sync status` shows the laptop with `CONNECTED true`, and Syncthing on the laptop
   shows the device `happiest` as connected.

For a second laptop, do the same with another `--name`.

### For each workspace: share it

1. In the terminal of the machine:

   ```sh
   happiest-sync share <workspace> laptop
   ```

   For example `happiest-sync share first-steps laptop`. You can name more than one device.
2. Syncthing on the laptop shows a message that `happiest` wants to share the folder `ws-<workspace>`. Select
   **Add**, choose a folder path on the laptop (best an empty folder, or a copy of the same files), and save.
3. The first sync starts. Syncthing on the laptop shows "Up to Date" when it is done.

What is synced and what is not:

- All files of the workspace, **except `.git` and `.direnv`**. The git history stays on each side; move commits with
  git (section [Git](#git)). `.direnv` contains links into the Nix store of dc1 and is useless on the laptop.
- `happiest-sync share` writes the file `.stignore` in the workspace with these rules (and writes it again at each
  `share`). Syncthing does not sync `.stignore`. On the laptop, put the same two lines into the `.stignore` of the
  folder too, otherwise Syncthing on the laptop shows these files as "out of sync".
- Both sides can change files. When you and the agent change the **same** file at the same time, Syncthing keeps
  both versions: the other one gets the name `<file>.sync-conflict-<date>-<device>.<ext>`. Do not edit a file that
  the agent works on.
- A delete is synced too: a file that you delete on the laptop is deleted in the workspace.

### Other commands

| Command | What it does |
|---------|--------------|
| `happiest-sync status` | the device ID of the daemon, the paired devices (connected or not), the shared workspaces |
| `happiest-sync unshare <workspace>` | stop the sync of this workspace; the files stay on both sides |
| `happiest-sync unpair laptop` | remove the laptop |

Notes:

- The daemon pod does not take connections from the internet. The two devices find each other through the public
  discovery of Syncthing and connect through a public relay. This is slower than a direct connection, but enough for
  source code. Large files (data sets, builds) are better in git LFS or outside the workspace.
- The pairing stays when the daemon pod restarts (also after `happiest-workspace new`).
- The admin can switch the sync off for all users. Then the portal shows no device ID, and `happiest-sync` fails
  with "the API key of Syncthing: … (is the container sync running?)".

## The work funnel (instance `happiest-next`)

> **Skip:** if the admin did not add you to the instance `happiest-next`, skip this section.

`happiest-next` is the version of happiest with the work funnel: some agent sessions with roles (`spec`,
`implementer`, `verifier`, `inbox`) take tasks from a queue, and a question parks one task instead of stopping the
agent. The guide `research/work-funnel.pdf` of the repository explains the roles and the daily use. The design is
`plans/06-work-funnel.md`.

**Status (2026-12-05): early.** Built and tested in VMs: the service, its tools for the agents, the dispatcher (it
starts and wakes sessions). Not built yet: the hooks that keep a session at work at the end of a turn, the inbox
commands for a batch of answers, the worktree of each task. Until then, a session can stop at the end of a turn; the
dispatcher sends it a message when it has work again.

Before this section: steps 1 and 2 (the Happier account), 5 and 6 (the Claude setup token as a saved secret). The
portal of the instance `happiest` does not show `happiest-next`; it has its own portal (funnel step 1).

### Funnel step 1: get your daemon

Deployed on dc1 on 2026-12-06: you need no deploy and no command of the admin.

1. The admin adds you to the Keycloak group `happiest-users` (the same group as for the instance `happiest`).
2. Open the portal of `happiest-next`: <https://dc1.example.org/happiest-next>. Log in with Keycloak.
3. The first time, the portal says "Your daemon is being made". Reload the page after a minute or two.
4. The portal shows the pairing links. Approve the new machine in the Happier app, as in step 4. In the app, the new
   machine has the name `happiest-next-<your name>`.

If you leave the group, your daemon stays until the admin removes it (`happiest remove --namespace-prefix
happiest-next --user <your name>`). An automatic removal comes later (SCIM).

A user in the Nix list of the addon (`modules/nixos/k3s-addons/files/happiest-next.nix` in `~/nixos-config`; now
only the admin) has the daemon already: the portal shows the pairing links at once (step 4 above).

Only when the portal does not work, the admin can connect the daemon from a laptop with the kubeconfig of dc1,
outside an agent sandbox. The normal onboarding does not need this:

```sh
nix run ~/temp/happiest#happiest -- setup --namespace-prefix happiest-next --user <your name>
nix run ~/temp/happiest#happiest -- status --namespace-prefix happiest-next --user <your name>
```

Always give `--namespace-prefix happiest-next`. Without it, the command acts on your daemon of the instance
`happiest`.

`setup` asks you to approve the new machine: on the laptop of the admin if it has your Happier login, else with a link
that you open in the Happier app. In the app, the new machine has the name `happiest-next-<your name>`. Your machine
of the instance `happiest` keeps its name `happier-daemon-<your name>-…`.

### Funnel step 2: add the backends of the roles

Add one ACP backend for each role (as in step 7), in **Settings** → **AI backends** → **Add ACP backend**:

| ID and name | Title | Command | Session resume | Environment variables |
|-------------|-------|---------|----------------|-----------------------|
| `happiest-spec` | `funnel: spec` | `/bin/happiest-launch` | on | `HAPPIEST_FUNNEL_ROLE` = `spec` |
| `happiest-implementer` | `funnel: implementer` | `/bin/happiest-launch` | on | `HAPPIEST_FUNNEL_ROLE` = `implementer` |
| `happiest-verifier` | `funnel: verifier` | `/bin/happiest-launch` | on | `HAPPIEST_FUNNEL_ROLE` = `verifier` |
| `happiest-inbox` | `funnel: inbox` | `/bin/happiest-launch` | on | `HAPPIEST_FUNNEL_ROLE` = `inbox` |

- The ID must be exactly `happiest-<role>`: the dispatcher starts the sessions with these IDs (Happier has no
  command that lists the backends).
- `HAPPIEST_FUNNEL_ROLE` is a plain value, not a saved secret.
- Add to each of the four backends the same variables as in your backend `happiest`: `HAPPIEST_CLAUDE_TOKEN` (your
  saved secret), and the `HAPPIEST_GIT_TOKEN_<HOST>` variables for git.
- Recommended: give your backend `happiest` the variable `HAPPIEST_FUNNEL_ROLE` with an empty value. Then no session
  can give itself a role through it. (To check: the app accepts an empty value. If it does not, leave it out.)
- Use the role backends only on the machine `happiest-next-<your name>`. On the machine of the instance `happiest`,
  a role backend starts a normal session without a role.

### Funnel step 3: a workspace and a project

A project of the work funnel is one workspace. In the Happier app, open the terminal of the machine
`happiest-next-<your name>`:

```sh
happiest-workspace new <name>          # the daemon restarts once (about a minute)
happiest-funnel init <name>            # the project: the same name as the workspace
export HAPPIEST_FUNNEL_PROJECT=<name>  # else give --project <name> to each command below
happiest-funnel config get             # the configuration (roles, limits, checks)
```

Clone the repository into the workspace from a session (section [Git](#git)), as in the instance `happiest`.

Optional settings, for example:

```sh
happiest-funnel --project <name> config set roles.implementer.max_sessions 2
```

### Funnel step 4: the first work

1. Start a session on the machine `happiest-next-<your name>`, backend `funnel: spec`, folder `/workspaces/<name>`.
   Describe what you want. The session writes the plan and makes a release and tasks with acceptance criteria.
2. Make the release active (the terminal of the machine, or tell a session with the backend `funnel: inbox`):

   ```sh
   happiest-funnel --project <name> roadmap
   happiest-funnel --project <name> update R-0001 state=active
   ```

3. The dispatcher starts the sessions of the roles `implementer` and `verifier` itself. You see them in the app.
   They run without permission requests (the sandbox and the tools of the role are the limits).
4. Questions and your own tasks (for example a test on the phone, the release): ask a session with the backend
   `funnel: inbox` "what is open?", or in the terminal:

   ```sh
   happiest-funnel --project <name> inbox
   happiest-funnel --project <name> answer Q-0001 "<your answer>"
   happiest-funnel --project <name> complete T-0012 "<result>"
   ```

5. A session pushes only branches `happiest/…`. Approved work collects on the branch `happiest/integration`. When a
   release is complete, you get one task: put the named commit onto `main`, make the tag, push. Run your own check
   before the push.

## Later

- **Files:** the Happier app shows the files of a session: browse, edit, upload, download (also a folder as a zip).
- **Workspaces:** `happiest-workspace list` shows them; `happiest-workspace new <name> --size 20Gi` makes a larger
  one (default 10Gi). To move files from one workspace to another, use the terminal of the machine: an agent cannot.
  The folders that you made under `/workspaces` before the workspaces existed still work.
- **Sync with your laptop:** see [Sync a workspace with your laptop](#sync-a-workspace-with-your-laptop).
- **Your skills and CLAUDE.md:** ask the admin to copy them from your `~/.claude` (`happiest mirror-claude-config`):
  skills, agents, commands, output styles, `CLAUDE.md`; not `settings.json`. New sessions get them.
- **Limits:** the admin can set a limit of model requests for each session or day. When a limit is reached, the
  agent shows a message from happiest.
- **MCP tools of Happier:** in a session, the agent can only change the title of its session. Other tools of Happier
  (start another session, send a message to another session) are off, because they reach other workspaces.
- **A new token after one year:** do step 5 again, then change the value of the saved secret (step 6). The next
  session uses it.
- **A new phone:** connect it to the same account (step 2) before you remove the old one.
- **Stop using happiest:** in the Happier app, remove the machine `happier-daemon-<your name>` and the saved secret;
  in your Claude account, log out the setup token; tell the admin, who removes your daemon and your data.

## Help

| Problem | What to do |
|---------|-----------|
| Portal: "There is no happiest daemon for you" | The admin has not added you to the user list of dc1. Ask the admin. |
| Portal: "not in the group happiest-users" | The admin must add you to the group in Keycloak. |
| Portal: "The daemon does not answer" | Wait one minute and reload. If it stays, tell the admin. |
| The approval link does not work | The link is too old. Reload the portal and use the new link. |
| A machine with your name is in the app twice | After a new installation of your daemon, the old machine stays in the app. Remove the one that is offline. |
| Error page before the Keycloak login, or "not logged in" after it | A problem of the setup on dc1. Tell the admin. |
| git: "no token for …" | Add the variable `HAPPIEST_GIT_TOKEN_<HOST>` (step 7), then start a new session. |
| git: "push refused for refs/heads/main" | The agent may push only to `happiest/…` branches. |
| git: "Authentication failed" or "403" from the host | The token is expired or has not enough permissions or repositories (section [Git](#git)). Change the value of the saved secret, then start a new session. |
| `happiest-next`: no machine `happiest-next-<your name>` in the app | Open the portal of `happiest-next` and approve the pairing link (or, before provisioning: the admin has not run `happiest setup --namespace-prefix happiest-next`). |
| `happiest-next` portal: "There is no happiest daemon for you" | You are not in the Keycloak group `happiest-users`, or the provisioning is not deployed yet. Ask the admin. |
| `happiest-next` portal: "Your daemon is being made" for more than five minutes | Tell the admin: `kubectl -n happiest-next-portal logs deploy/happiest-provision`. |
| `happiest-next`: the dispatcher starts no session | The release is not active (`happiest-funnel roadmap`), no task is ready, or the IDs of the role backends are not `happiest-<role>`. The admin can read the log: `kubectl -n happiest-next-<your name> logs deploy/happier-daemon-<your name> -c dispatcher`. |
| `happiest-next`: a session with a role has no tools of the funnel | The backend has no `HAPPIEST_FUNNEL_ROLE`, or you started it on the machine of the instance `happiest`. |
| `nix`: a flake input cannot be fetched | Private inputs do not work yet (section [Project tools](#project-tools-envrc-and-flakenix)). Use a public input, or vendor the code. |
| The agent says: "the environment of .envrc failed" | The log is in `/tmp/happiest-env/log` of the session; fix `.envrc`. |

For the admin: the commands for the cluster are in the [README](../README.md#use), the design in
`plans/02-architecture.md` (sections "Users", "Portal" and "Delivery") and `plans/06-work-funnel.md`.
