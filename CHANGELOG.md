# Changelog

## v0.2.0
The results are easier to understand, also if you didn't write the app.

- New command `localdoor guide`: scans once, then walks through the results, one gap at a time. The text report points to it if there is a gap.
- The text report says in plain words what each gap means, and gives one fix for apps you wrote (`your app`) and one for apps you only run (`not yours`). These replace the `fix` line. The JSON report keeps its `fix` field, so scripts should use `-json`.
- `explain` also shows `meaning` and `not yours`, and keeps its `fix` line.
- A process whose name is only spaces shows as `unknown`, and has no name or PID in the JSON.

## v0.1.0
First release, for Linux on x86_64 and arm64.

- `localdoor` lists the TCP services listening on this machine, checks the ones that speak HTTP with a few harmless requests, and gives one verdict per service with the reason and a fix.
- Five checks: `exposure`, `host`, `http-origin`, `ws-origin` and `ws-rebind`.
- `-json` for a machine-readable report. The exit code is 1 when there is a gap.
- `list` shows the listeners without sending anything. `checks` and `explain` say what is tested and how to fix a gap.
- Signed tarballs with checksums, an SBOM and build provenance.

Known limits: only `/` and five common WebSocket paths are tested, and the web checks have blind spots, listed in `docs/spec.md` §4.
