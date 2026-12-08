#!/usr/bin/env bash
# Run as your normal Ubuntu WSL user: bash /mnt/c/research/artex/setup-wsl.sh
set -euo pipefail
umask 077

if ! grep -qi microsoft /proc/sys/kernel/osrelease; then
  echo 'Run this script inside Ubuntu on WSL2.' >&2
  exit 1
fi
source /etc/os-release
if [[ "$ID" != ubuntu ]]; then
  echo 'This bootstrap supports Ubuntu only.' >&2
  exit 1
fi
if [[ $(id -u) == 0 ]]; then
  echo 'Run as your normal Linux user; the script uses sudo when needed.' >&2
  exit 1
fi
if [[ $(ps -p 1 -o comm=) != systemd ]]; then
  echo 'Enable systemd in /etc/wsl.conf ([boot] then systemd=true), run wsl --shutdown from Windows, then retry.' >&2
  exit 1
fi

source_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
lab_dir="${ARTEX_LAB_DIR:-$HOME/research/artex}"
if [[ "$source_dir" != "$lab_dir" ]]; then
  if [[ -e "$lab_dir" ]]; then
    echo "Destination already exists: $lab_dir. Run its setup-wsl.sh to reuse it, or set ARTEX_LAB_DIR to a new directory." >&2
    exit 1
  fi
  mkdir -p "$lab_dir"
  cp -a "$source_dir/." "$lab_dir/"
fi
cd "$lab_dir"

sudo -v
if ! command -v docker >/dev/null || ! sudo docker compose version >/dev/null 2>&1; then
  sudo apt-get update
  sudo apt-get install -y ca-certificates curl
  sudo install -m 0755 -d /etc/apt/keyrings
  sudo curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
  sudo chmod a+r /etc/apt/keyrings/docker.asc
  printf 'Types: deb\nURIs: https://download.docker.com/linux/ubuntu\nSuites: %s\nComponents: stable\nArchitectures: %s\nSigned-By: /etc/apt/keyrings/docker.asc\n' \
    "${UBUNTU_CODENAME:-$VERSION_CODENAME}" "$(dpkg --print-architecture)" \
    | sudo tee /etc/apt/sources.list.d/docker.sources >/dev/null
  sudo apt-get update
  sudo apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
fi
sudo systemctl enable --now docker
sudo apt-get install -y curl

if [[ ! -f .env ]]; then
  cp .env.example .env
  password="$(od -An -N24 -tx1 /dev/urandom | tr -d ' \n')"
  sed -i "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$password/" .env
  unset password
fi
chmod 600 .env
mkdir -p data
compose=(sudo docker compose -f docker-compose.wsl.yml)
"${compose[@]}" config --quiet
"${compose[@]}" pull postgres
"${compose[@]}" build artex
"${compose[@]}" up -d

ready=false
for ((attempt=0; attempt<60; attempt++)); do
  if curl --fail --silent http://127.0.0.1:8787/api/health >/dev/null && \
     curl --fail --silent http://127.0.0.1:8787/api/auth/status >/dev/null; then
    ready=true
    break
  fi
  sleep 2
done
if [[ "$ready" != true ]]; then
  "${compose[@]}" ps
  "${compose[@]}" logs --tail 80
  echo 'ARTEX did not become ready. Inspect the logs above.' >&2
  exit 1
fi
"${compose[@]}" images
printf '\nARTEX is ready: http://localhost:8787/setup\nLab directory: %s\nSet your administrator password, then configure an LLM in the UI.\n' "$lab_dir"
