# security

Security policy, supported versions, and vulnerability response for GraphPulse.

## Supported versions

The latest `v0.1.x` release receives security fixes. Before 1.0, older minor
releases are not maintained. Each release is built from a tagged commit by the
release workflow and attached to the GitHub release.

## Reporting a vulnerability

Use GitHub private vulnerability reporting:

https://github.com/HEKPYTO/GRAPHPULSE/security/advisories/new

Do not open a public issue for a suspected vulnerability. Include the affected
version, a minimal reproduction, the impact, and any suggested fix.

## Response targets

These are best-effort targets for a single maintainer:

| Severity | Acknowledge | Target fix |
|---|---|---|
| Critical | 3 business days | 14 days |
| High | 3 business days | 30 days |
| Medium or low | 10 business days | next release |

A fix is released as a patch version. The advisory is published after the fix
and the release assets are available.

## Scope

In scope: the CLI, estimator, ingest paths, drift monitor, report generator,
HTTP server, release workflow, and release artifacts.

Out of scope: host hardening, reverse proxies, TLS termination, network
policies, operating system packages, and third-party deployments.

## Dependency and vulnerability process

- The shipped product uses the Go standard library only. `go.mod` has no
  third-party module requirements.
- Dependabot checks Go modules and GitHub Actions weekly.
- `govulncheck` runs in CI on every push and pull request.
- Release builds run the test, race, reproducible-build, and vet gates before
  creating artifacts.
- GitHub Actions are pinned to major versions and reviewed through Dependabot.
- Release binaries are accompanied by SHA-256 checksums and a keyless cosign
  signature. Verification is documented in [release](../release/README.md).

## Release verification

```sh
sha256sum -c checksums.txt
cosign verify-blob checksums.txt \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity "https://github.com/HEKPYTO/GRAPHPULSE/.github/workflows/release.yml@refs/tags/v0.1.0" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com"
```

On macOS, use `shasum -a 256 -c checksums.txt` instead of `sha256sum -c`.

No bug bounty is offered. Reports are handled through the private advisory
process above.
