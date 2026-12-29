# localdoor: Security

A tool that pokes every service on a developer's machine must be boring and harmless. This file covers two things: not harming what we scan, and not being harmed by it.

## 1. What could go wrong
| ID | Threat | Control |
|---|---|---|
| T1 | Used to scan other people's machines | No way to give a host. Only addresses from this run's listener table are dialled (hard rule 1) |
| T2 | A probe changes something in the scanned app | `GET`, `OPTIONS` and an upgrade only. **Remaining risk:** an app that acts on `GET /` |
| T3 | Bytes confuse a non-HTTP service | Skip list (`spec.md` §3), and at most three baseline attempts (`http`, `https`, `https` with a name) before anything else. **Remaining risk:** an unlisted protocol logs one odd line |
| T4 | A malicious local service attacks the terminal | Strip control characters from process names and reply text |
| T5 | A service hangs or floods us | Timeouts, size caps, a parallelism limit, at most 25 requests per listener |
| T6 | A redirect or proxy setting sends us off the machine | Redirects not followed, proxy environment variables ignored |
| T7 | The report leaks private details when shared | It contains process names, ports and findings only. No bodies, no command lines, no user names |
| T8 | Users trust it too much | "No gap found" wording, and the limits printed on every text report |
| T9 | Someone ships a fake localdoor | Signed releases with checksums, SBOM and build provenance, as in soloist-hub |
| T10 | A listener changes between listing and probing | Accepted. We may probe a different local service, which still only gets harmless requests |

## 2. Privileges
- Runs as a normal user. Never asks for root, never suggests `sudo` as the default.
- As root it works the same and can name more processes.
- Writes no files, opens no listener, sends no telemetry and makes no update check.

## 3. If localdoor finds a hole in someone else's software
1. Confirm it by hand, on your own machine.
2. Check whether it is already known.
3. Report it privately to the maintainers first (`SECURITY.md` or GitHub private reporting).
4. Don't name the product in our README, issues, tests or posts until it is fixed or 90 days have passed.

Scan results from a real machine never go into the repo. Test data is made up.

## 4. Agent safety
| Layer | What it stops | What it doesn't |
|---|---|---|
| `AGENTS.md` | misunderstandings | an agent that ignores it |
| Permission rules | the usual form of a git write | `git -C . push` and similar |
| `guard.py` hook | git and `gh` writes in the forms it can parse, including `-C`, wrappers and `bash -c` | a script or program that calls git itself |
| CI on `main` | nothing, but it shows a broken commit right after the push | anything before the push. `main` takes direct pushes |

So review every diff before running a handoff's commands. For stronger isolation, run Claude Code in its sandbox.

## 5. Release checklist
- [ ] `make lint test sec` clean; every waiver explained in the code
- [ ] All rows of `spec.md` §8 pass
- [ ] `research.md` §1 and §2 re-checked and re-dated
- [ ] A packet capture (`tcpdump -i any`) during a full scan shows no traffic leaving the machine
- [ ] Real runs on Fedora against raw Soloist and soloist-hub, read by a person
- [ ] `/ponytail-audit` and `/ponytail-debt` read, and each item decided
- [ ] `SECURITY.md`, `README.md`, `CHANGELOG.md` and `LICENSE` exist
- [ ] Two builds give identical checksums; signatures and provenance verify from a clean download
