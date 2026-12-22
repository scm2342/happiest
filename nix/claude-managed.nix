# The hooks of the work funnel (plan 06, "Hooks"; step F4) in the managed settings of Claude Code (spike F0-2): a
# project or the user cannot switch them off. happiest-funnel-hook asks happiest-proxy; a session without a role, and
# an instance without the funnel, get {} (no context, the stop is permitted). The timeout is more than the 10 s of the
# program, which then exits with 1 (the session stops: fail open). Used by the session image and the VM test
# funnel-hooks.
{ pkgs }:
pkgs.writeTextDir "etc/claude-code/managed-settings.json" (
  builtins.toJSON {
    hooks =
      let
        hook = event: [
          {
            hooks = [
              {
                type = "command";
                command = "/bin/happiest-funnel-hook ${event}";
                timeout = 15;
              }
            ];
          }
        ];
      in
      {
        # No matcher: startup, resume, clear and compact.
        SessionStart = hook "SessionStart";
        Stop = hook "Stop";
        # The start of a turn: the service then sends no message about new questions to a session of the user.
        UserPromptSubmit = hook "UserPromptSubmit";
      };
  }
)
