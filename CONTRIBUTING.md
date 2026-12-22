# Contributing

`mise run check` runs format, vet, golangci-lint and tests. After changing workflows, run `mise run zizmor`.

## Build from source

```bash
go build -o turbostat_exporter
```

## Releasing

release-please keeps two release PRs, one per part. Merging one tags and publishes it:

- **The application** (`vX.Y.Z`): binaries on the GitHub release and the image at
  `ghcr.io/blackdark/prometheus_turbostat_exporter`.
- **The Helm chart** (`helm-vX.Y.Z`, commits under `helm/`): pushed to
  `oci://ghcr.io/blackdark/charts/turbostat-exporter` and attached to the GitHub release.

A release PR starts no CI by itself: close and reopen it. To publish an existing tag again,
run the workflow with that `tag`.

The chart's version is intentionally independent from the application's
version: `image.tag` in `values.yaml` selects the image, and `appVersion` in
`Chart.yaml` is only the fallback when that tag is empty. A chart-only fix doesn't force an
application release, and vice versa.

If publishing fails, use **Re-run failed jobs**, or run `build.yml`, `docker.yml` or `helm.yml` from `main` with the tag. **Re-run all jobs** publishes nothing, because the release already exists.
