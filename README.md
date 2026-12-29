# Introduction

[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![GitHub Releases](https://img.shields.io/github/v/release/SebastianOehm/unraid-motd)](https://github.com/SebastianOehm/unraid-motd/releases)
[![Last Commit](https://img.shields.io/github/last-commit/SebastianOehm/unraid-motd)](https://github.com/SebastianOehm/unraid-motd/commits/main/)
![GitHub Downloads (all assets, all releases)](https://img.shields.io/github/downloads/SebastianOehm/unraid-motd/total)
![GitHub Downloads (all assets, latest release)](https://img.shields.io/github/downloads/SebastianOehm/unraid-motd/latest/total)

Continuation of [dkaser/unraid-motd](https://github.com/dkaser/unraid-motd) by Derek Kaser, which is archived and no longer maintained. That plugin is based on [cosandr/go-motd](https://github.com/cosandr/go-motd) by Andrei Costescu. Existing installs of the original plugin update to this version automatically.

Planned ideas are collected in the [roadmap](ROADMAP.md) (no guarantee that all of them will be implemented).

## Configuration

Configuration can be stored at `/boot/config/plugins/motd/config.yaml`.

To view the full configuration, run `motd --dump-config`

All options, defaults and module behavior are described in detail in the [configuration reference](CONFIGURATION.md).

### Settings page

The configuration can also be edited in the webGUI under **Settings → MOTD**. If no `config.yaml` exists yet, the page shows the defaults.

- **Modules** is a table of the modules, each table row is one row of the MOTD. Drag modules to arrange them, **✕** removes one and **+** under **Not shown** adds one. The table changes only `global.display` in the YAML below it. All other options are edited in the YAML. See [Layout](CONFIGURATION.md#layout-on-the-settings-page) for details.
- **YAML configuration** is the full configuration. The module table follows your edits when you leave the editor.
- **Preview** renders the current editor content as it would appear at login, without saving it.
- **Save** validates the YAML and writes it to `/boot/config/plugins/motd/config.yaml`. Invalid YAML is rejected with the parser error, and the existing file is left unchanged.
- **Warnings** below the buttons list unknown keys and module names, for example a typo, which have no effect, keys that are set more than once, and empty sections that lose their defaults. They do not prevent saving.
- **Load defaults** replaces the editor content with the default configuration (not saved until you click **Save**).

The same checks are available on the command line: `motd --check-config -c <file>` validates a file and warns about unknown keys and module names, repeated keys and empty sections, and `motd --preview --width 100 -c <file>` renders it without a terminal. `motd --no-color` prints the output without colors, also from scripts or cron, and `motd --json` prints the module results as [JSON](CONFIGURATION.md#json-output), for example for Home Assistant. All command-line options are listed in the [configuration reference](CONFIGURATION.md#command-line-options).

### Global

- `warnings_only` will hide content unless there is a warning, per-module override available
- `display` arrange module output in columns. Each row lists the modules shown side by side; two per row fit the default width of about 120 columns.
- `border` draw borders around the output of each module.

```yaml
global:
  display:
    - [sysinfo]
    - [docker, cpu]
    - [services, networks]
    - [user-drives, system-drives]
```

### Header

- `show` display fancy header at beginning of output
- `use_hostname` if true, display the hostname. If false, display `custom_text`
- `font` select font to use for output. Run `figurine -l` to get a list of available fonts, or `figurine -sl Test` to view a sample of all fonts.

### Generic options

- `warnings_only` overrides global setting for that module only
- `border` overrides global setting for that module only

### CPU temperatures

- `warn`/`crit` are temperatures to consider warning or critical level

### Disk usage

- `warn`/`crit` percentage of disk space used before it is considered a warning or critical level, default is 70% and 90% respectively

### Docker

- `ignore` list of ignored container names
- `ignore_stopped` list of container names that will not trigger a warning when stopped (they are hidden from the output while stopped; other non-running states still trigger a warning)
- `check_health`, `restart_warn` and `restart_window` control the detection of unhealthy containers (Docker healthcheck) and restart loops, which are shown in red. See the [configuration reference](CONFIGURATION.md#docker) for details.

### Docker Compose

Reports the status of docker-compose stacks managed by the [Compose Manager](https://forums.unraid.net/topic/114415-plugin-docker-compose-manager/) plugin. Stacks are read from disk rather than from running containers, so a stack that has been fully stopped with `docker compose down` (which removes its containers) is still reported as stopped, unlike the `docker` module. A stack stopped with `docker compose stop` (all containers exited) counts as stopped too.

- `projects_path` directory containing one subdirectory per compose stack, default `/boot/config/plugins/compose.manager/projects`
- `ignore` list of ignored stack names
- `ignore_stopped` list of stack names that will not trigger a warning when fully stopped (they are hidden from the output while stopped; a stack with only some containers running is still shown in red, and the title is Critical when no listed stack runs)
- `check_health`, `restart_warn` and `restart_window` work as for Docker: stacks with unhealthy containers or restart loops are shown in red. See the [configuration reference](CONFIGURATION.md#compose) for details.

### VMs

Reports the state of libvirt VMs from `virsh list --all` (opt-in, add `vms` to `display`). Running and idle VMs are OK. Any other state is shown in red (a shut-off VM only if it is not listed in `ignore_stopped`); the title is Warning when some VMs have a problem and Critical when none of the listed VMs is running. The module is skipped when the VM service is disabled in Unraid or `virsh` is not installed, and shows "Unavailable" when `virsh` fails or takes longer than 5 seconds (for example while libvirt is still starting).

- `ignore` list of ignored VM names
- `ignore_stopped` list of VM names that will not trigger a warning when shut off (they are hidden from the output while shut off)

```yaml
global:
  display:
    - [sysinfo]
    - [docker, vms]
vms:
  ignore_stopped: [Windows 11]
```

### UPS (NUT)

Reports the UPS state from `upsc` of Network UPS Tools, for example the NUT plugin (opt-in, add `ups` to `display`). Shows status, battery charge, runtime and load; the title includes the UPS model when NUT reports it. Online is OK. On battery, replace battery, overload, bypass, off or an unknown status is a warning; low battery and forced shutdown are critical. The battery charge is a warning at or below `battery_warn` and critical at or below `battery_crit`. The module is skipped when `upsc` is not installed, and shows "Unavailable" when `upsc` fails (for example a wrong UPS name or an unreachable NUT server) or takes longer than 5 seconds.

- `ups` UPS to query, as `name@host` or `name@host:port`, default `ups@localhost` (`upsc -l` lists the names on a host)
- `battery_warn` / `battery_crit` battery charge in percent, default 50 and 20

```yaml
global:
  display:
    - [sysinfo]
    - [docker, ups]
ups:
  ups: ups@localhost
  battery_warn: 50
  battery_crit: 20
```

### GPU

Shows NVIDIA GPUs from `nvidia-smi` (opt-in, add `gpu` to `display`; needs the Nvidia Driver plugin). Each GPU is listed with its index, name, temperature, utilization and VRAM used/total, followed by the active compute processes with their VRAM use. Processes running in Docker containers are shown by container name, all others by process name. The title is OK, Warning or Critical based on GPU temperature. With `warnings_only` (the global default is true) only GPUs at or above `warn` are listed. The module is skipped when `nvidia-smi` is not installed and shows "Unavailable" when it fails or takes longer than 5 seconds. Values a card does not report are shown as "n/a".

- `warn` / `crit` GPU temperature in °C, default 80 / 90
- `show_processes` list the processes using the GPU, default true

```yaml
global:
  display:
    - [sysinfo]
    - [docker, gpu]
gpu:
  warn: 75
```

### ZFS pools

Shows the health of all imported ZFS pools from `zpool status` (opt-in, add `zfs` to `display`). Each pool gets its state, its last scrub and its data errors; devices are only listed when they are not ONLINE (AVAIL and INUSE spares count as ONLINE) or have read, write or checksum errors. ONLINE is OK; DEGRADED, a device with errors and a scrub that repaired data are warnings; FAULTED, UNAVAIL and SUSPENDED pools, a scrub that reports errors and data errors are critical. A pool that was never scrubbed, or whose last scrub is older than `scrub_warn_days`, is a warning; a running scrub is shown with its progress. The note that features are not enabled (`zpool upgrade`) is not a warning: upgrading a pool can make it unreadable for older Unraid versions. The module is skipped when `zpool` is not installed or no pool is imported, and shows "Unavailable" when `zpool` fails or takes longer than 5 seconds. See the [configuration reference](CONFIGURATION.md#zfs) for details.

- `scrub_warn_days` a last scrub more than this many calendar days ago is a warning, default 35, `0` turns the check off

```yaml
global:
  display:
    - [sysinfo]
    - [docker, zfs]
zfs:
  scrub_warn_days: 35
```

### Disks

Shows the temperature and health of each disk, including pools and unassigned disks, mounted or not, but without the Unraid boot flash drive (opt-in, add `disks` to `display`). motd reads the data Unraid has already collected, so it does not wake disks that are spun down. Temperature limits and SMART rules are the ones set in Unraid. NVMe drives are also checked for wear, low spare and media errors. With `warnings_only` (the global default) only disks with a problem are listed. See the [configuration reference](CONFIGURATION.md#disks) for details.

- `warn` / `crit` temperature in °C for all disks, default 0 (use the limits set in Unraid)
- `wear_warn` / `wear_crit` used endurance of NVMe drives in percent, default 90 / 100
- `show_unassigned` include disks outside the array and pools, default true
- `ignore` list of disk names, devices or identifications that are never shown

```yaml
global:
  display:
    - [sysinfo]
    - [docker, disks]
disks:
  warnings_only: false
```

### Updates

Shows pending updates for Unraid OS, plugins and Docker containers (opt-in, add `updates` to `display`). motd never goes online: it reads the results of Unraid's own update checks (**Tools → Update OS**, **Plugins** and **Docker → Check for Updates**, plus the update check of the Compose Manager Plus plugin if installed), so it shows the state of the last check. Any pending update makes the module a Warning. A part without check results is left out, and "Not checked" is shown when there are none at all. See the [configuration reference](CONFIGURATION.md#updates) for details.

- `check_os` / `check_plugins` / `check_docker` turn the three parts on or off, default true
- `ignore` list of plugin or container names (or `Unraid OS`) that are never shown

```yaml
global:
  display:
    - [sysinfo]
    - [docker, updates]
```

### Notifications

Shows the unread Unraid notifications with event, age and subject, newest first (opt-in, add `notifications` to `display`). Alerts are red and make the module Critical, warnings are yellow and make it Warning. With `warnings_only` (the default) normal notifications are hidden. motd only reads them, it never marks them as read. See the [configuration reference](CONFIGURATION.md#notifications) for details.

- `max_shown` maximum number of rows, default 5; more are summarized as `+N more`
- `ignore` list of event names that are never shown

```yaml
global:
  display:
    - [sysinfo]
    - [docker, notifications]
```

### SSH logins

Shows the last SSH login (age, user, address and method) and the number of failed logins, read from the system log (opt-in, add `ssh` to `display`). Your own current session is left out. Many failed logins make the module a Warning or Critical. The log is kept in memory, so the history starts again after a reboot. See the [configuration reference](CONFIGURATION.md#ssh) for details.

- `failed_hours` hours to look back for failed logins, default 24
- `failed_warn` / `failed_crit` number of failed logins, default 5 / 20
- `ignore` list of IP addresses that are left out, for example Home Assistant

```yaml
global:
  display:
    - [sysinfo]
    - [docker, ssh]
```

### Network

- `show_ipv4` / `show_ipv6` show IPv4/IPv6 addresses in output

### System information

- `ram_warn` / `ram_crit`, `swap_warn` / `swap_crit` and `load_warn` / `load_crit` color the RAM, swap and load values yellow or red. A swap row is shown when the system has swap. See the [configuration reference](CONFIGURATION.md#sysinfo) for details.
