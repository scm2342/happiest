# Tutorial: test the work funnel on dc1

About 25 minutes. You need the Happier app, ideally on a laptop, because you will type in the terminal. Claude
(the agent in the happiest repository) reads the logs on dc1 while you test, and writes the result into
`plans/spikes/dc1-funnel.md`.

What you test:

- **Part A, the agents work alone:** a session starts on its own, takes three tasks one after the other, asks
  questions without stopping, and a second session checks and merges the work.
- **Part B, your inbox:** you answer the questions of the agents in a short form.

You don't need to remember the details. At each step, write down what you see in one or two words (or tell
Claude). The questions to answer are in **bold**.

## Step 0: before you start

- `happiest-next` is deployed with F6 (`~/nixos-config` at `b81ba28` or later).
- In the Happier app you see the machine **happiest-next-sven**, and it is online.
- Tell Claude: "I start the dc1 test now". Claude then follows the logs.

## Step 1: make the test project (3 minutes)

1. In the Happier app, open the machine **happiest-next-sven**, then its **terminal**.
2. Type:

   ```sh
   happiest-workspace new funnel-trial
   ```

3. The daemon restarts once. The machine goes offline for about a minute. Wait until it is online again, and open
   the terminal again.
4. Fill the project. Do one of the two:
   - **Easy:** tell Claude "seed the test project". Claude runs `test/seed-funnel-trial.sh` in your daemon for you.
   - **Yourself:** paste the content of `test/seed-funnel-trial.sh` from the repository into the terminal.
5. The last lines of the output are:

   ```text
   R-0001 trial [active]: ready 3
   ...
   seeded funnel-trial: the dispatcher starts an implementer session in the next minute
   ```

The project now has three tasks for an agent:

| Task | What the agent must do | What it shows |
|------|------------------------|---------------|
| T-0001 | Make `hello.txt` | The agent goes on to the next task without a message from you |
| T-0002 | Write `count-lines`, and ask you which language, without waiting | A question that does not stop the work |
| T-0003 | Write a greeting, and ask you for the name, and wait | A question that stops this task until you answer |

## Step 2: watch the agent start (2 minutes)

**Do not write anything to any session yet.**

1. Go back to the session list of the app. Within about a minute a new session appears. You did not start it.
2. Note:
   - **A0: How does the new session appear? (title, a notification, nothing)**

## Step 3: watch the work (about 10 minutes)

Open the new session and watch. Don't type yet.

1. The agent takes T-0001, makes the file, and submits it. Then it continues with T-0002 by itself.
   - **A1: Can you see where one task ends and the next starts? What does the app show at that point?**
   - **A2: Does the agent continue without a message from you?**
2. In T-0002 the agent asks which language, then continues with its own choice.
   - **A3: Did it continue without waiting for you?**
3. In T-0003 the agent asks for a name and stops this task. Check in the terminal:

   ```sh
   export HAPPIEST_FUNNEL_PROJECT=funnel-trial
   happiest-funnel list --type task
   ```

   - **A4: Is T-0003 `blocked`? Did the session stop after it?**

## Step 4: talk to a working agent (3 minutes)

Do this while the agent works (step 3). If it already stopped, write "go on" and do it in the next turn.

1. While the agent works, write `status?` into the session.
   - **A5: Does the app accept the message? When does the agent answer it: at once, after the task, or never?**
2. Start another turn (for example "go on"), then press **stop** in the app while it works.
   - **A6: Does it stop? Or does it start again by itself?**
3. Open the file view of the session in the app. Look in `/workspaces/funnel-trial/.w/`.
   - **A7: Can you see `T-0001/hello.txt` and `T-0002/count-lines`?**

## Step 5: watch the check and merge (3 minutes)

After the first `submit`, a second new session appears. It is the **verifier**: it checks the work of a task and
merges it.

1. Watch it for one task.
2. When it is done, type in the terminal:

   ```sh
   git -C /workspaces/funnel-trial log --oneline happiest/integration
   git -C /workspaces/funnel-trial branch --show-current
   ```

   - **A8: Is there one commit for each checked task (for example `T-0001: Add hello.txt`)? Does the second
     command still say `main`?**

## Step 6: your inbox (5 minutes)

1. Start a **new session** yourself: backend **happiest**, machine **happiest-next-sven**, directory
   **/workspaces/funnel-trial**. This session is your inbox.
2. Write: `inbox`
   - **B1: Do you see the questions with numbers, options, and a marked recommendation?**
3. Answer in the short form, with the numbers that the inbox shows (blocking questions come first, so the name
   question is probably 1). Give the name question a name that is not one of the options, and answer the language
   question with the option that the agent did **not** choose. For example: `1: Robert, 2: 2`
   - **B2: Did it record what you meant?** Check in the terminal: `happiest-funnel inbox` (nothing left) and
     `happiest-funnel show Q-0001`.
4. Wait a minute.
   - **B3: Does an agent session take T-0003 again and write `greeting.txt` with your name?**
   - **B4: Is T-0002 marked for another look, because your answer differs from the agent's choice?** Check:
     `happiest-funnel show T-0002`.

## Step 7: clean up (1 minute)

```sh
happiest-funnel pause
```

This stops new agent sessions for the project. Stop the open sessions in the app. You can keep the workspace for
later, or delete it later (an admin can do it now; you can do it yourself after the deletion step is built).

## Step 8: report

Tell Claude your notes, for example:

```text
A0 notification, A1 no visible break, A2 yes, A3 yes, A4 blocked + stopped, A5 answered after the task,
A6 stopped, A7 yes, A8 yes/main, B1 yes, B2 yes, B3 yes, B4 yes
```

Also say anything that confused you or took too long. Claude adds the logs and writes the result.

## If something goes wrong

| What you see | What to do |
|--------------|------------|
| No session appears after 3 minutes (step 2) | Tell Claude: the dispatcher log shows why |
| The agent asks you in the text instead of continuing | Note it (it is a result), then answer in the session |
| The agent loops on the same thing | Press stop and note it; after 3 hook blocks the agent can stop anyway |
| `happiest-funnel` says "no project" | `export HAPPIEST_FUNNEL_PROJECT=funnel-trial` (each new terminal) |
| The session cannot find the workspace | Wait for the daemon restart of step 1 to finish, then start again |
