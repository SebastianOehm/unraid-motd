# Roadmap

> [!NOTE]
> This is a list of ideas, not a promise. Not every item will necessarily be implemented, and the order, scope and
> details may change. See [CONTRIBUTING.md](CONTRIBUTING.md) for suggestions and pull requests.

## New modules

| Feature | Data source | What it shows / warns on |
|---|---|---|
| **Array status** | `/var/local/emhttp/var.ini`, `disks.ini`, `/boot/config/parity-checks.log` | Array started or stopped; disabled or emulated disks; disks with read errors; parity check or rebuild progress and estimated finish; age and result of the last parity check |
| **Disk temperatures** | `disks.ini` (doesn't wake spun-down disks) | Per-disk temperature with warn/crit thresholds; spun-down state |
| **Mover / cache pool** | Mover status, cache pool usage | Whether the mover is running; warns when the cache will overflow before the next mover run |
| **Disk health** | `smartctl` (skips spun-down disks) | SMART status, NVMe wear, reallocated and pending sectors; could share a module with disk temperatures |
| **Kernel problems** | Kernel log | Out-of-memory kills, I/O errors and hardware errors since boot |
| **SSH logins** | `/var/log/syslog` | Last login with source address; number of failed login attempts |

## Extensions to existing modules

| Module | Idea |
|---|---|
| **network** | Warn when a link is down or below expected speed; bond status; optional WireGuard/Tailscale IP |
| **drives** | Projected days until full |

## General

| Feature | Idea |
|---|---|
| **Notify via cron** | Optionally send motd warnings as Unraid notifications |
| **Stricter config check** | Warn about unknown keys and unknown module names in `display` in `--check-config` and on the settings page; existing configs keep working |
| **Settings form** | Choose and arrange modules with a form on the settings page instead of only editing the YAML; the YAML editor stays available |
