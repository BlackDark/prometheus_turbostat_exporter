# Configuration

Set environment variables, directly or in a `.env` file:

- `TURBOSTAT_EXPORTER_LOG_LEVEL`: Set logging level (`debug` or `info`).
- `TURBOSTAT_EXPORTER_DEFAULT_COLLECT_SECONDS`: Default interval for data collection.
- `TURBOSTAT_EXPORTER_DEBUG_CAT_EXEC`: If set to `true`, uses a test mode with sample data.
- `TURBOSTAT_COLLECT_IN_BACKGROUND`: Enables background data collection if set to `true`.
- `TURBOSTAT_COLLECT_IN_BACKGROUND_INTERVAL`: Interval for background data collection.
- `TURBOSTAT_LISTEN_ADDR`: Address/port the HTTP server listens on (default `0.0.0.0:9101`).
- `TURBOSTAT_BASIC_AUTH_ENABLED`: Enable HTTP basic auth on `/metrics` if set to `true`.
- `TURBOSTAT_BASIC_AUTH_USERNAME` / `TURBOSTAT_BASIC_AUTH_PASSWORD`: Required when basic auth is enabled.

## Collection status

| Metric | Value |
|---|---|
| `turbostat_collect_success` | `1` if the last collection succeeded, `0` if it failed. |
| `turbostat_last_success_timestamp_seconds` | Unix time of the last successful collection, `0` if there was none. |

A collection fails when turbostat exits with an error, prints output that cannot
be parsed, or runs more than 10 seconds longer than
`TURBOSTAT_EXPORTER_DEFAULT_COLLECT_SECONDS`. The `turbostat_*` measurements are
then left out until a collection succeeds again, and `/metrics` still returns
`200`. To alert on it, use `turbostat_collect_success == 0`. In background mode,
`time() - turbostat_last_success_timestamp_seconds` also catches a collector that
stopped updating.

Without background mode, scrapes that arrive during a collection wait for it
instead of starting their own.

## Kubernetes and Helm

A Helm chart is available at [`helm/turbostat-exporter`](../helm/turbostat-exporter),
published as an OCI artifact:

```bash
helm install turbostat-exporter oci://ghcr.io/blackdark/charts/turbostat-exporter --version 0.1.1 # x-release-please-version
```

It deploys turbostat-exporter as a **DaemonSet** (one pod per node, since
turbostat reads host hardware counters rather than per-container state).

Unlike the plain Docker command, the chart does **not** use
`--privileged`. turbostat needs to read `/dev/cpu/*/msr`, which on a stock
kernel is `root:root` mode `0600`, and the kernel's msr driver additionally
requires the `CAP_SYS_RAWIO` capability regardless of UID - so by default the
chart runs the container as root with only `SYS_RAWIO`/`SYS_ADMIN` added to
an otherwise fully-dropped capability set (`privileged: false`,
`readOnlyRootFilesystem: true`, seccomp `RuntimeDefault`). It also creates
**no Kubernetes RBAC** (no Role/ClusterRole) - the app never talks to the
Kubernetes API. See the [chart README](../helm/turbostat-exporter/README.md#why-this-chart-needs-elevated-permissions)
for the full rationale and for how to reduce this further if your hosts
already restrict msr access differently.

## Example scrape output

Part of the output from the scrape:

```txt
...
# HELP turbostat_cores 
# TYPE turbostat_cores gauge
turbostat_cores{core="0",package="0",type="avg_mhz"} 23
turbostat_cores{core="0",package="0",type="bzy_mhz"} 1228
turbostat_cores{core="0",package="0",type="c1"} 2
turbostat_cores{core="0",package="0",type="c1e"} 275
turbostat_cores{core="0",package="0",type="c3"} 0
...
```
