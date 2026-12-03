# happiest: guide for a new user

This guide takes you from nothing to your first Claude Code session on dc1. You need no access to the cluster and
no command line on the cluster. Each section starts with a skip rule: if it applies to you, go to the section it
names.

happiest is in an early state. If a step does not work as written here, tell the admin. The names of menus in the
Happier app can be slightly different from this guide.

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
only once (also for a new daemon).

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
4. Optional, for git (clone private repositories, push): for each git host, save a token as a saved secret (as in
   step 6) and add a variable `HAPPIEST_GIT_TOKEN_<HOST>` with this saved secret. The names of the hosts come from
   the admin (default: `GITHUB`, `GITLAB`). The value is the token, or `user:token` (Gitea). Give the token only
   the repositories that the agent may use (a fine-grained token on GitHub, a project or group token on GitLab).
   Optional plain variables: `HAPPIEST_GIT_NAME` and `HAPPIEST_GIT_EMAIL` (the author of the commits).
5. Save.

## Step 8: Start your first session

1. In the Happier app, start a **new session**.
2. Machine: your daemon (`happier-daemon-<your name>…`).
3. Agent / backend: **happiest** (the generic ACP icon).
4. Folder: a **workspace**, `/workspaces/<name>`. Each workspace has its own volume, and a session sees only its
   own workspace. Make one in the terminal of the machine (in the app): `happiest-workspace new first-steps`. The
   daemon restarts once (about a minute); then start the session in `/workspaces/first-steps`. To clone a repository
   into it: `git clone <url> /workspaces/first-steps/<repo>`, or ask the agent to clone it.
   A session in another folder works in a temporary folder, and its files are lost when the session ends.
5. Send a first message, for example "Which folder are you in? List the files."

The first answer can take some seconds: happiest starts a sandbox for the session. With the first message, your
daemon also gets the Claude token from your saved secret.

## Step 9: Check that it works

1. Reload the portal. Under **Your daemon** it shows "The proxy has a Claude token".
2. The session answers your message.

If the session says that there is no Claude token: check step 7 (the variable name must be exactly
`HAPPIEST_CLAUDE_TOKEN`, the value a saved secret), then start a new session.

## Later

- **Files:** the Happier app shows the files of a session: browse, edit, upload, download (also a folder as a zip).
- **Workspaces:** `happiest-workspace list` shows them; `happiest-workspace new <name> --size 20Gi` makes a larger
  one (default 10Gi). To move files from one workspace to another, use the terminal of the machine: an agent cannot.
  The folders that you made under `/workspaces` before the workspaces existed still work.
- **Sync with your laptop (optional):** install [Syncthing](https://syncthing.net) on the laptop. In Syncthing,
  add the device ID that the portal shows (or `happiest-sync id` in the terminal of the machine). In the terminal of
  the machine: `happiest-sync pair <the device ID of your laptop>`, then `happiest-sync share <workspace> laptop`.
  Accept the folder in Syncthing on the laptop. `.git` and `.direnv` are not synced; use git for the history.
  `happiest-sync status` shows the state; `happiest-sync unshare <workspace>` stops it.
- **Your skills and CLAUDE.md:** ask the admin to copy them from your `~/.claude` (`happiest mirror-claude-config`):
  skills, agents, commands, output styles, `CLAUDE.md`; not `settings.json`. New sessions get them.
- **Limits:** the admin can set a limit of model requests for each session or day. When a limit is reached, the
  agent shows a message from happiest.
- **MCP tools of Happier:** in a session, the agent can only change the title of its session. Other tools of Happier
  (start another session, send a message to another session) are off, because they reach other workspaces.
- **Git:** clone with the normal URL (`https://github.com/…` or `git@github.com:…`); happiest sends it through its
  proxy with your token from step 7. The agent can push only to branches that start with `happiest/` (for example
  `happiest/fix-login`); you merge them in the web interface of the host.
- **Tools of a project:** put a `.envrc` (direnv) into the repository, for example `use flake` with a devShell, or
  `export` lines. A session in this folder gets the tools; the first time takes some minutes (the session works
  while they load). In the session, `HAPPIEST=1` is set: an `.envrc` can test it and leave out parts that only work
  on your laptop. After a change of `.envrc`, ask the agent to run `happiest-env-load`.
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
| The agent says: "the environment of .envrc failed" | The log is in `/tmp/happiest-env/log` of the session; fix `.envrc`. |

For the admin: the commands for the cluster are in the [README](../README.md#use), the design in
`plans/02-architecture.md` (sections "Users" and "Portal").
