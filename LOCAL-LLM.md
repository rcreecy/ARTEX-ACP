# Local Qwen model for ARTEX

> Retired November 24, 2026. The local model service is stopped and disabled.
> See `ENGLISH-LAB.md` for the replacement deployment. Commands below can restart it.

This host uses llama.cpp in Ubuntu-24.04 on WSL2 and the
`Huihui-Qwen3-Coder-30B-A3B-Instruct-abliterated.Q4_K_M.gguf` model.

## Installed locations

- Model: `K:\models\qwen3-coder-30b-abliterated\` on Windows, or
  `/mnt/k/models/qwen3-coder-30b-abliterated/` inside WSL.
- Model provenance: `model-source.json` beside the model records its repository,
  revision, size, and SHA-256 checksum.
- Runtime source and binary: `/home/ryanc/research/llama.cpp/` and
  `build/bin/llama-server` within that directory.
- llama.cpp revision: `0ce7f213b0749fa4dee4e87d8ae7bf63e621c1ad`.
- Linux service: `/etc/systemd/system/artex-llm.service`; a copy of the unit
  is included beside this guide.
- Local inference API key: `/home/ryanc/.config/artex-llm/api.key`, readable
  only by the Linux account and root. ARTEX stores the matching key in its profile.

The model is stored on K: to preserve C: space. `--load-mode none` and
`--lazy-mode off` load the weights into RAM instead of reading experts from
the Windows mount during inference. Initial loading still reads the whole file.

## Start, stop, and inspect

Inside Ubuntu:

```bash
sudo systemctl start artex-llm
sudo systemctl status artex-llm --no-pager
sudo journalctl -u artex-llm -n 60 --no-pager
curl -fsS http://172.18.0.1:8000/health

# Stop inference and release its RAM; ARTEX itself keeps running.
sudo systemctl stop artex-llm
```

The service is enabled to start when Ubuntu's systemd starts. Windows must
start the distro first; enabling a Linux service does not launch WSL at Windows
login. Open Ubuntu or run `wsl -d Ubuntu-24.04` in PowerShell.
Stopping the model does not disable it for the next distro startup. To do that:

```bash
sudo systemctl disable --now artex-llm
# Restore automatic startup:
sudo systemctl enable --now artex-llm
```

ARTEX's existing Docker services are managed separately:

```bash
cd ~/research/artex
sudo docker compose -f docker-compose.wsl.yml up -d
```

## ARTEX profile

Open <http://localhost:8787/system/llm>. The local profile uses:

| Setting | Value |
|---|---|
| Name | Local Qwen3-Coder |
| Provider / format | OpenAI / `openai` |
| Base URL | `http://172.18.0.1:8000/v1` |
| Model ID | `qwen3-coder-local` |
| Context window | 16K (16,384 tokens on the server) |
| Maximum output | 2,048 tokens |
| Streaming | Enabled |
| Thinking / reasoning parameters | Leave empty |
| API key | The generated local key; already stored in the profile |

One ARTEX worker and one inference slot are configured for this CPU baseline.
Keep the first run to one small lab task. The model service has eight generation
threads and eight prompt-processing threads; it does not use the UHD 630 GPU.
The service does not include its own command-execution agent; ARTEX owns tools.

The model binds only to the current `artex-lab_default` Docker bridge gateway
(`172.18.0.1`), so ARTEX can reach it from its container. This address is not
the model's Windows localhost URL. If Docker recreates the lab network with a
different subnet, update the unit's `--host` and the ARTEX profile's base URL:

```bash
sudo docker network inspect artex-lab_default --format '{{range .IPAM.Config}}{{.Gateway}}{{end}}'
sudo systemctl edit --full artex-llm
sudo systemctl daemon-reload
sudo systemctl restart artex-llm
```

If the ARTEX connection-test button reports a timeout, check the model service
logs. ARTEX's test has a fixed 30-second limit, which can be too short during
loading or a cold CPU prompt. A healthy HTTP endpoint alone does not prove tool
calling; deployment verification also uses a harmless function and tool result.

## Evidence and changes

ARTEX traffic capture covers target traffic routed through its recording proxy;
LLM recording is a separate setting. Enable the latter if prompts, responses,
and tool requests are part of the research evidence. No research targets are
contacted by the deployment's smoke test.

The 16K context is a total budget for instructions, tool schemas, history, and
output. If a real task exceeds it, increase `--ctx-size` in the service and the
profile's context window together, then restart the service. RAM use and prompt
processing time increase with context. Benchmark a small task before changing
worker concurrency.

The modified checkpoint's tool reliability and refusal behavior are not
established by its name; compare against a stock model if these are experiment
variables.

## Deployment verification (November 24, 2026)

- Model size and SHA-256 matched the pinned Hugging Face file.
- Model health endpoint returned OK; the local service was enabled and active.
- From ARTEX's container, the models endpoint, a streamed function call with
  JSON arguments, and a streamed follow-up consuming its result all passed.
  The answer was `ARTEX_LOCAL_LLM_OK`.
- The first turn took 7.56 seconds (first output 6.24 seconds); the second
  took 1.72 seconds (first output 1.08 seconds). These are tiny smoke-test
  timings, not representative ARTEX task benchmarks.
- WSL used about 20 GiB RAM with the model loaded and no swap use.
- ARTEX's startup log confirmed the saved OpenAI profile and `workers=1`.
- Windows could still reach ARTEX's health endpoint after restart.

Repeat the harmless container-side test from Ubuntu:

```bash
sudo python3 ~/research/artex/verify-local-llm.py
```

`activate-local-llm.py` registers the profile through local PostgreSQL
administrator access and restarts ARTEX. It refuses to replace other LLM
profiles. It was used only after the tool test passed; ordinary operation
does not require rerunning it.
