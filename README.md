# Go Implementation of Supervisord

[![License](https://img.shields.io/badge/License-MIT-green.svg)](https://github.com/LabNow-ai/supervisord/blob/main/LICENSE)
[![GitHub Workflow Status](https://img.shields.io/github/actions/workflow/status/LabNow-ai/supervisord/ci.yml?branch=main)](https://github.com/LabNow-ai/supervisord/actions/workflows/ci.yml)
[![Recent Code Update](https://img.shields.io/github/last-commit/LabNow-ai/supervisord.svg)](https://github.com/LabNow-ai/supervisord/stargazers)

If you find this project useful, please consider giving it a star: [![GitHub Stars](https://img.shields.io/github/stars/LabNow-ai/supervisord.svg?label=Stars)](https://github.com/LabNow-ai/supervisord/stargazers)

Discussion and contributions are welcome:
[![Join the Discord Chat](https://img.shields.io/badge/Discuss_on-Discord-green)](https://discord.gg/kHUzgQxgbJ)
[![Open an Issue on GitHub](https://img.shields.io/github/issues/LabNow-ai/supervisord)](https://github.com/LabNow-ai/supervisord/issues)

## Overview

`supervisord` is a Go implementation of [supervisord](http://supervisord.org) that manages processes from a configuration file without requiring a Python runtime. In addition to keeping long-running services healthy, it includes a built-in cron scheduler for running programs on a recurring schedule, so scheduled jobs can be managed alongside supervised processes.

The project is forked from [ochinchina/supervisord](https://github.com/ochinchina/supervisord), with thanks to its maintainers and contributors.

## Key features

- **Process supervision**: configure programs, priorities, dependencies, restart policies, lifecycle hooks, logs, and process groups.
- **Scheduled jobs**: run programs on cron schedules using standard expressions or descriptors, with overlap protection and configurable timeouts.
- **Control interfaces**: manage processes through `supervisord ctl`, the Web UI, XML-RPC, and the HTTP API, which also supports managing cron jobs.
- **Observability**: redirect process logs, send events and syslog output, and expose Prometheus metrics.
- **Deployment**: run directly on Linux, as a daemon or OS service, or inside a container.
- **Configuration**: support INI-style configuration, included files, environment files, groups, and Docker-friendly settings.

See [DeepWiki](https://deepwiki.com/LabNow-ai/supervisord) for additional project documentation.

## Installation and build

Download a prebuilt binary from the [GitHub Releases page](https://github.com/LabNow-ai/supervisord/releases), or use the following shell command:

```shell
   OS="linux" && ARCH="amd64" \
&& VER_SUPERVISORD=$(curl -sL https://github.com/LabNow-ai/supervisord/releases.atom | grep "releases/tag" | head -1 | grep -Po '(\d[\d|.]+)') \
&& URL_SUPERVISORD="https://github.com/LabNow-ai/supervisord/releases/download/v${VER_SUPERVISORD}/supervisord_${VER_SUPERVISORD}_${OS}_${ARCH}.tar.gz" \
&& echo "Downloading Supervisord ${VER_SUPERVISORD} from ${URL_SUPERVISORD}" \
&& curl -o /tmp/TMP.tgz -sL $URL_SUPERVISORD && tar -C ./ -xzf /tmp/TMP.tgz && rm /tmp/TMP.tgz \
&& ./supervisord version
```

Create `supervisor.conf` and start supervisord:

```ini
[program:test]
command = /your/program args
```

```shell
./supervisord -c supervisor.conf
./supervisord version
```

For a scheduled program, add `cron`:

```ini
[program:backup]
command=/app/backup.sh
cron=0 2 * * *
cron_timeout=600
```

To run as a daemon with the Web UI and HTTP control API, enable an HTTP server:

```ini
[inet_http_server]
port=127.0.0.1:9001
username=admin
password=secret
```

```shell
./supervisord -c supervisor.conf -d
./supervisord ctl status
./supervisord ctl start backup
./supervisord ctl stop backup
```

## Configuration

Detailed configuration options, cron syntax and lifecycle behavior, and cron REST API usage are documented in [doc/doc-config.md](./doc/doc-config.md).
