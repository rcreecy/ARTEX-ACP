# English ARTEX lab

The active deployment is BaaRai/ARTEX v0.7.0, commit
`22ae88afabf66e47e73644a0528d8b427c4c80b8`, built from source inside
Ubuntu-24.04 on WSL2. Its source and runtime configuration are in
`/home/ryanc/research/artex-english`.

Open <http://localhost:8787>. English is the default UI language; the fork also
has a language selector. This is a separate fork with behavior changes, not
only a translation of the old snapshot.

## First login and Groq

On the setup page, enter the one-time setup token and choose your administrator
password. Retrieve the token inside Ubuntu if the setup form is not prefilled:

```bash
cd ~/research/artex-english
sudo docker compose logs artex | grep 'Setup token'
```

Then open **System -> LLM**, add a profile, and enter:

| Field | Value |
|---|---|
| Name | Groq GPT-OSS 120B |
| Format | OpenAI |
| Base URL | `https://api.groq.com/openai/v1` |
| Model | `openai/gpt-oss-120b` |
| API key | Your Groq key, entered directly in the UI |
| Context window | 128K |
| Streaming | Enabled |
| Maximum output | 2048 initially |
| Reasoning effort | `low` initially |

Save, test the connection, and activate the profile. Start with one worker and
one small task. Hosted inference avoids local CPU decoding, but your free API
quota still limits prompts and repeated turns. A 128K model context does not
mean a free account can submit a 128K prompt: the provider's separate tokens
per minute quota applies. Check your Groq account's actual limits before a run.
The hosted model differs from the previous abliterated local checkpoint.

The Groq API key has not been requested in chat or copied from the old setup.
The new database, runtime files, and encryption keys are separate from the old
deployment. Preserve the new `keys/` directory when backing up the database;
stored provider secrets depend on it.

## Operations

Inside Ubuntu:

```bash
cd ~/research/artex-english
sudo docker compose ps
sudo docker compose logs -f --tail 100 artex
sudo docker compose stop
sudo docker compose up -d
```

The local `.env` selects project `artex-english`, Compose files
`docker-compose.yml:compose.local.yml`, and release version v0.7.0.
`compose.local.yml` names the image `artex-english:local`.
UI/API and capture-proxy ports remain bound to host loopback. PostgreSQL has no
published host port. The new database volume is `artex-english_pgdata`.

The services have `restart: unless-stopped`; they resume when Docker starts
inside Ubuntu. Windows must still start the WSL distribution. API readiness:

```bash
curl -fsS http://localhost:8787/api/health
curl -fsS http://localhost:8787/api/auth/status
```

## Retired deployment and rollback

The old Chinese build's containers and Docker network were removed. Its
database volume `artex-lab_pgdata`, source files, and snapshot remain available.
The CPU model's `artex-llm` service was stopped and disabled. The model file on
K: remains available but is not loaded or running.

Backup: `/home/ryanc/research/artex-backups/legacy-20261124/`:

- `postgres.dump`: custom-format PostgreSQL dump, validated with `pg_restore --list`.
- `runtime-files.tar.gz`: environment, data, skills, and lab Compose configuration.
- `jwt.key`: original signing key.
- `SHA256SUMS`: verified hashes for the dump and runtime archive.

To return to the old lab using its retained database volume, stop the English
services first to release the ports:

```bash
cd ~/research/artex-english
sudo docker compose stop
cd ~/research/artex
sudo docker compose -f docker-compose.wsl.yml up -d
sudo systemctl enable --now artex-llm
```

This rollback starts the retained old services; it does not copy new English
fork data back into the older schema. Avoid `down -v` unless you intend to
delete the corresponding database volume.

References: [English fork](https://github.com/BaaRai/ARTEX),
[Groq OpenAI compatibility](https://console.groq.com/docs/openai),
[Groq limits](https://console.groq.com/docs/rate-limits).
