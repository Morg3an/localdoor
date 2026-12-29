# Security policy

## Report a problem in localdoor
Please report it privately: [open a private report on GitHub](https://github.com/Morg3an/localdoor/security/advisories/new). Don't open a public issue for it.

Say which version you use (`localdoor version`), what happens and how to repeat it. Remove private details from any report you attach: it lists your process names and ports.

Fixes go into the newest release. Older releases get none.

These count as security problems:
- localdoor contacts another machine, or an address or port that `docs/spec.md` §3 doesn't allow
- it sends something `docs/spec.md` §4 doesn't list, or sends a cookie, token or password
- a local service can crash it, make it hang, or get control characters into your terminal
- a check says `pass` where `docs/spec.md` says it can't
- a release file doesn't match its signature

A blind spot that `docs/spec.md` §4 already lists is a known limit. A public issue is fine for that.

## If localdoor finds a gap in someone else's software
Report it to the people who make that software, privately first. Please don't post it in our issues. A result can be a false positive, so confirm it by hand on your own machine before you report it.
