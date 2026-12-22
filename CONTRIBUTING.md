# Contributing

`mise run check` runs format, vet, golangci-lint and tests. After changing workflows, run `mise run zizmor`.

## Build from source

```bash
go build -o turbostat_exporter
```

## Releasing

Two independent things can be released from this repository:

- **The application**: push a tag matching `v*.*.*` (e.g. `v1.2.3`). This
  triggers `.github/workflows/build.yml` (binaries attached to a GitHub
  Release) and `.github/workflows/docker.yml` (multi-tag image pushed to
  `ghcr.io/blackdark/prometheus_turbostat_exporter`).
- **The Helm chart**: bump `version` in
  [`helm/turbostat-exporter/Chart.yaml`](helm/turbostat-exporter/Chart.yaml),
  then push a tag matching `helm-vX.Y.Z` matching that version (e.g. bump to
  `0.2.0` and tag `helm-v0.2.0`). This triggers
  `.github/workflows/helm.yml`, which refuses to run if the tag and
  `Chart.yaml` version don't match, then packages the chart, pushes it to
  `oci://ghcr.io/blackdark/charts/turbostat-exporter`, and attaches the
  packaged `.tgz` to a GitHub Release.

The chart's version is intentionally independent from the application's
version: `image.tag` in `values.yaml` selects the image, and `appVersion` in
`Chart.yaml` is only the fallback when that tag is empty. A chart-only fix doesn't force an
application release, and vice versa.
