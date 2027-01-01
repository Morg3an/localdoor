# localdoor

See which local services on your Linux machine a web page could reach if it got past the browser's local-network prompt.

![localdoor guide walking through the results of three local test servers](https://raw.githubusercontent.com/Morg3an/localdoor/main/docs/demo.gif)

*Recorded against test servers made for this demo.*

Dev servers, AI tools and media apps often listen on `localhost` without a login. Up-to-date Chrome and Firefox ask you before a website may talk to them. localdoor looks at what is left when that prompt is allowed, missing or bypassed: does the service itself turn a foreign website away?

This has gone wrong before: [CVE-2026-22812](https://github.com/anomalyco/opencode/security/advisories/GHSA-vxw4-wv6m-9hhh) let any website run commands through a coding tool's local server, until version 1.0.216 fixed it.

## What it does
1. Reads the list of listening TCP ports from the Linux kernel.
2. Sends a `GET /` to find the services that speak HTTP, then sends those a few more `GET`, `OPTIONS` and WebSocket upgrade requests.
3. Prints one verdict per service. Each gap comes with its meaning in plain words, a fix if you wrote the app and one if you only run it.

`localdoor guide` scans once and shows the results one gap at a time, with a short story of how each could be used.

It only contacts this machine: you can't give it a host name or an address. It sends no passwords, cookies or tokens, writes no files, sends no telemetry and needs no root. Without root, it shows services of other users as `unknown`.

Ten ports of well-known services that aren't HTTP, such as SSH and PostgreSQL, get no request at all. Any other service that isn't HTTP may log an odd line.

**It is not proof of safety.** localdoor tests `/` and five common WebSocket paths, and nothing else. "No gap found" means exactly that. An app that changes something on a plain `GET /` would do so here too, as it would in a browser.

## Install
You need Linux on x86_64 (`amd64`) or `arm64`. The arm64 build is cross-compiled; the tests run on x86_64 only.

```bash
V=v0.2.0; F=localdoor-$V-linux-amd64.tar.gz   # or arm64
U=https://github.com/Morg3an/localdoor/releases/download/$V
curl -fL -O "$U/$F" -O "$U/$F.sigstore.json" -O "$U/SHA256SUMS"
```

Verify it (next section), then:

```bash
tar -xzf "$F"
install -D -m 755 "${F%.tar.gz}/localdoor" ~/.local/bin/localdoor
localdoor version
```

If the shell can't find `localdoor`, add `~/.local/bin` to your `PATH`. To uninstall, delete that one file.

### Verify a download
The release workflow of this repo signs every file with [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) (version 3). There is no key to steal: the signature names the workflow and the tag.

```bash
sha256sum -c --ignore-missing SHA256SUMS
cosign verify-blob "$F" --bundle "$F.sigstore.json" \
  --certificate-identity "https://github.com/Morg3an/localdoor/.github/workflows/release.yml@refs/tags/$V" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
gh attestation verify "$F" --repo Morg3an/localdoor \
  --signer-workflow Morg3an/localdoor/.github/workflows/release.yml   # optional: build provenance, needs the GitHub CLI
```

The release also has an SBOM, a list of what is inside the x86_64 binary (`localdoor-v0.2.0.spdx.json`). The build is reproducible: `make release VERSION=v0.2.0` on a clean checkout of the tag gives the same `SHA256SUMS`, if your `tar` and `gzip` write the same bytes as the release machine's.

## Use
```bash
localdoor                    # check every listening service
localdoor 3000 8080          # only these ports
localdoor guide              # scan once, then walk through the results with the keyboard
localdoor -json              # the same report for scripts
localdoor list               # only list the services, send nothing
localdoor checks             # the five checks
localdoor explain ws-rebind  # what a check tests, what a gap means and how to fix it
```

| Verdict | Meaning |
|---|---|
| Open to your network | It listens beyond this machine. Other devices can reach it unless a firewall blocks it |
| Only the browser's prompt protects this | It answered to another site's name, let another site read its replies, or accepted a WebSocket from another site |
| Not checked | The web checks couldn't run, and the reason is given: for example, it doesn't speak HTTP, didn't answer in time, or is a database or similar port that localdoor leaves alone |
| No gap found | The checks found nothing. Any check without a clear answer is listed as `unclear` |

| Exit code | Meaning |
|---|---|
| 0 | Finished, no gap found. Some services may be "not checked" |
| 1 | At least one service has a gap: one of the first two verdicts |
| 2 | Wrong usage, or it couldn't finish |

`localdoor guide` needs a terminal window of at least 55 by 12, and gives 0 when you quit, whatever it found. In scripts, use `localdoor -json`.

A report lists your process names and ports, so look through it before you share it.

## Known limits
- Linux only. Services inside a container's own network aren't seen, only ports that have a listener on this machine.
- A gap can be a false positive, and a pass can miss something. [`docs/spec.md`](https://github.com/Morg3an/localdoor/blob/main/docs/spec.md) §4 lists the known cases.
- A `pass` for `http-origin` means other sites can't **read** the replies. A request they send may still be processed.

## More
- [`docs/spec.md`](https://github.com/Morg3an/localdoor/blob/main/docs/spec.md): every request, verdict and output format
- [`docs/security.md`](https://github.com/Morg3an/localdoor/blob/main/docs/security.md): what could go wrong with localdoor itself
- [`docs/research.md`](https://github.com/Morg3an/localdoor/blob/main/docs/research.md): what browsers do today, with sources
- [`SECURITY.md`](https://github.com/Morg3an/localdoor/blob/main/SECURITY.md): how to report a problem
- [`CHANGELOG.md`](CHANGELOG.md)

Build it yourself with Go 1.27: `make build` writes `bin/localdoor`. `make check` runs the tests.

[MIT licence](LICENSE)
