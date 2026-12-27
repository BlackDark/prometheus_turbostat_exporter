<div align="center">

# Prometheus Turbostat Exporter

**Prometheus exporter for turbostat: CPU C-states, package states and frequencies on Linux.**<br>
See how deeply your CPUs sleep, per core and per package, in Grafana.

[![CI](https://github.com/BlackDark/prometheus_turbostat_exporter/actions/workflows/build.yml/badge.svg)](https://github.com/BlackDark/prometheus_turbostat_exporter/actions/workflows/build.yml)
[![Release](https://img.shields.io/github/v/release/BlackDark/prometheus_turbostat_exporter)](https://github.com/BlackDark/prometheus_turbostat_exporter/releases/latest)
[![License](https://img.shields.io/github/license/BlackDark/prometheus_turbostat_exporter)](LICENSE)

[Configuration](docs/configuration.md) · [Contributing](CONTRIBUTING.md)

</div>

## Why

`turbostat` shows CPU power states in a terminal, with no history to compare before and after a tuning change.

- **All columns**: metrics are registered from whatever turbostat reports on your CPU.
- **Background mode**: collect on an interval instead of on each scrape.
- **Collection status**: a failed turbostat run shows up [as a metric](docs/configuration.md#collection-status) instead of stopping the exporter.
- **Optional basic auth** on `/metrics`.
- **Dashboards**: in [dashboards/](dashboards) or [on Grafana.com](https://grafana.com/grafana/dashboards/23537).

## Install

```bash
docker run -d -p 9101:9101 --privileged ghcr.io/blackdark/prometheus_turbostat_exporter:latest
sleep 5
curl http://localhost:9101/metrics
```

It needs `--privileged` to read the CPU registers. Binaries are on the [releases page](https://github.com/BlackDark/prometheus_turbostat_exporter/releases).

For Kubernetes, the Helm chart runs one pod per node with only the capabilities turbostat needs:

```bash
helm install turbostat-exporter oci://ghcr.io/blackdark/charts/turbostat-exporter --version 0.1.1 # x-release-please-version
```

Details: [docs/configuration.md](docs/configuration.md#kubernetes-and-helm).

## More

- [Contributing](CONTRIBUTING.md): build, tests and releases. Issues and PRs are welcome.

---

<p align="center">
<a href="https://github.com/BlackDark/prometheus_turbostat_exporter/issues/new">Report a bug</a> · License: <a href="LICENSE">MIT</a>
</p>
