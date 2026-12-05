# src

The estimator core lives here as small standard-library packages.

| Package | Role |
|---|---|
| `config` | TOML subset reader for estimator and corpus files |
| `ingest` | One-pass edge reader with raw-input SHA-256 |
| `synth` | Deterministic Barabasi-Albert stream generator |
| `mem` | Peak RSS probe for macOS and Linux |
| `estimator` | Bounded-memory one-pass NDCC and WDCC estimator |
| `oracle` | Offline exact bins for calibration |
| `rhas` | Relative Hausdorff style distance between bin maps |
