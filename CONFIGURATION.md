# Configuration reference

This page describes every option in `config.yaml` in detail. For a short overview see the [README](README.md#configuration).

## Where the configuration lives

The configuration is read from `/boot/config/plugins/motd/config.yaml`. A different file can be passed with `-c <file>` or the `CONFIG_FILE` environment variable.

The file is optional. Every option has a default, and the file only needs to contain the options you want to change. Options you leave out keep their default value. A list you set (for example `display` or `services.monitor`) replaces the default list completely, it is not merged with it.

Unknown keys are ignored, so a typo such as `warning_only` has no effect. The [settings page](#warnings-on-the-settings-page) and `motd --check-config` warn about unknown keys and about unknown module names in `display`, with the line and, for a likely typo, the name that was probably meant:

```
Warning: line 8: unknown key "warning_only" in docker, did you mean "warnings_only"?
Warning: line 9: unknown key "networks", did you mean "network"?
```

A section or option that is set more than once in the same place is reported too:

```
Warning: line 12: "network" is already set in line 3, later values override earlier ones
```

Two sections with the same name are read one after the other. An option set in both has the value from the last one, and an option set only in the first one keeps its value. It is best to combine them into one section.

A section name with nothing below it, for example `network:` with all options commented out, does not use the defaults of that section: its options are set to off, 0 or empty. In a module section, the [options available in every module](#options-available-in-every-module) follow the `global` value instead, even where the module has a default of its own. If options lose their default this way, the warning lists them:

```
Warning: line 3: "network" is empty, these options lose their default: show_ipv4
```

Remove the section name as well to get the defaults.

A configuration with warnings still works, and the MOTD at login does not show them. An unknown key whose value has a YAML anchor (`x-common: &common`) is not reported, even if the anchor is not used. Other mistakes in values cause no warning, for example the name of a service that does not exist. Run `motd --dump-config` to see the configuration as it is actually applied, including all defaults.

The configuration can also be edited in the webGUI under **Settings → MOTD**, see [Settings page](README.md#settings-page).

## Full default configuration

This is the configuration used when no `config.yaml` exists. Modules that are not listed in `global.display` (`compose`, `vms`, `ups`, `gpu`, `zfs`, `disks`, `updates`, `notifications`, `ssh`) are not run, but their options are shown here with their defaults.

```yaml
global:
  warnings_only: true
  display:
    - [sysinfo]
    - [docker, cpu]
    - [services, networks]
    - [user-drives, system-drives]
  padding: 1
  timeout: 10
  table_width: 60
  border: true
header:
  show: true
  use_hostname: true
  custom_text: Custom
  font: Banner.flf
cpu:
  warn: 70
  crit: 90
docker:
  ignore: []
  ignore_stopped: []
  check_health: true
  restart_warn: 3
  restart_window: 10
compose:
  projects_path: /boot/config/plugins/compose.manager/projects
  ignore: []
  ignore_stopped: []
  check_health: true
  restart_warn: 3
  restart_window: 10
vms:
  ignore: []
  ignore_stopped: []
ups:
  ups: ups@localhost
  battery_warn: 50
  battery_crit: 20
gpu:
  warn: 80
  crit: 90
  show_processes: true
zfs:
  scrub_warn_days: 35
disks:
  warn: 0
  crit: 0
  wear_warn: 90
  wear_crit: 100
  show_unassigned: true
  ignore: []
updates:
  check_os: true
  check_plugins: true
  check_docker: true
  ignore: []
notifications:
  max_shown: 5
  ignore: []
ssh:
  warnings_only: false
  failed_hours: 24
  failed_warn: 5
  failed_crit: 20
  ignore: []
sysinfo:
  border: false
  ram_warn: 90
  ram_crit: 95
  swap_warn: 50
  swap_crit: 80
  load_warn: 100
  load_crit: 200
user-drives:
  warnings_only: false
  warn: 70
  crit: 90
  show_zfs_datasets: false
system-drives:
  warnings_only: false
  warn: 70
  crit: 90
  show_zfs_datasets: false
network:
  show_ipv4: true
  show_ipv6: false
services:
  monitor: [nginx, samba, tailscale, nfsd, sshd, docker]
```

## Status levels

Most modules show a status in their title: **OK** (green), **Warning** (yellow) or **Critical** (red). Individual rows are colored the same way. A module that cannot read its data shows **Unavailable** instead. Run `motd --hide-unavailable` (or set `HIDE_UNAVAILABLE=true`) to hide unavailable modules completely.

A module that runs over its [timeout](#global) shows **Timed out** in yellow instead, for example "Services: Timed out". It counts as unavailable, so `--hide-unavailable` hides it too and `--debug` logs it. The module is not cancelled, motd just stops waiting for it. All modules run in parallel and every timeout counts from the same start, so the slowest allowed module bounds the total wait, the times do not add up.

`vms`, `ups`, `gpu` and `zfs` also limit their external command to 5 seconds. When it hits that limit the module shows "Unavailable", not "Timed out". A module timeout below 5 seconds cuts them off earlier, a higher one does not extend that limit. `disks` gives its `nvme id-ctrl` calls 5 seconds altogether, but then uses the SSD temperature limits instead of becoming "Unavailable".

```yaml
global:
  timeout: 5
services:
  timeout: 15
```

## `global`

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `warnings_only` | bool | `true` | Only show rows that have a warning or critical state. The module title with its overall status is always shown. Can be overridden per module. |
| `display` | list of lists | see above | Which modules run and how they are arranged. See [Layout](#layout-display). |
| `padding` | int | `1` | Number of spaces between modules that share a row. Must not be negative. |
| `timeout` | int | `10` | Seconds each module may take before it is shown as "Timed out" (see [Status levels](#status-levels)). `0` or a negative value means no limit. Can be overridden per module, so `timeout: 0` in a module section disables the limit for just that module even when `global.timeout` is set. |
| `table_width` | int | `60` | Fixed width of each module box in characters. `0` lets each box size itself to its content. The width is reduced to the terminal width if the terminal is narrower, a per-module value too. Can be overridden per module. |
| `border` | bool | `true` | Draw a border around each module and lines between its columns. Can be overridden per module. |

### Layout (`display`)

`display` is a list of rows, and each row is a list of module names. Modules in the same row are printed side by side, rows are printed from top to bottom. A module only runs if it appears in `display`.

```yaml
global:
  display:
    - [sysinfo]
    - [docker, cpu]
    - [services, networks]
    - [user-drives, system-drives]
```

Available module names:

| Name | Module | Options section |
| --- | --- | --- |
| `sysinfo` | [System information](#sysinfo) | `sysinfo` |
| `cpu` | [CPU temperatures](#cpu) | `cpu` |
| `docker` | [Docker containers](#docker) | `docker` |
| `compose` | [Docker Compose stacks](#compose) | `compose` |
| `vms` | [Virtual machines](#vms) | `vms` |
| `ups` | [UPS (NUT)](#ups) | `ups` |
| `gpu` | [NVIDIA GPUs](#gpu) | `gpu` |
| `zfs` | [ZFS pool health](#zfs) | `zfs` |
| `disks` | [Disk health and temperatures](#disks) | `disks` |
| `updates` | [Pending updates](#updates) | `updates` |
| `notifications` | [Unread notifications](#notifications) | `notifications` |
| `ssh` | [SSH logins](#ssh) | `ssh` |
| `services` | [Services](#services) | `services` |
| `networks` | [Network interfaces](#network) | `network` (singular) |
| `user-drives` | [User drives](#user-drives-and-system-drives) | `user-drives` |
| `system-drives` | [System drives](#user-drives-and-system-drives) | `system-drives` |

Note that the network module is called `networks` in `display`, but its options live under `network`.

Unknown module names in `display` are skipped, `motd --check-config` and the settings page warn about them. In the webGUI, `display` can also be arranged [with the mouse](#layout-on-the-settings-page). A row may hold more than two modules, but with the default `table_width` of 60 two modules already need about 120 columns. On a narrow terminal, use one module per row or lower `table_width`.

### Layout on the settings page

The **Modules** table under **Settings → MOTD** shows `display`: each table row is one row, with its modules in the order they are printed.

- Drag a module onto another one to place it before or behind it, to the **+** at the end of a row to add it there, or to the upper or lower edge of a row to give it a new row. An orange mark shows where it goes.
- **✕** removes a module. Modules that are in no row are listed under **Not shown**, the **+** there adds one in a new row at the end. A removed unknown name is not listed there.
- With the keyboard, select a module with Tab. The arrow keys move it, Delete removes it.

Each change is written to the YAML editor below the table and is not saved until you click **Save**. Only `display` is replaced, all other lines including their comments stay as they are. Comments inside the replaced `display` lines, between or behind the rows, are lost when the layout changes. The page tells you when that happens. Empty rows are dropped. Unknown module names are kept and marked as unknown.

The table is hidden while the YAML is invalid. Sometimes the layout cannot be replaced safely, for example with `global: {...}` in one line, with an empty `global:`, when `display` is set twice or only in a repeated `global` section, or in some files with several YAML documents. The page then reports it and leaves the YAML unchanged, edit `display` by hand there.

### Warnings on the settings page

Unknown keys and module names, repeated keys and empty sections are listed below the buttons under **Settings → MOTD**. The list belongs to the YAML in the editor, saved or not. It is updated when the page opens, when you leave the editor after a change, when you change the module table and with **Load defaults**. **Preview** and **Save** work with warnings too. While the YAML cannot be parsed, the list is hidden and the error is shown in place of the module table.

## Options available in every module

These options can be set in any module section and override the matching `global` value for that module only.

| Option | Type | Description |
| --- | --- | --- |
| `warnings_only` | bool | Override `global.warnings_only`. |
| `border` | bool | Override `global.border`. |
| `table_width` | int | Override `global.table_width`. |
| `timeout` | int | Override `global.timeout`. |

Some modules have different built-in defaults: `sysinfo` has `border: false`, `user-drives` / `system-drives` have `warnings_only: false` (all drives are listed), and `ssh` has `warnings_only: false` (the last login is shown). Set the option in the module section to change that.

```yaml
global:
  warnings_only: true
docker:
  warnings_only: false   # list all containers, also running ones
sysinfo:
  border: true           # draw a border around sysinfo too
```

## `header`

A large ASCII-art banner printed above the modules.

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `show` | bool | `true` | Print the banner. |
| `use_hostname` | bool | `true` | Print the server's hostname. If `false`, `custom_text` is printed instead. |
| `custom_text` | string | `Custom` | Text to print when `use_hostname` is `false`. |
| `font` | string | `Banner.flf` | FIGlet font. Run `figurine -l` to list the available fonts, or `figurine -sl Test` to preview all of them. An unknown font prints no banner. |

```yaml
header:
  use_hostname: false
  custom_text: Tower
  font: Standard.flf
```

## Modules

### `sysinfo`

Shows the Unraid version, kernel, uptime, CPU usage (user, system, IO wait, idle), load average and RAM usage. A swap row is shown below RAM when the system has swap (Unraid has none by default). RAM and swap are shown as "N% used (X of Y)". RAM used is the total minus the available memory (`MemAvailable`). The version, kernel, uptime, CPU, load and RAM rows show "unavailable" when they cannot be read. The swap row is left out when RAM cannot be read.

The RAM, swap and load values are colored when they reach a threshold: yellow at or above the warning threshold, red at or above the critical threshold. Percentages are rounded down, so 89.9 % does not reach `ram_warn: 90`. Critical wins over warning. Values below the warning threshold are not colored. Each of the three load averages (1, 5 and 15 minutes) is colored on its own. The module has no status in its title, and `warnings_only` has no effect here.

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `ram_warn` | int | `90` | RAM used in percent at or above which the RAM value is yellow. `0` disables it. |
| `ram_crit` | int | `95` | RAM used in percent at or above which the RAM value is red. `0` disables it. |
| `swap_warn` | int | `50` | Swap used in percent at or above which the swap value is yellow. `0` disables it. |
| `swap_crit` | int | `80` | Swap used in percent at or above which the swap value is red. `0` disables it. |
| `load_warn` | int | `100` | Load average as a percentage of the logical CPUs (threads) at or above which a load value is yellow. `100` on a CPU with 8 threads means a load of 8.0. `0` disables it. |
| `load_crit` | int | `200` | Same as `load_warn`, but red. `0` disables it. |

The load can exceed 100 %. The load average counts processes that are running or waiting, including processes waiting for disk I/O. This is common on Unraid during a parity check or the mover.

```yaml
sysinfo:
  ram_warn: 80
  ram_crit: 90
  load_warn: 0     # no coloring for the load
  load_crit: 0
```

The [common options](#options-available-in-every-module) also apply.

### `cpu`

Shows the temperature of each CPU core (Intel `coretemp`) or of the CPU sensors (AMD `k10temp`). Shows "Unavailable" when no sensor is found.

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `warn` | int | `70` | Temperature in °C at or above which a core is a warning. |
| `crit` | int | `90` | Temperature in °C at or above which a core is critical. |

With `warnings_only`, only cores at or above `warn` are listed.

### `docker`

Shows the state of Docker containers from the Docker API. Running and created containers are OK. Any other state (exited, paused, restarting, dead) is shown in red. A running container whose Docker healthcheck reports unhealthy is shown as `unhealthy` in red. A container stuck in a restart loop is shown as `restart loop (N)` in red, where N is its restart count. A restart loop takes precedence over `unhealthy`. A container whose healthcheck is still `starting` is not a problem. The title is OK when no container has a problem, Warning when some do, and Critical when none of the containers is running. Shows "Unavailable" when Docker is not running.

A container counts as a restart loop when its restart count is at or above `restart_warn` and it is either restarting right now or was started less than `restart_window` minutes ago. The restart count is the number of restarts by Docker's restart policy since the container was last started manually. Containers are only inspected (one extra Docker API call each) when they are running or restarting and at least one of the checks is enabled. If inspecting a container fails, its plain state is shown.

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `ignore` | list of strings | `[]` | Container names that are never shown and never cause a warning. |
| `ignore_stopped` | list of strings | `[]` | Container names that may be stopped (exited) without a warning. They are hidden while stopped. Any other non-running state still causes a warning. |
| `check_health` | bool | `true` | Flag running containers whose Docker healthcheck reports unhealthy. |
| `restart_warn` | int | `3` | Restart count from which a container counts as a restart loop. `0` disables the restart loop check. |
| `restart_window` | int (minutes) | `10` | A container with enough restarts is only a restart loop while it is restarting or was started less than this many minutes ago. |

`ignore` hides any container, including from the health and restart checks. `ignore_stopped` only hides exited containers.

```yaml
docker:
  ignore: [some-test-container]
  ignore_stopped: [backup, handbrake]
  check_health: true
  restart_warn: 5
  restart_window: 15
```

### `compose`

Reports docker-compose stacks managed by the [Compose Manager](https://forums.unraid.net/topic/114415-plugin-docker-compose-manager/) plugin (opt-in, add `compose` to `display`). Stacks are read from disk instead of from running containers, so a stack stopped with `docker compose down` (which removes its containers) is still reported as stopped. A stack stopped with `docker compose stop` (all containers exited) counts as stopped too. A stack that is not fully running is shown in red. The title is OK when no stack has a problem, Warning when some do, and Critical when none of the listed stacks is running.

Each stack shows one status. If several apply, the worst one wins, in this order: `exited` (no containers, or every container exited or never started), `restart loop: <services>`, `partial`, `unhealthy: <services>`, `running`. The services are named by their compose service (or the container name if the label is missing), sorted and separated by commas. The health and restart loop checks work as described for the [`docker`](#docker) module.

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `projects_path` | string | `/boot/config/plugins/compose.manager/projects` | Directory with one subdirectory per stack. |
| `ignore` | list of strings | `[]` | Stack names that are never shown. |
| `ignore_stopped` | list of strings | `[]` | Stack names that may be fully stopped without a warning. They are hidden while stopped. A partially running stack is still shown in red. |
| `check_health` | bool | `true` | Flag stacks with running containers whose Docker healthcheck reports unhealthy. |
| `restart_warn` | int | `3` | Restart count from which a container counts as a restart loop. `0` disables the restart loop check. |
| `restart_window` | int (minutes) | `10` | A container with enough restarts is only a restart loop while it is restarting or was started less than this many minutes ago. |

```yaml
compose:
  ignore_stopped: [dev-stack]
  restart_warn: 0
```

### `vms`

Reports libvirt VMs from `virsh list --all` (opt-in, add `vms` to `display`). Running and idle VMs are OK. Any other state (shut off, paused, crashed, suspended, shutting down) is shown in red, a shut-off VM only if it is not in `ignore_stopped`. The title is OK when no VM has a problem, Warning when some do, and Critical when none of the listed VMs is running, for example a server with a single shut-off VM.

The module is skipped when the VM service is disabled in Unraid or `virsh` is not installed, and shows "Unavailable" when `virsh` fails or takes longer than 5 seconds (for example while libvirt is still starting).

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `ignore` | list of strings | `[]` | VM names that are never shown. |
| `ignore_stopped` | list of strings | `[]` | VM names that may be shut off without a warning. They are hidden while shut off. |

VM names containing spaces work as normal YAML strings: `ignore_stopped: [Windows 11]`.

### `ups`

Reports the UPS state from `upsc` of Network UPS Tools, for example through the NUT plugin (opt-in, add `ups` to `display`). Shows status, battery charge, runtime and load. The title includes the UPS model when NUT reports it.

- Online is OK.
- On battery, replace battery, overload, bypass, off or an unknown status is a warning.
- Low battery and forced shutdown are critical.

The module is skipped when `upsc` is not installed, and shows "Unavailable" when `upsc` fails (for example a wrong UPS name or an unreachable NUT server) or takes longer than 5 seconds.

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `ups` | string | `ups@localhost` | UPS to query, as `name@host` or `name@host:port`. `upsc -l <host>` lists the UPS names on a host. |
| `battery_warn` | int | `50` | Battery charge in percent at or below which the state is a warning. |
| `battery_crit` | int | `20` | Battery charge in percent at or below which the state is critical. |

### `gpu`

Shows NVIDIA GPUs from `nvidia-smi` (opt-in, add `gpu` to `display`; needs the Nvidia Driver plugin). Each GPU is listed with index, name, temperature, utilization and VRAM used/total, followed by the compute processes using it. Processes in Docker containers are shown by container name, all others by process name. Values a card does not report are shown as "n/a".

The title is OK, Warning or Critical based on GPU temperature. With `warnings_only`, only GPUs at or above `warn` are listed. The module is skipped when `nvidia-smi` is not installed and shows "Unavailable" when it fails or takes longer than 5 seconds.

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `warn` | int | `80` | GPU temperature in °C at or above which the state is a warning. |
| `crit` | int | `90` | GPU temperature in °C at or above which the state is critical. |
| `show_processes` | bool | `true` | List the processes using each GPU. |

### `zfs`

Shows the health of all imported ZFS pools from `zpool status` (opt-in, add `zfs` to `display`). Each pool gets a row for its state, its last scrub and its data errors, plus a "Scrub found" row when the last scrub repaired data or reported errors. Devices are only listed when their state is not ONLINE (AVAIL and INUSE spares count as ONLINE) or they have read, write or checksum errors. With `warnings_only` (the global default) only Warning and Critical rows are shown, so a healthy server shows just "ZFS Pools: OK".

- An ONLINE pool is OK, DEGRADED (or any other state) is a warning, FAULTED, UNAVAIL and SUSPENDED are critical.
- A device that is not ONLINE (AVAIL and INUSE spares count as ONLINE) or has read, write or checksum errors is a warning, a FAULTED, UNAVAIL or SUSPENDED device is critical.
- `errors:` other than "No known data errors" is critical.
- A pool that was never scrubbed, or whose last completed scrub is older than `scrub_warn_days`, is a warning. A canceled or paused scrub ("Scrub: canceled", "Scrub: paused since") and a pool whose last scan was a resilver ("Scrub: none since resilver") are a warning too.
- A running scrub is shown with its progress and is OK. A running resilver is a warning.
- A scrub that repaired data is a warning, one that reports errors is critical.
- The status text and action of `zpool status` are not evaluated. In particular the note that some features are not enabled (fix: `zpool upgrade`) is no warning, because an upgraded pool may no longer import on older Unraid versions.

The module is skipped when `zpool` is not installed or no pool is imported, and shows "Unavailable" when `zpool status` fails or takes longer than 5 seconds.

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `scrub_warn_days` | int | `35` | A last completed scrub more than this many calendar days ago is a warning (with `35`, from day 36). `0` turns the age check off; a pool that was never scrubbed is still a warning. |

### `disks`

Shows the temperature and health of each disk: array disks, pools and unassigned disks (opt-in, add `disks` to `display`). The Unraid boot flash drive is always left out, because Unraid has no temperature or SMART data for it, and so are empty slots. Whether a disk is mounted makes no difference. For disk usage see [`user-drives`](#user-drives-and-system-drives). With `warnings_only: false` it looks like this:

```
Disks: Warning
         cache (nvme0n1) │ 32°C   │ healthy, wear 0%
SanDisk SDSSDA120G (sdc) │ 37°C   │ healthy
      WDC WD50NDZM (sda) │ asleep │ udma crc error count: 12
```

Array and pool disks are shown with their Unraid name, unassigned disks with their model (or their Unraid name such as `dev1` if the model is unknown), each with the device in brackets.

motd reads the values Unraid has already collected and does not run `smartctl`, so it does not wake a disk that is spun down. Such a disk is shown as `asleep`, its health comes from the SMART data Unraid has stored for it, or is `n/a` if there is none. The values are as old as Unraid's last poll (**Settings → Disk Settings → Tunable (poll_attributes)**). A reading that is not available, for example from a USB adapter that does not support SMART, is shown as `n/a` and is not a warning.

**Temperature.** By default the limits set in Unraid apply. For each disk the first one that is set is used:

1. `warn` / `crit` of this module
2. the limit set for that disk in Unraid
3. for NVMe drives the limit the drive itself reports, if any (`nvme id-ctrl`)
4. the limits for all disks in Unraid (**Settings → Disk Settings**), by default 45 / 55 °C for hard disks and 60 / 70 °C for SSDs

As in Unraid, a disk is a warning or critical when it is *above* Unraid's limit or the drive's own limit, while `warn` and `crit` count from the given value on, as in the other modules. A limit of `0` in Unraid turns that check off. Temperatures are always in °C. Readings above 120 °C are treated as implausible and never cause a warning.

**Health.** All problems of a disk are listed in its row, the worst one sets the color:

- SMART attributes are judged by Unraid's rules: a warning when one of the watched attributes (by default 5, 187, 197, 198 and 199) has a raw value above 0, or when any attribute is failing now. Changes to these rules in Unraid's SMART settings, for all disks or a single one, are respected.
- SMART warnings you acknowledged on Unraid's Dashboard are marked `(acknowledged)` and no longer count, until Unraid withdraws the acknowledgement, for example because a value got worse. As in Unraid, it covers all attributes of the disk.
- A failed SMART overall check is critical, if Unraid's data contains its result.
- NVMe drives, which Unraid does not check: a critical warning flag or available spare below the drive's threshold is critical, media errors are a warning, and the used endurance the drive reports (`wear N%`, not the used space) is checked against `wear_warn` and `wear_crit`. It can exceed 100 %.
- Read errors counted by Unraid are a warning.
- A disk that Unraid reports as disabled, missing, wrong or faulty is critical. One with invalid contents, for example while it is rebuilt, is a warning.

With `warnings_only` (the global default) only disks with a problem are listed, so a healthy server shows just "Disks: OK". The module is skipped when there is no disk to show, and shows "Unavailable" when Unraid's disk list cannot be read.

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `warn` | int | `0` | Temperature in °C at or above which any disk is a warning. `0` uses the limits set in Unraid. |
| `crit` | int | `0` | Temperature in °C at or above which any disk is critical. `0` uses the limits set in Unraid. |
| `wear_warn` | int | `90` | Used endurance of an NVMe drive in percent at or above which it is a warning. `0` disables it. |
| `wear_crit` | int | `100` | Used endurance of an NVMe drive in percent at or above which it is critical. `0` disables it. |
| `show_unassigned` | bool | `true` | Include unassigned disks, which belong neither to the array nor to a pool. |
| `ignore` | list of strings | `[]` | Disks that are never shown and never cause a warning, by Unraid name (`disk1`, `cache`, `dev1`), device (`sda`) or the identification shown on Unraid's **Main** page (model and serial number, without the size and device behind it). Names and devices of unassigned disks can change after a reboot, the identification does not. |

```yaml
global:
  display:
    - [sysinfo]
    - [docker, disks]
disks:
  warnings_only: false   # list all disks with their temperature
  ignore: [sdc]
```

### `updates`

Shows pending updates for Unraid OS, plugins and Docker containers (opt-in, add `updates` to `display`). motd does not check for updates itself and never goes online. It reads the results that Unraid's own update checks leave on the server, so it shows the state of the last check:

- **Unraid OS:** the result of the OS update check (**Tools → Update OS**). A release you chose to ignore there is not shown.
- **Plugins:** the plugin files downloaded by the last plugin check (**Plugins → Check for Updates**). Like the Plugins page, motd compares the version of each installed plugin with the downloaded one and skips updates that do not support the installed Unraid version (the plugin's `min` and `max`).
- **Docker:** the update status Unraid keeps per image (**Docker → Check for Updates**). As in Unraid, a container has an update when the stored local digest of its image differs from the remote digest of the last check. A container that already runs the remote digest is not listed: Unraid only refreshes the stored digest when its own Docker manager updates a container, so it goes stale after an update by other means, for example with Docker Compose. Containers of Compose stacks are included when Unraid's check covers their image.
- **Compose stacks with Compose Manager Plus:** if the [Compose Manager Plus](https://github.com/mstrhakr/compose_plugin) plugin is installed, motd also reads the result of its own update check. For every container that plugin could check, its result is used instead of Unraid's, because it compares the image the container runs with the remote image. The Docker part counts as checked when either result exists.

Each update is one row with the plugin or container name. OS and plugin updates show the installed and the new version (`7.2.0 → 7.2.1`), containers show `update available`. Any update makes the module a Warning, otherwise it is OK. With `warnings_only: false`, a part without updates shows an `up to date` row.

A part that is disabled or has no check results is left out. The Docker part is also left out when Docker is not running or does not answer within 5 seconds. If none of the enabled parts has results, the module shows "Updates: Not checked" in yellow. This counts as unavailable, so `--hide-unavailable` hides it. The OS and plugin results are kept in `/tmp` and are gone after a reboot until the next check, the Docker and Compose Manager Plus results survive a reboot. To have the checks run regularly, turn on the update notifications for Unraid OS, plugins and Docker under **Settings → Notification Settings**.

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `check_os` | bool | `true` | Show a pending Unraid OS update. |
| `check_plugins` | bool | `true` | Show pending plugin updates. |
| `check_docker` | bool | `true` | Show containers with a pending image update. |
| `ignore` | list of strings | `[]` | Names that are never shown and never cause a warning: plugin names as shown by the module, container names, or `Unraid OS`. |

```yaml
global:
  display:
    - [sysinfo]
    - [docker, updates]
updates:
  ignore: [community.applications]
```

### `notifications`

Shows the unread Unraid notifications, the ones behind the bell in the webGUI (opt-in, add `notifications` to `display`). motd only reads them, it never marks them as read.

Each notification is one row with its event, its age (`45s`, `5m`, `3h`, `2d`) and its subject, newest first. The `Notice [TOWER] - ` prefix of Unraid's own subjects (also `Warning` and `Alert`) is left out, the color of the age and subject already shows the importance: red for alerts, yellow for warnings, green for normal notifications. The title is Critical when an alert is unread, Warning when a warning is unread, and OK otherwise.

- With `warnings_only` (the global default), normal notifications are hidden, so only warnings and alerts are listed. Normal notifications never change the title.
- At most `max_shown` rows are listed. If more notifications would be listed, a last row `+N more` follows, colored like the worst of the ones left out.
- With `warnings_only: false` and nothing to list (no unread notifications, or all of them in `ignore`), a row `Unread none` is shown. With `warnings_only: true` only the title is shown then.
- With a fixed `table_width`, a long subject is wrapped to the next line instead of being cut off.

The notifications are read from the `unread` folder of the notification path in Unraid's `/boot/config/plugins/dynamix/dynamix.cfg` (section `[notify]`, key `path`), by default `/tmp/notifications/unread`. Notifications Unraid hides (file mode `0400`) are skipped, as are files that do not end in `.notify`, cannot be read, or have neither an event nor a subject. Control characters such as terminal escape codes are removed from the event and subject, since any plugin or script can create a notification. The module shows "Unavailable" when the folder cannot be read. This counts as unavailable, so `--hide-unavailable` hides it.

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `max_shown` | int | `5` | Maximum number of notification rows. `0` lists no notifications, only the `+N more` row if there are any. A negative value counts as `0`. |
| `ignore` | list of strings | `[]` | Event names (the first column, for example `Nvidia Driver`, exact and case-sensitive) that are never shown and do not count for the title. |

```yaml
global:
  display:
    - [sysinfo]
    - [docker, notifications]
notifications:
  max_shown: 3
  ignore: [Nvidia Driver]
```

### `ssh`

Shows the last SSH login and the number of failed ones (opt-in, add `ssh` to `display`):

```
SSH Logins: Warning
  Last login │ 2h │ root from 192.168.178.86 (publickey)
Failed (24h) │ 12 │ 3 IPs, most from 203.0.113.9 (9)
```

- **Last login** is the latest successful login with its age (`45s`, `5m`, `3h`, `2d`), user, address and authentication method. The SSH session motd itself runs in is left out, so at login you see the login before yours. It is `none` when the log has no other login from an address that is not in `ignore`. The row never changes the status.
- **Failed** counts connections on which a login was tried and none succeeded, within the last `failed_hours`. Several wrong passwords on one connection count once, and a typo followed by a successful login on the same connection does not count. A login that is aborted at the password prompt can count too. Connections that never try to log in, such as port scans, are not counted.
- The module is a Warning from `failed_warn` and Critical from `failed_crit` failed logins, otherwise OK.
- With `warnings_only: true` the last login is hidden, and the failed logins are only shown when they reach a threshold. Unlike in most modules, the default here is `false`.

The logins are read from `/var/log/syslog` and its two latest rotated files (`syslog.1`, `syslog.2`). Unraid keeps this log in memory, so the history starts again after a reboot, and older entries are lost when the log is rotated often. Only logins through Unraid's SSH server are included, not the webGUI, its terminal or Tailscale SSH.

The module is skipped when SSH is disabled in the Unraid settings (**Settings → Management Access**), and shows "Unavailable" when the log cannot be read.

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `failed_hours` | int | `24` | Hours to look back for failed logins. `0` counts all in the log. |
| `failed_warn` | int | `5` | Failed logins at or above which the module is a warning. `0` disables it. |
| `failed_crit` | int | `20` | Failed logins at or above which the module is critical. `0` disables it. |
| `ignore` | list of strings | `[]` | IP addresses whose logins are neither shown nor counted, successful or failed. Only single addresses, no ranges or host names; other entries have no effect. |
| `warnings_only` | bool | `false` | When `true`, only show the failed logins, and only when they reach a threshold. |

Put clients that log in automatically, such as Home Assistant or a backup job, in `ignore`. Otherwise they are usually the last login:

```yaml
global:
  display:
    - [sysinfo]
    - [docker, ssh]
ssh:
  failed_warn: 3
  ignore: [192.168.178.50]
```

### `services`

Checks system services by running `/etc/rc.d/rc.<name> status`. A service that is not running is shown in red and makes the module Critical. With `warnings_only`, running services are hidden.

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `monitor` | list of strings | `[nginx, samba, tailscale, nfsd, sshd, docker]` | Services to check. Any name with a matching `/etc/rc.d/rc.<name>` script works. |

Details:

- A service whose `rc.<name>` script does not exist is skipped, so listing a service that is not installed (for example `tailscale`) is harmless.
- `sshd`, `samba`, `nfsd` and `docker` are skipped when they are disabled in the Unraid settings (SSH in Management Access, SMB/NFS in Network Services, Docker in Docker settings), so a disabled service is not reported as down.
- Characters other than letters, digits, `-` and `_` are removed from the names.

```yaml
services:
  monitor: [nginx, sshd, docker, libvirt]
```

### `network`

Lists network interfaces with their IP addresses. Loopback (`lo`), Docker bridges (`br-*`, `docker0`), `veth*` and `vnet0` interfaces are hidden, as are interfaces without an address of the selected type. Shows "Unavailable" when the interfaces cannot be listed. This module has no status, so `warnings_only` has no effect. Add it to `display` as `networks`.

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `show_ipv4` | bool | `true` | Show IPv4 addresses. |
| `show_ipv6` | bool | `false` | Show IPv6 addresses. |

### `user-drives` and `system-drives`

Show disk usage per mount point, with the used percentage and used/total size.

- `user-drives` covers the array disks and pools (file systems `vfat`, `xfs`, `btrfs` and `zfs`), without the system mounts below.
- `system-drives` covers `/boot`, `/var/log` and `/var/lib/docker`.

Mounts of the same device (for example bind mounts) are shown once. A mount whose usage cannot be read (for example a stale or just unmounted one) is left out. The module shows "Unavailable" when the mount table cannot be read.

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `warn` | int | `70` | Used space in percent at or above which a drive is a warning. |
| `crit` | int | `90` | Used space in percent at or above which a drive is critical. |
| `show_zfs_datasets` | bool | `false` | Also list ZFS child datasets (for example `cache/appdata`), not only the pool root. |
| `warnings_only` | bool | `false` | When `true`, only drives at or above `warn` are listed. Unlike in most modules, the default here is `false`. |

Both sections are configured separately:

```yaml
user-drives:
  warn: 80
  crit: 95
  show_zfs_datasets: true
system-drives:
  warnings_only: true
```

## Command-line options

| Option | Environment variable | Description |
| --- | --- | --- |
| `-c`, `--config <file>` | `CONFIG_FILE` | Config file to read. Default `/boot/config/plugins/motd/config.yaml`. |
| `--dump-config` | | Print the applied configuration (file plus defaults) as YAML and exit. |
| `--check-config` | | Validate the config file and exit. Prints `OK`, or the error with exit code 1: a missing file, a YAML error or a negative `padding`. Unknown keys and module names, repeated keys and empty sections are printed as warnings to stderr, the exit code stays 0. |
| `--layout` | | Print all module names with their titles and the layout (`display`) that applies for the config file, without empty rows, as JSON and exit (used by the settings page). Unknown keys and module names, repeated keys and empty sections are listed in `warnings`, which is left out when there are none. |
| `--set-layout <json>` | | Print the same JSON with the text of the config file changed to a new layout in `config`, and exit (used by the settings page). The layout is a JSON list of rows, for example `'[["sysinfo"],["docker","cpu"]]'`. The file itself is not changed. |
| `--preview` | | Render the output even when not running in a terminal (used by the settings page). |
| `--width <n>` | | Width used for `--preview`, and for `--no-color` when not attached to a terminal. Default 80. In all other cases the terminal width is used. |
| `--no-color` | `NO_COLOR` | Print the output without color codes, including the header banner. Status words and table borders are still printed. The flag also renders when `motd` is not attached to a terminal, for example from cron, a script or `ssh tower motd --no-color`. `NO_COLOR` (see [no-color.org](https://no-color.org)) turns color off with any non-empty value, but it does not make `motd` print without a terminal. |
| `--json` | | Print the module results as JSON instead of tables, also when not attached to a terminal. See [JSON output](#json-output). |
| `--hide-unavailable` | `HIDE_UNAVAILABLE` | Hide modules that cannot read their data instead of showing "Unavailable". |
| `--debug` | `DEBUG` | Print debug log and timing of each module to stderr. |
| `--log-level <level>` | `LOG_LEVEL` | Print the log to stderr from this level on (for example `info`, `warn`, `error`). Overrides the `debug` level of `--debug`, so `--debug --log-level error` prints only errors, without the timings. |

Without `--preview`, `--no-color`, `--json`, `--dump-config`, `--check-config`, `--layout` or `--set-layout`, `motd` prints nothing when it is not attached to a terminal, so it does not disturb scripts or `scp`.

## JSON output

`motd --json` prints the results of the modules in `display` as JSON, for example for Home Assistant or a script. It uses the same config file, but differs from the terminal output in these points:

- Every module lists all its rows, even with `warnings_only: true`. Containers, VMs, disks, notifications and SSH addresses in `ignore` or `ignore_stopped` are still left out.
- There is no header banner and no color codes. `--width` and `--no-color` have no effect, and `NO_COLOR` does not change the statuses.
- `--check-config` and `--dump-config` take precedence over `--json`.
- `--hide-unavailable` works the same way as in the terminal.

```json
{
  "hostname": "Tower",
  "time": "2026-12-09T15:45:33+01:00",
  "status": "warning",
  "modules": {
    "networks": {
      "title": "Networks",
      "status": null,
      "rows": [
        { "label": "br0", "values": ["192.168.178.73/24"], "status": null }
      ]
    },
    "user-drives": {
      "title": "User Drives",
      "status": "warning",
      "status_text": "Warning",
      "rows": [
        { "label": "/mnt/cache", "values": ["81%", "2.86 TB used out of 3.51 TB"], "status": "warning" }
      ]
    }
  }
}
```

| Field | Description |
| --- | --- |
| `hostname` | Host name of the server. |
| `time` | Time of the run, RFC 3339 with the server's time zone. |
| `status` | Worst status of all modules: `ok`, `warning` or `critical`. Modules with a `null` status are not counted, and `ok` is used when no module has a status. |
| `modules` | One entry per module, keyed by its name in `display` (for example `docker`, `user-drives`). A module that is skipped in the terminal, for example `vms` with the VM service disabled, is missing here too. |
| `modules.<name>.title` | Module title as shown in the terminal, without the status. Empty for `sysinfo`. |
| `modules.<name>.status` | `ok`, `warning`, `critical`, or `null` for a module that has no status (`networks`). It matches the [status level](#status-levels) in the title, so "Unavailable", "Timed out" and "Not checked" are `warning`. `sysinfo` has no status in its title: it is the worst of its rows, or `ok`. |
| `modules.<name>.status_text` | The status word as shown, for example `OK`, `Warning`, `Unavailable` or `Timed out`. Left out when the title has no status. |
| `modules.<name>.rows` | The table rows. `label` is the first column, `values` are the other columns as displayed (strings such as `"81%"`, not numbers). A value with several lines, such as the IPv4 and IPv6 addresses of a network interface, contains a line break. |
| `modules.<name>.rows[].status` | Status of the row, from its color, or `null` when the row is not colored (for example healthy `sysinfo` values). |
| `modules.<name>.error` | Error the module reported, only present when there is one. |

A Home Assistant [command line sensor](https://www.home-assistant.io/integrations/command_line/) can read it over SSH. Home Assistant needs an SSH key that is allowed to log in to the server:

```yaml
command_line:
  - sensor:
      name: Tower status
      command: "ssh -i /config/.ssh/id_ed25519 -o StrictHostKeyChecking=accept-new root@tower motd --json"
      value_template: "{{ value_json.status }}"
      json_attributes:
        - modules
      scan_interval: 300
      command_timeout: 30
```

The state is the overall status, and each module is available as an attribute, for example `{{ state_attr('sensor.tower_status', 'modules')['user-drives'].status }}`. With many containers the `modules` attribute can be larger than the 16 KB Home Assistant's recorder stores. The sensor still works then, only the attribute is left out of the history. If you use the [`ssh`](#ssh) module, add the address of Home Assistant to its `ignore` list, otherwise its own logins are shown as the last login.
