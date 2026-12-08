# ARTEX research lab on WSL2

> Retired November 24, 2026. See `ENGLISH-LAB.md` for the active English fork.
> The commands below describe the retained legacy deployment and can restart it.

## Windows prerequisite

Initial inspection found no WSL package, Linux distribution, or Docker CLI.
This directory also has no `.git` metadata; it is currently a source snapshot.

In **PowerShell as Administrator**, install WSL and Ubuntu:

```powershell
wsl --install -d Ubuntu-24.04
```

If the built-in WSL command only says WSL is not installed, install the package
first, then retry the command above:

```powershell
winget install --id Microsoft.WSL --exact --source winget --accept-source-agreements --accept-package-agreements
```

Restart Windows if requested. Open Ubuntu and create your Linux username and
password. Verify `wsl --list --verbose` shows Ubuntu-24.04 using version 2.

## Install and start ARTEX

Inside Ubuntu, as your normal Linux user:

```bash
bash /mnt/c/research/artex/setup-wsl.sh
```

The script copies this snapshot into `~/research/artex`, installs Docker Engine
and Compose from Docker's Ubuntu repository, generates a database password,
starts ARTEX and PostgreSQL, and checks both health and database-backed auth
status. It requests your Linux sudo password. It does not configure an LLM or
launch research tasks. If interrupted after copying, rerun from the Linux copy:

```bash
bash ~/research/artex/setup-wsl.sh
```

Open <http://localhost:8787/setup>, set an administrator password, and configure
your provider, API key, and model in the LLM configuration page. A separate
provider API credential is required for agent activity. No key is needed just
to bring up the UI and database.

The lab builds this source snapshot with `Dockerfile.wsl`; the original
`autumn27/artex` image is unavailable. The first build downloads Go, Node,
dependencies, and browser tooling. `ARTEX_TAG` is unused by this lab deployment.
Record the local image ID before experiments. Edits to `skills/` are mounted
into the container. After Go or frontend edits, rebuild and recreate ARTEX:

```bash
sudo docker compose -f docker-compose.wsl.yml up -d --build artex
```

If the bootstrap reports systemd is unavailable, merge the following into
`/etc/wsl.conf` using `sudoedit`, preserving any existing settings:

```ini
[boot]
systemd=true
```

Then run `wsl --shutdown` in Windows PowerShell and reopen Ubuntu.

## Operate and collect evidence

Run these commands from `~/research/artex` inside Ubuntu:

```bash
sudo docker compose -f docker-compose.wsl.yml ps
curl -fsS http://localhost:8787/api/health
curl -fsS http://localhost:8787/api/auth/status
sudo docker compose -f docker-compose.wsl.yml logs -f --timestamps artex

# Save logs and image identity for an experiment.
mkdir -p data/exports
sudo docker compose -f docker-compose.wsl.yml logs --no-color --timestamps > data/exports/container.log
sudo docker compose -f docker-compose.wsl.yml images > data/exports/images.txt
sudo docker image inspect artex-lab:local --format '{{.Id}}' > data/exports/image-id.txt

# Stop services while retaining data, then start them again.
sudo docker compose -f docker-compose.wsl.yml stop
sudo docker compose -f docker-compose.wsl.yml up -d
```

PostgreSQL persists in the `artex-lab_pgdata` Docker volume. ARTEX's files,
recorded traffic, and evidence persist under `data/`. Skills live in `skills/`.
Container stdout logs rotate at five 20 MB files per service; export them before
recreating containers. Database backup example while the services are running:

```bash
sudo docker compose -f docker-compose.wsl.yml exec -T postgres sh -c 'pg_dump -U "$POSTGRES_USER" "$POSTGRES_DB"' > data/exports/artex.sql
```

UI/API port 8787 and recording proxy port 8788 bind to WSL loopback. PostgreSQL
has no published host port. Windows should reach the UI through WSL localhost
forwarding. Container `localhost` refers to that container; use an address
reachable from the container for lab targets and self-hosted LLM endpoints.

For detection engineering, enable **traffic capture** in ARTEX system settings
(the source defaults it off), and inspect task activity, commands, findings,
and traffic in the UI. Confirm collection with one small task against your lab
target before larger runs. Proxy capture covers traffic routed through ARTEX's
recording proxy; raw sockets and tools bypassing the proxy require separate
network capture. LLM recording is also off by default and can be enabled when
you need prompts/responses retained.

Agent tools run as Linux processes inside Docker. Windows process telemetry
does not provide a complete record of those commands. Collect Linux/container
process telemetry and target-side logs for detections; use a Windows target
when validating Windows endpoint detections. This Compose deployment provides
application packaging, not an isolated target network.

References: [Microsoft WSL installation](https://learn.microsoft.com/en-us/windows/wsl/install),
[Docker Engine on Ubuntu](https://docs.docker.com/engine/install/ubuntu/),
and the included ARTEX `README.md`.
