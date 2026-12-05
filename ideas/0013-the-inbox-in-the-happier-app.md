# IDEA-0013: The inbox of the work funnel in the Happier app

- Status: New
- Date: 2026-12-05
- Related ADRs: ADR-0016 (the user answers through a session with the role `inbox`, and in the terminal), ADR-0014
  (the portal is read-only)

## Idea

Show the open questions of the work funnel (06) as a list in the Happier app, with an answer by one touch. (The
dispatcher sends a notification for each blocking question already.)

Possible ways (Happier 0.2.24, read in the source on 2026-12-05):

- The approval requests of Happier (`approval.request.create`): only approve or reject, no free text.
- A webhook channel for notifications of Happier, and an own page.
- The inbox API of the funnel specification (`GET /questions`, `POST …/answer`, `/events`) behind the portal, with
  a write path.
- A change in Happier (an extension point for inbox items), as a contribution upstream.

## Reason

A session with the role `inbox` uses model turns for each batch of answers, and it is an agent (06, "The inbox").
A list with buttons is faster on a phone.

## Notes

- "Use Happier as it is" (AGENTS.md): no fork and no patch.
- A write path in the portal changes ADR-0014.
- Question 54 of 05.
