include tools/versions.env

GO ?= go
# Fedora's Go defaults to GOTOOLCHAIN=local; let go.mod's toolchain line fetch the pinned,
# checksum-verified compiler, and put that go first on PATH: analysers (govulncheck) call `go`
# themselves and fail on an older one. Also GOPATH/bin, where `make tools` installs.
export GOTOOLCHAIN ?= auto
export PATH := $(shell GOTOOLCHAIN=auto $(GO) env GOROOT)/bin:$(shell $(GO) env GOPATH)/bin:$(PATH)

.PHONY: check test lint sec build tools release

# Fast: the Stop hook runs this.
check:
	$(GO) vet ./...
	$(GO) test ./...

# -race needs cgo (gcc), so it is the one place CGO_ENABLED isn't forced to 0.
test:
	$(GO) test -race ./...

lint:
	@out=$$(gofumpt -l .) || exit 1; if [ -n "$$out" ]; then echo "gofumpt needed:"; echo "$$out"; exit 1; fi
	$(GO) vet ./...
	staticcheck ./...
	golangci-lint run

sec:
	govulncheck ./...
	gosec ./...
	osv-scanner scan source -r .
	semgrep scan --error --config p/golang --config p/secrets --config p/owasp-top-ten
	trivy fs --exit-code 1 --severity HIGH,CRITICAL --scanners vuln,secret,misconfig --skip-files .env .
	gitleaks git --redact

# VERSION: the release tag; empty uses the version Go records in the binary.
VERSION ?=
build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "-X main.release=$$VERSION" -o bin/localdoor ./cmd/localdoor

# Go tools via go install; golangci-lint, trivy and semgrep via the release script.
tools:
	./tools/install-release-tools.sh
	$(GO) install mvdan.cc/gofumpt@$(GOFUMPT_VERSION)
	$(GO) install honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION)
	$(GO) install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)
	$(GO) install github.com/securego/gosec/v2/cmd/gosec@$(GOSEC_VERSION)
	$(GO) install github.com/google/osv-scanner/v2/cmd/osv-scanner@$(OSV_SCANNER_VERSION)
	$(GO) install github.com/zricethezav/gitleaks/v8@$(GITLEAKS_VERSION)

# Release tarballs + SHA256SUMS in dist/, reproducible.
release:
	./tools/release.sh "$$VERSION"
