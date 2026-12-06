# release

Release artifacts, signature verification, reproducibility, and the release
process for GraphPulse.

## Artifacts

Each `vX.Y.Z` tag produces a GitHub release with:

| Asset | Meaning |
|---|---|
| `graphpulse-vX.Y.Z-linux-amd64` | Linux amd64 binary |
| `graphpulse-vX.Y.Z-linux-arm64` | Linux arm64 binary |
| `graphpulse-vX.Y.Z-darwin-amd64` | macOS amd64 binary |
| `graphpulse-vX.Y.Z-darwin-arm64` | macOS arm64 binary |
| `graphpulse-vX.Y.Z-windows-amd64.exe` | Windows amd64 binary |
| `checksums.txt` | SHA-256 for every binary |
| `checksums.txt.sigstore.json` | Keyless cosign bundle for `checksums.txt` |

The tag and the release are created from the same commit. The release workflow
is [.github/workflows/release.yml](../.github/workflows/release.yml).

## Verify a release

```sh
gh release download v0.1.0 --repo HEKPYTO/GRAPHPULSE --dir graphpulse-v0.1.0
cd graphpulse-v0.1.0
sha256sum -c checksums.txt
cosign verify-blob checksums.txt \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity "https://github.com/HEKPYTO/GRAPHPULSE/.github/workflows/release.yml@refs/tags/v0.1.0" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com"
```

On macOS, use `shasum -a 256 -c checksums.txt` instead of `sha256sum -c`.

The cosign identity is the release workflow at the tag. The signature is
keyless and bound to the GitHub Actions OIDC issuer. A changed workflow path or
tag identity fails verification.

## Reproducible build

The release uses the same source, Go toolchain, and build flags as the checked
in scripts. Reproduce a binary from the tag:

```sh
git checkout v0.1.0
VERSION=v0.1.0 OUT=/tmp/graphpulse-linux-amd64 \
  GOOS=linux GOARCH=amd64 ./scripts/build.sh
sha256sum /tmp/graphpulse-linux-amd64
```

`scripts/reproducible-build.sh` builds twice with VCS stamping disabled and
compares SHA-256 digests. `scripts/build.sh` sets `CGO_ENABLED=0`, `-trimpath`,
`-s -w`, and the injected version. Cross-platform binaries are expected to match
when the same Go toolchain and target are used.

## Release process

1. Set the version in `cmd/graphpulse/main.go`, `scripts/build.sh`,
   `scripts/reproducible-build.sh`, and the README status line.
2. Regenerate the report artifacts at the release commit and confirm no diff
   after a second `report --regen`.
3. Run `go test ./...`, `go test -race -short ./...`, `go vet ./...`,
   `scripts/reproducible-build.sh`, and the pinned corpus reproduction.
4. Commit the release preparation and push `main`.
5. Create and push an annotated tag:

```sh
git tag -a v0.1.0 -m "GraphPulse v0.1.0"
git push origin v0.1.0
```

6. The tag workflow builds, signs, and creates a draft release.
7. Verify the draft assets and signature with the commands above.
8. Publish the release notes and the release.

## Versioning

Tags are `vMAJOR.MINOR.PATCH`. Before 1.0, minor releases may change CLI flags,
report fields, or configuration keys; patch releases preserve them. The
compatibility policy is in [operations](../operations/README.md).
