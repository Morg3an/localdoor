---
name: add-check
description: Procedure for adding or changing a probe or check in localdoor (host, http-origin, ws-origin, ws-rebind or a new one). Use whenever work touches how localdoor decides that a service has a gap.
---
1. **Spec first.** `docs/spec.md` §4 must give the exact request, the outcome table and the known false positives. If a new check isn't there, draft that section, show it to the user and wait.
2. **Weak server.** Add one to `internal/probe/testsrv` that has exactly this hole and no other. Write the test and watch it fail.
3. **Strict server.** Add one that resists this check. It records the requests it receives.
4. **Code.** One plain function, using `client.go`.
5. **Edge cases:** login on every path, 404 on `/`, timeout, closed connection, HTTPS, a reply bigger than the limit.
6. **Prove the test works.** Break the check by hand, see the test fail, put it back.
7. **Update** the acceptance table in §8 and, if we learned something, `docs/research.md` with a date and a label.
8. Run the `security-reviewer` subagent.
