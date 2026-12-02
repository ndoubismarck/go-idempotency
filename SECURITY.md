# Security policy

## Reporting a vulnerability

Please don't open a public issue for security problems. Use GitHub's private
reporting instead: go to the **Security** tab of this repository and choose
**Report a vulnerability**.

Include what you found, how to reproduce it, and which module and version it
affects. You'll get a reply within a week. Once a fix is ready we'll release it
and credit you in the changelog, unless you'd rather stay anonymous.

## Supported versions

This project is pre-1.0. Only the latest release of each module gets fixes.

## What counts

Things like: a way to read or replay another client's stored response, to make
two different requests share one key, to bypass the lock so a handler runs
twice, or to crash the server with crafted input. Bugs that need you to
misconfigure the middleware (for example, not scoping keys in a multi-user API)
are usually documentation issues, but tell us anyway.
