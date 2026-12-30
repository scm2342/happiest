# ADR-0020: A session can push an approved release onto its release branch

- Status: Accepted
- Date: 2026-12-30

## Context

A session can push only branches `happiest/…` (question 37). Each release thus needs the user at a clone on another
machine, also when the user only repeats the commands of the release task. The user reads the inbox on a phone. The
first release of a project stopped the work there (question 109). The user decided that the inbox session can push
a release to `main` after an approval.

The inbox session is an agent. It can act without the click of the user, as it can record an answer that the user did
not give (question 54).

## Decision

- The push filter stays. One exception: an approved release.
- The setting `release_push` of a project permits the exception. It is off by default, and only the user can change it,
  in the terminal. No session can change it.
- The user approves in the inbox session. The session calls the tool `publish`. The service gives a permission only for
  a release in the state `complete`, thus after a passed integration check.
- The permission is for one push, for 15 minutes, from that session, of exactly the checked commit, to the release
  branch of the release, in the repository that the verifier reported. `happiest-proxy` asks the service when a push
  goes outside the prefix. A push of more than one ref, a tag or a deletion never has a permission.
- `happiest-task publish` does the push, only as a fast-forward.

## Consequences

- The user can finish a release without a laptop. The own check of the user before the push (question 72) does not
  occur then: a false report of a verifier can reach `main`.
- An agent that ignores its brief can push a checked release without the click of the user. It cannot push other
  content or go to another repository. It can name another release branch, because it can change the release.
- The proxy cannot see if a push is a fast-forward. An agent that uses force can remove newer commits from the
  release branch. A branch protection at the git host against a forced push prevents this. The user guide says so.
- Tags and signatures stay with the user.
- The permission needs the service of the work funnel (02, "kagent fit" does not change).

## Related ideas

- IDEA-0006 (merge requests through the proxy): less necessary for the work funnel. It stays possible.
