# GhostWalllet Python AI service

The Go backend calls this service over loopback HTTP:

- `POST /api/v1/interpret` adapts the Go request to the existing `interpret_request.py` contract and returns its structured intent.
- `POST /api/v1/evaluate-products` ranks only Go-supplied catalog IDs, then runs `final_stage.py` checks with the backend-provided spending policy.
- `GET /health` reports whether a model is configured; it does not expose credentials.

The existing standalone scripts are imported and called without changing their internal logic. The interpretation adapter uses the existing OpenAI-compatible provider configuration rather than the script's standalone local-model defaults. The backend remains authoritative for catalog data, checkout, spending approval, and payment state.

## Configure

Create a Python virtual environment and install the pinned dependency:

```bash
python3 -m venv .venv
. .venv/bin/activate
python -m pip install -r requirements.txt
cp -n .env.example .env
```

Set these values in `ai-service/.env`:

- `LLM_API_URL`: OpenAI-compatible API base URL (defaults to the OpenAI API).
- `LLM_MODEL`: provider model identifier; required.
- `LLM_API_KEY`: provider secret; required by hosted providers, optional for local providers without authentication.
- `PORT`: Python service port (defaults to `8000`).

Credentials stay in the Python service environment and are never sent to Angular. With `LLM_MODEL` missing, AI endpoints return `503` instead of fabricated interpretations or rankings. Provider calls have a 12-second timeout; rate limits, provider errors, and malformed JSON are returned as explicit service errors.

## Run (Windows PowerShell)

```powershell
py -3 -m venv .venv
.\.venv\Scripts\python.exe -m pip install -r requirements.txt
if (-not (Test-Path .env)) { Copy-Item .env.example .env }
.\.venv\Scripts\python.exe app\main.py
```

## Test

From `ai-service`:

```bash
.venv/bin/python -m unittest discover -s tests -v
```

```powershell
.\.venv\Scripts\python.exe -m unittest discover -s tests -v
```

The automated tests use injected/mocked model outputs; they verify the real script adapters and final-stage contract but do not claim a live provider call.
