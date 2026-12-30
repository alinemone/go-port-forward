# pf - Port Forward Manager

[🇬🇧 English](README.md) • [🇮🇷 فارسی](README.fa.md)

Save your `kubectl port-forward` commands once, then run them together by name in
one terminal. pf shows their live status and reconnects them when they drop.
Works on Windows, Linux and macOS.

**Contents:** [Install](#1-install) · [Quick start](#2-quick-start) ·
[Services](#3-services) · [Discover](#4-discover-services) · [Groups](#5-groups) ·
[Live view](#6-live-view) · [Certificate](#7-certificate-and-kubectl) ·
[Aliases](#8-cluster-host-aliases) · [Free ports](#9-free-busy-ports) ·
[Appearance](#10-appearance) · [Tab completion](#11-tab-completion) ·
[Update](#12-update) · [All commands](#all-commands) · [Troubleshooting](#troubleshooting)

## 1. Install

**Windows** (PowerShell, no admin needed):

```powershell
irm https://raw.githubusercontent.com/alinemone/go-port-forward/main/install.ps1 | iex
```

**Linux / macOS:**

```bash
curl -fsSL https://raw.githubusercontent.com/alinemone/go-port-forward/main/install.sh | sh
```

Open a new terminal and check it with `pf version`. You also need a kubeconfig with
access to your cluster. The kubectl program itself is only needed for `pf k`.

<details>
<summary>Install location, specific version, manual install</summary>

- Windows: `~\.pf\pf.exe`. Linux / macOS: `/usr/local/bin/pf` if writable, otherwise `~/.local/bin/pf`.
- Set `PF_VERSION=v3.5.2` to install a specific release, or `PF_INSTALL_DIR` to choose the directory.
- By hand: download your build from [Releases](https://github.com/alinemone/go-port-forward/releases),
  check it against `SHA256SUMS.txt`, rename it to `pf` (`pf.exe` on Windows) and put it on your PATH.
  On Linux / macOS also run `chmod +x pf`.

</details>

## 2. Quick start

```bash
pf add db "kubectl -n prod port-forward svc/postgres 15432:5432"
pf db
```

Postgres is now at `localhost:15432`. In `15432:5432`, the left port is on **your
machine** and the right one is in the cluster. Press `q` to quit and stop everything.

## 3. Services

A service is a name plus a `kubectl port-forward` command.

```bash
pf add redis "kubectl -n prod port-forward svc/redis 6379:6379"
pf list                  # show saved services
pf run db,redis          # run several (short form: pf db,redis)
pf run all               # run everything
pf rename db database    # groups are updated too
pf delete redis
pf edit                  # edit the whole config as JSON in your editor
```

- Only `kubectl port-forward` commands work; ssh tunnels and other commands don't.
- For another cluster, put `--context NAME` in the command.
- `pf add` with an existing name replaces that service.

## 4. Discover services

Let pf find a namespace's databases and caches and write the commands for you:

```bash
pf d my-namespace
```

1. **Target:** choose the context (`Ctrl+T`) and the namespace.
2. **Select:** mark services with `Space`. Databases and caches are listed first.
3. **Review:** adjust the names and local ports, then press `Enter` to save.

## 5. Groups

Run a set of services with one name:

```bash
pf group add backend db,redis
pf backend                               # run the group
pf group add-service backend api
pf group remove-service backend redis
pf group list
pf group rename backend core
pf group delete core                     # its services are kept
```

A group can't have the same name as a service.

## 6. Live view

`pf <name>` opens the live view; plain `pf` opens it empty. Each service shows its
status, local port, uptime and a traffic chart, with logs below.

| Key | Action |
|-----|--------|
| `↑` `↓` | choose a service |
| `a` | add, edit or start saved services and groups |
| `d` | discover services in a namespace |
| `r` / `Ctrl+R` | restart the selected service / all |
| `s` | stop the selected service |
| `i` | show or hide details (group, context, namespace, ports) |
| `L` | logs of all services / only the selected one |
| `Ctrl+L` | clear the visible logs |
| `PgUp` `PgDn` | scroll the logs |
| `y` | copy the cluster address (when [aliases](#8-cluster-host-aliases) are on) |
| `c` | edit the config |
| `?` | all shortcuts of the current page |
| `q` / `Ctrl+C` | quit and stop everything |

On the `a` page: type to search, `Space` selects, `Enter` starts, `Ctrl+N` creates,
`Ctrl+E` edits, `Ctrl+D` deletes and `Esc` goes back.

If a tunnel drops or its pod is replaced, pf reconnects by itself and keeps trying.

## 7. Certificate and kubectl

If your cluster needs a P12 client certificate, add it once:

```bash
pf cert add company.p12      # asks for the password, which is never stored
pf cert list
pf cert remove
```

pf then uses it for every service, unless the command sets its own certificate.
To run any other kubectl command with it, use `pf k` (needs kubectl installed):

```bash
pf k get pods -n prod
```

## 8. Cluster-host aliases

Lets your local app use the **same hostname it has in the cluster** instead of
`localhost`. It is off by default because it edits your system hosts file.

```bash
pf alias on        # turn on, then restart pf
pf alias           # status and active addresses
pf alias off
pf alias clear     # remove leftover entries from the hosts file
```

For `kubectl -n prod port-forward svc/postgres 15432:5432` you can now connect to:

```
postgres.prod.svc.cluster.local:15432
```

- **Use the local port** (`15432`), not the cluster one. To keep your app's config
  unchanged, make both ports the same, e.g. `5432:5432`.
- **The command must include `-n`** and a target such as `svc/` or `deploy/`. `pod/` targets get no automatic address.
- pf asks for admin rights (UAC / sudo) once per run and removes the entries when it
  exits. If you decline, `localhost` still works.
- Run everything in **one** pf; two running at once overwrite each other's addresses.

### Cluster domain isn't `cluster.local`?

The automatic address always ends in `.svc.cluster.local`. If your cluster uses another
domain (e.g. `cluster.kaveh`), or your app uses a different service name, run `pf edit`
and add the exact address from your app's config under the **local port**:

```json
"hostAlias": {
  "enable": true,
  "ports": {
    "15432": ["postgres.prod.svc.cluster.kaveh"]
  }
}
```

Restart pf and connect to `postgres.prod.svc.cluster.kaveh:15432`.

### Same local port, MongoDB and Kafka

- **Same local port:** with aliases on, services can share a local port. Each gets its
  own local IP, so connect by hostname, not `localhost`. If their hostnames are also
  the same (same service and namespace in two clusters), use different local ports.
- **MongoDB replica sets and Kafka:** their clients connect to each pod by name. With
  aliases on, pf opens a tunnel to every pod automatically.

## 9. Free busy ports

```bash
pf cleanup          # free the local ports of your saved services
pf cleanup --all    # kill every kubectl and ssh process (asks first)
```

> ⚠️ `pf cleanup` closes **whatever program** is using those ports, such as a local
> Postgres on 5432. pf never does this on its own.

## 10. Appearance

```bash
pf theme            # list themes
pf theme ocean      # default, ocean, sunset
pf icon on          # service icons; your terminal needs a Nerd Font
```

<details>
<summary>Custom theme and icons</summary>

Run `pf edit` and add:

```json
"themes": {
  "mine": { "accent": "#D32F2F", "heading": "#F5F5F5" }
},
"icon": {
  "enable": true,
  "ports": { "5432": { "color": "#4FC3F7" } }
}
```

Then run `pf theme mine`. Theme colors: `text`, `muted`, `border`, `accent`,
`accentAlt`, `warn`, `error`, `heading`, `selected`. Missing ones come from `default`.

Icons are chosen by the cluster-side port. Each can set a `glyph` (from the
[Nerd Font list](https://www.nerdfonts.com/cheat-sheet)) and a `color`; `icon.group`
does the same for groups.

</details>

## 11. Tab completion

```bash
pf completion install
```

Open a new terminal, and Tab completes commands, services and groups. Works in bash,
zsh, fish and PowerShell, but not in cmd.exe. If the wrong shell is detected, name it:
`pf completion install zsh`.

## 12. Update

```bash
pf update
```

## All commands

| Command | Short | What it does |
|---------|-------|--------------|
| `pf <name>` | | run a service or group |
| `add` | `a` | save a service |
| `discover` | `d` | find services in a namespace |
| `list` | `l` | list services |
| `run` | `r` | run services or groups (`ra` runs all) |
| `rename` | `mv` | rename a service or group |
| `delete` | `rm` | delete a service |
| `edit` | | edit the config |
| `group` | `g` | manage groups |
| `cert` | | manage the certificate |
| `kubectl` | `k` | run kubectl with the certificate |
| `alias` | | cluster-host aliases |
| `cleanup` | `c` | free ports |
| `theme` / `icon` | | appearance |
| `completion` | | Tab completion |
| `update` | `u` | update pf |
| `version` | `v` | show the version |
| `help` | `h` | show help |

## Troubleshooting

| Problem | Fix |
|---------|-----|
| Port is busy | Change the local port, or run `pf cleanup` |
| Service won't start | Read its log in the live view, then check the context, namespace and your access |
| Certificate error | Check `pf cert list`, then add the file again |
| Alias doesn't connect | Use the local port, and check the address with `pf alias` while pf is running |
| Antivirus warning | pf opens local ports, which can cause a false alarm. Compare the file with `SHA256SUMS.txt` |

## Files

Everything is in `~/.pf/`: `services.json` holds services, groups and settings, and
`certs/` holds the extracted certificate and private key. Don't share `certs/`.

## Build from source

Needs Go 1.26+:

```bash
go build -trimpath -o pf ./cmd/pf      # Windows: -o pf.exe
go test ./...
```

Bug reports and pull requests are welcome.
