# `supervisord` Configuration Guidelines


Download a prebuilt binary from the [GitHub Releases page](https://github.com/LabNow-ai/supervisord/releases), or build it on Linux with the Go version declared in `src/supervisord/go.mod` or newer:

```shell
go mod tidy
GOOS=linux CGO_ENABLED=0 go build -tags release,nethttpomithttp2 -trimpath -ldflags "-s -w" -o supervisord
```

Released Linux binaries and the Docker image are compressed with [UPX](https://upx.github.io/) (`--best`).
To do the same for your own build run `upx --best supervisord`. A compressed binary is about a third of the
size but takes some tens of milliseconds longer on every start, including each `ctl` call. Build the image with
`--build-arg ENABLE_UPX=false` to skip compression.

## Starting supervisord

Create a configuration file and start supervisord:

```shell
cat > supervisor.conf <<'EOF'
[program:test]
command=/your/program args
EOF

./supervisord -c supervisor.conf
```

When no configuration file is specified with `-c` or `--configuration`, supervisord
searches for one in this order:

1. `./supervisord.ini`
2. `./etc/supervisord.conf`
3. `/etc/supervisord.conf`
4. `/etc/supervisor/supervisord.conf`
5. `../etc/supervisord.conf`
6. `../supervisord.conf`
7. `./supervisord.conf`

Relative paths in this list are resolved from the current working directory, not
the executable's directory. The first existing file is used.

The server uses a path given with `-c` as is. If that file does not exist, the server does
not search the list: it starts with an empty configuration (no programs, no HTTP server).

Show the installed binary version with:

```shell
./supervisord version
```

## Supervisord daemon settings

Following parameters configured in "supervisord" section:

- **logfile**. Where to put log of supervisord itself.
- **logfile_maxbytes**. Rotate log-file after it exceeds this length.
- **logfile_backups**. Number of rotated log-files to preserve.
- **loglevel**. Logging verbosity, can be trace, debug, info, warning, error, fatal and panic (according to documentation of module used for this feature). Defaults to info.
- **pidfile**. Full path to file containing process id of current supervisord instance.
- **minfds**. Reserve at least this amount of file descriptors on supervisord startup. (Rlimit nofiles).
- **minprocs**. Reserve at least this amount of processes resource on supervisord startup. (Rlimit noproc).
- **identifier**. Identifier of this supervisord instance. Required if there is more than one supervisord run on one machine in same namespace.

## HTTP server and daemon mode

`/log/<program>/` serves the log files of that program (including rotated ones) and no other file of the directory. Devices such as `/dev/stdout` are not exposed.

The HTTP server can use a Unix domain socket or TCP. Basic authentication is optional.

- Configure a Unix domain socket in `[unix_http_server]`.
- Configure TCP in `[inet_http_server]`.
- If neither HTTP server section is configured, no HTTP server is started.

Example TCP configuration:

```ini
[inet_http_server]
port=127.0.0.1:9001
username=test1
password=thepassword

[supervisorctl]
serverurl=http://127.0.0.1:9001
```

Start supervisord as a daemon with:

```shell
./supervisord -c supervisor.conf -d
```

The command returns immediately and the daemon writes the `pidfile` set in `[supervisord]`.
A second start with the same pid file fails. Do not use `-d` in a container, where
supervisord should stay in the foreground.

The `supervisord ctl` commands require an enabled HTTP server in `[inet_http_server]` and a correctly configured `serverurl`. Unix domain sockets are not currently supported for this purpose.

The server URL is detected in the following order:

- Use `-s` or `--serverurl` if supplied.
- Use `serverurl` from `[supervisorctl]` if `-c` is supplied.
- Search the autodetected configuration file for `[supervisorctl]` and use its `serverurl`.
- Fall back to `http://localhost:9001`.

Available `ctl` commands include:

```shell
supervisord ctl status
supervisord ctl status program-1 program-2...
supervisord ctl status group:*
supervisord ctl stop program-1 program-2...
supervisord ctl stop group:*
supervisord ctl stop all
supervisord ctl start program-1 program-2...
supervisord ctl start group:*
supervisord ctl start all
supervisord ctl shutdown
supervisord ctl reload
supervisord ctl signal <signal_name> <process_name> <process_name> ...
supervisord ctl signal all
supervisord ctl pid <process_name>
supervisord ctl fg <process_name>
```

## Supervised program settings

Supervised program settings configured in [program:programName] section and include these options:

- **command**. Command for supervision. It can be given as full path to executable or can be calculated via PATH variable. Command line parameters also should be supplied in this string.
- **process_name**. the process name
- **numprocs**. number of process
- **numprocs_start**. ?? (not supported)
- **autostart**. Should be supervised command run on supervisord start? Defaults to **true**.
- **startsecs**. The total number of seconds which the program needs to stay running after a startup to consider the start successful (moving the process from the STARTING state to the RUNNING state). Set to 0 to indicate that the program needn’t stay running for any particular amount of time.
- **startretries**. The number of serial failure attempts that supervisord will allow when attempting to start the program before giving up and putting the process into an FATAL state. See Process States for explanation of the FATAL state.
- **autorestart**. Automatically re-run supervised command if it dies.
- **exitcodes**. The list of “expected” exit codes for this program used with autorestart. If the autorestart parameter is set to unexpected, and the process exits in any other way than as a result of a supervisor stop request, supervisord will restart the process if it exits with an exit code that is not defined in this list.
- **stopsignal**. Signal to send to command to gracefully stop it. If more than one stopsignal is configured, when stoping the program, the supervisor will send the signals to the program one by one with interval "stopwaitsecs". If the program does not exit after all the signals sent to the program, supervisord will kill the program.
- **stopwaitsecs**. Amount of time to wait before sending SIGKILL to supervised command to make it stop ungracefully.
- **stdout_logfile**. Where STDOUT of supervised command should be redirected. (Particular values described lower in this file).
- **stdout_logfile_maxbytes**. Log size after exceed which log will be rotated.
- **stdout_logfile_backups**. Number of rotated log-files to preserve.
- **redirect_stderr**. Should STDERR be redirected to STDOUT.
- **stderr_logfile**. Where STDERR of supervised command should be redirected. (Particular values described lower in this file).
- **stderr_logfile_maxbytes**. Log size after exceed which log will be rotated.
- **stderr_logfile_backups**. Number of rotated log-files to preserve.
- **environment**. List of VARIABLE=value to be passed to supervised program. It has higher priority than `envFiles`.
- **envFiles**. List of .env files to be loaded and passed to supervised program.
- **priority**. The relative priority of the program in the start and shutdown ordering
- **user**. Sudo to this USER or USER:GROUP right before exec supervised command.
- **directory**. Jump to this path and exec supervised command there.
- **stopasgroup**. Also stop this program when stopping group of programs where this program is listed.
- **killasgroup**. Also kill this program when stopping group of programs where this program is listed.
- **restartpause**. Wait (at least) this amount of seconds after stopping suprevised program before start it again.
- **restart_when_binary_changed**. Boolean value (false or true) to control if the supervised command should be restarted when its executable binary changes. Defaults to false.
- **restart_cmd_when_binary_changed**. The command to restart the program if the program binary itself is changed.
- **restart_signal_when_binary_changed**. The signal sent to the program for restarting if the program binary is changed.
- **restart_directory_monitor**. Path to be monitored for restarting purpose.
- **restart_file_pattern**. If a file changes under restart_directory_monitor and filename matches this pattern, the supervised command will be restarted.
- **restart_cmd_when_file_changed**. The command to restart the program if any monitored files under **restart_directory_monitor** with pattern **restart_file_pattern** are changed.
- **restart_signal_when_file_changed**. The signal will be sent to the proram, such as Nginx, for restarting if any monitored files under **restart_directory_monitor** with pattern **restart_file_pattern** are changed.
- **depends_on**. Define supervised command start dependency. If program A depends on program B, C, the program B, C will be started before program A. Example:

```ini
[program:A]
depends_on = B, C

[program:B]
...
[program:C]
...
```

## Scheduled programs (cron)

Add `cron` to a `[program:*]` section to start that program on a schedule. Cron programs run in the local time zone of the supervisord process.

```ini
[program:backup]
command=/app/backup.sh
cron=0 2 * * *
cron_timeout=600
autostart=false
directory=/app
```

### Schedule syntax

Both standard five-field expressions and six-field expressions with leading seconds are supported:

```text
5 fields: minute hour day-of-month month day-of-week
6 fields: second minute hour day-of-month month day-of-week
```

Examples:

- `0 2 * * *`: every day at 02:00.
- `*/5 * * * *`: every five minutes.
- `0 */5 * * * *`: every five minutes on the second 0 (six-field form).
- `@daily`: once a day.
- `@hourly`: once an hour.
- `@every 10m`: every 10 minutes.

`@yearly`, `@monthly`, `@weekly`, `@daily`, `@hourly`, and `@every <duration>` descriptors are supported.

### Cron program behavior

- **`cron`** is the schedule expression. An invalid schedule prevents that program from being registered.
- **`cron_timeout`** is a maximum run duration in seconds, counted from the trigger. `0` means unlimited. Expiration stops the current run.
- **`autostart`** defaults to `false` for cron programs. With `autostart=true` the program also runs once when supervisord starts; a reload does not run it again unless its settings changed.
- **`stopasgroup`** (and therefore `killasgroup`) defaults to `true` for cron programs, so `cron_timeout` and `stop` also end the children of a shell script.
- Bulk starts (`start all`, `start group:*`, start group) skip cron programs. Name a program to start it by hand.
- `ctl update` neither starts nor interrupts cron programs. See [Applying changes with `ctl update`](#applying-changes-with-ctl-update).
- A run is **successful** only if it exits with `0`. Set `exitcodes` to accept other codes.
- **`cron_failure_action`** is a command started when a run fails or times out, with the environment variables `SUPERVISOR_PROCESS_NAME`, `SUPERVISOR_GROUP_NAME`, `CRON_STATUS` (`failed` or `timeout`) and `CRON_EXIT_CODE`. It is not run in a shell (use `sh -c '...'` if needed) and is killed after one minute. Set it in `[program-default]` to cover every program, including API-managed jobs.
- The last 20 runs of each cron program are kept in memory. They are lost when supervisord restarts or the program is recreated by a configuration change.
- **`startsecs`** defaults to `0` for cron programs, so a short successful run is not treated as a start failure.
- **`autorestart`** defaults to `false` for cron programs. Failed runs wait for the next scheduled trigger unless `autorestart=true` or another explicit value is configured.
- A new trigger is skipped when the previous run is still starting or running.
- `stop`, `stopall`, or shutdown ends the current run, but only the shutdown stops schedule registration. Stopping a program alone does not cancel its future schedule.
- Restarting with `oneshot=true` is allowed for scheduled runs; a finished oneshot run can execute again on later triggers.
- Missed runs are not replayed when supervisord is stopped or unavailable. The next scheduled activation is calculated after the scheduler starts again.

### Cron REST API

The cron API is available below the HTTP server only. It supports:

| Method | Path | Purpose |
|--------|------|---------|
| `GET` | `/cron/list` | List cron programs and their schedule, state, exit status, next run, and last trigger. |
| `POST` | `/cron/{name}/run` | Trigger a run immediately. |
| `GET` | `/cron/{name}/history` | Recent runs, newest first: trigger, start, end, status, exit code. |
| `PUT` | `/cron/{name}` | Create or update an API-managed cron job. |
| `DELETE` | `/cron/{name}` | Delete an API-managed cron job. |

`POST /cron/{name}/run` returns `202` when started and `409` if the previous run is still active.

#### Enabling API job management

To enable create/update/delete operations, configure both HTTP basic authentication and a cron job directory:

```ini
[supervisord]
cron_conf_dir=%(here)s/cron.d

[inet_http_server]
port=127.0.0.1:9001
username=admin
password=secret

[include]
files=cron.d/*.conf
```

`cron_conf_dir` may be absolute or relative to the main configuration file. It must contain or create files matched by `[include]`; otherwise API writes are rolled back and rejected.

Without an HTTP username/password, API job management is forbidden. `GET` and manual `POST` may still be available under the HTTP server's authentication, depending on the server configuration.

#### Create or update a job

```bash
curl -u admin:secret -X PUT http://127.0.0.1:9001/cron/cleanup \
  -H 'Content-Type: application/json' \
  -d '{
    "schedule": "0 3 * * *",
    "command": "/app/cleanup.sh",
    "directory": "/app",
    "timeout": 300
  }'
```

The JSON fields are:

- `schedule` (required): cron expression or descriptor.
- `command` (required): supervisord program command.
- `directory` (optional): working directory.
- `timeout` (optional): seconds; `0` means unlimited.

Job names contain at most 64 characters, start with an ASCII letter or digit, and may contain only ASCII letters, digits, `_`, or `-` (matching `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`). API-created files are named `cron-<name>.conf` in `cron_conf_dir` and contain a `[program:<name>]` section with `autostart=false`, `autorestart=false`, `startsecs=0`, and `cron_timeout=<timeout>`.

API validation rejects missing or invalid schedules and commands, negative or control-character-containing values, interpolation expressions containing `%(...)`, and names that conflict with an existing non-API program. Creating or updating a job affects only the matching API-managed program. An update does not interrupt a run in progress; the new settings apply from the next run.

Delete a job:

```bash
curl -u admin:secret -X DELETE http://127.0.0.1:9001/cron/cleanup
```

DELETE removes both the cron configuration file and the running program registration. It does not delete a program defined outside `cron_conf_dir`.

## Set default parameters for all supervised programs

All common parameters that are identical for all supervised programs can be defined once in "program-default" section and omitted in all other program sections.

In example below the VAR1 and VAR2 environment variables apply to both test1 and test2 supervised programs:

```ini
[program-default]
environment=VAR1="value1",VAR2="value2"
envFiles=global.env,prod.env

[program:test1]
...

[program:test2]
...

```

## Group

Section "group" is supported and you can set "programs" item

## Applying changes with `ctl update`

`ctl update [group...]` compares the configuration files with what is running, group by group.
A program outside any `[group:x]` section is a group of its own.

- A group **changed** if a program in it was added, removed or modified, or its `programs` list
  changed. The whole group is updated: programs which left it are stopped and removed, and all its
  services are restarted, including the unmodified ones.
- A **new** group starts its services with `autostart=true`.
- A **removed** group is stopped and removed.

## Events

Supervisord 3.x defined events are supported partially. Now it supports following events:

- all process state related events
- process communication event
- remote communication event
- tick related events
- process log related events

## Logs

Supervisord can redirect stdout and stderr ( fields stdout_logfile, stderr_logfile ) of supervised programs to:

- **/dev/null**. Ignore the log - send it to /dev/null.
- **/dev/stdout**. Write log to STDOUT.
- **/dev/stderr**. Write log to STDERR.
- **syslog**. Send the log to local syslog service.
- **syslog @[protocol:]host[:port]**. Send log events to remote syslog server. Protocol must be "tcp" or "udp", if missing, "udp" assumed. If port is missing, for "udp" protocol, it's defaults to 514 and for "tcp" protocol, it's value is 6514.
- **file name**. Write log to specified file.

Multiple log files can be configured for the stdout_logfile and stderr_logfile with ',' as delimiter. For example:

```ini
stdout_logfile = test.log, /dev/stdout
```

### syslog settings

To write the log to syslog, following additional parameter can be set like:

```ini
syslog_facility=local0
syslog_tag=test
syslog_stdout_priority=info
syslog_stderr_priority=err
```

- **syslog_facility**, can be one of(case insensitive): KERNEL, USER, MAIL, DAEMON, AUTH, SYSLOG, LPR, NEWS, UUCP, CRON, AUTHPRIV, FTP, LOCAL0~LOCAL7
- **syslog_stdout_priority**, can be one of(case insensitive): EMERG, ALERT, CRIT, ERR, WARN, NOTICE, INFO, DEBUG
- **syslog_stderr_priority**, can be one of(case insensitive): EMERG, ALERT, CRIT, ERR, WARN, NOTICE, INFO, DEBUG

## Web GUI

Supervisord has builtin web GUI: you can start, stop & check the status of program from the GUI. Following picture shows the default web GUI:

![screenshot of webui](https://raw.githubusercontent.com/LabNow-ai/supervisord/main/doc/go_supervisord_gui.png)

Please note that in order to see|use Web GUI you should configure it in /etc/supervisord.conf both in [inet_http_server] (and|or [unix_http_server] if you prefer unix domain socket) and [supervisorctl]:

```ini
[inet_http_server]
port=127.0.0.1:9001
;username=test1
;password=thepassword

[supervisorctl]
serverurl=http://127.0.0.1:9001
```

## Usage from a Docker container

supervisord is compiled inside a Docker image to be used directly inside another image, from the Docker Hub version.

```Dockerfile
FROM debian:latest
COPY --from=labnow/supervisord:ubuntu /opt/supervisord /opt/supervisord
CMD ["/opt/supervisord/supervisord"]
```

## Integrate with Prometheus

The Prometheus node exporter supported supervisord metrics are now integrated into the supervisor. So there is no need to deploy an extra node_exporter to collect the supervisord metrics. To collect the metrics, the port parameter in section "inet_http_server" must be configured and the metrics server is started on the path /metrics of the supervisor http server.

For example, if the port parameter in "inet_http_server" is "127.0.0.1:9001" and then the metrics server should be accessed in url "http://127.0.0.1:9001/metrics"

If `username` and `password` are set on the HTTP server, `/metrics` requires them too
(configure `basic_auth` in the Prometheus scrape job).

## Register service

Autostart supervisord after os started. Look up supported platforms at [kardianos/service](https://github.com/kardianos/service).

```Shell
# install
sudo supervisord service install -c full_path_to_conf_file
# uninstall
sudo supervisord service uninstall
# start
supervisord service start
# stop
supervisord service stop
```
