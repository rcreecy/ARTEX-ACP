"""Register this host's local model in an otherwise unconfigured ARTEX lab.

Run as root inside WSL after the model passes verify-local-llm.py.
Uses local PostgreSQL administrator access and restarts only the ARTEX container.
Does not change the ARTEX administrator password or existing provider profiles.
"""
from pathlib import Path
import subprocess

key = Path('/home/ryanc/.config/artex-llm/api.key').read_text().strip()
if len(key) != 64 or any(c not in '0123456789abcdef' for c in key):
    raise SystemExit('Unexpected local key format.')
compose = ['docker', 'compose', '-f', 'docker-compose.wsl.yml']
cwd = '/home/ryanc/research/artex'
sql = f"""
BEGIN;
LOCK TABLE llm_profiles IN EXCLUSIVE MODE;
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM llm_profiles WHERE name <> 'Local Qwen3-Coder') THEN
    RAISE EXCEPTION 'Other LLM profiles exist; select the local profile in the UI instead.';
  END IF;
END $$;
INSERT INTO llm_profiles
  (name, format, base_url, model, api_key, api_key_hint, context_window_k,
   streaming, max_tokens, is_default)
VALUES
  ('Local Qwen3-Coder', 'openai', 'http://172.18.0.1:8000/v1',
   'qwen3-coder-local', '{key}', 'local-key', 16, true, 2048, true)
ON CONFLICT (name) DO UPDATE SET
  format=excluded.format, base_url=excluded.base_url, model=excluded.model,
  api_key=excluded.api_key, api_key_hint=excluded.api_key_hint,
  context_window_k=excluded.context_window_k, streaming=excluded.streaming,
  max_tokens=excluded.max_tokens, is_default=true;
INSERT INTO settings (key, value) VALUES ('workers', '1')
ON CONFLICT (key) DO UPDATE SET value=excluded.value, updated_at=now();
COMMIT;
"""
result = subprocess.run(compose + ['exec','-T','postgres','psql','-U','artex',
    '-d','artex','-v','ON_ERROR_STOP=1'], input=sql, text=True,
    capture_output=True, cwd=cwd)
if result.returncode:
    raise SystemExit(result.stderr.replace(key, '[redacted]'))
print('Saved local OpenAI profile: 16K context, 2048 output tokens, one worker.')
subprocess.run(compose + ['restart', 'artex'], cwd=cwd, check=True)
