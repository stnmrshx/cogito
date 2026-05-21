# AGENTS.md - Cogito

## Run

```bash
make test          # unit tests (skips e2e)
make test-e2e      # integration (spins up KrakEN Docker container, 2h timeout)
make example-chat  # run interactive chat example
ginkgo --label-filter="!e2e"  # skip e2e explicitly
ginkgo --label-filter="e2e"   # e2e only
```

E2E tests use `Label("e2e")` and the suite hooks in `cogito_suite_test.go` start/stop Docker. Unit tests are safe to run without Docker.

## Prerequisites for testing

- Docker must be running for E2E (unit tests work fine without it).
- Default model: `stnmrshx/mcp-kra:latest` — configurable via env `KRAKEN_IMAGE`.
- Host dirs `models/` and `backends/` are mounted into the KrakEN container as `/models` and `/backends`. Override with `KRAKEN_MODELS_DIR`, `KRAKEN_BACKEND_DIR`.
- E2E tests call a Kraken-compatible API on mapped port 8080 (use `$KRAKEN_API_PORT` env to override host port, or set the `port` field in the client).

## Key files for understanding execution flow

| File | Purpose |
|------|---------|
| `tools.go` | `ExecuteTools()` orchestrator — enters TOOL_LOOP, picks tools, loops until sink/stop |
| `llm.go` | LLM interface definition and `Ask()` call |
| `fragment.go` | `Fragment` struct — holds messages + status (iterations, plans, TODOs) |
| `options.go` | `Options` config struct used throughout |
| `tools_e2e_test.go` | E2E examples: user tools, MCP tools, autoplan |
| `prompt/prompt.go` | All prompt templates (planning, goal tracking, compaction, etc.) |
| `clients/kraken_client.go` | KrakEN client with extra reasoning field and GBNF grammar constraints |

## Architecture notes

- Single-package module (`github.com/stnmrshx/cogito`) at root. Subpackages: `prompt`, `clients`, `tests/mock`.
- Tool execution is generic: `ToolDefinition[T]` where T is the args struct. Use `NewToolDefinition(tool, argsStruct{}, name, description)` to register.
- The agent loop in `ExecuteTools()` can run tool calls **in parallel** or **sequentially** (controlled by options). After all tools return, results are appended and it loops back for another decision step.
- Auto-plan mode (`EnableAutoPlan`) triggers a planning phase before the tool loop — LLM breaks the goal into subtasks, then executes them with feedback-driven re-evaluation between steps.
- TODO-based iteration: prompts exist for generating TODOs from plans, tracking completion in conversation, and reviewing work results.

## Test quirks

- `tools_test.go` uses a mock OpenAI client (`tests/mock`). E2E tests use real Docker containers or MCP server subprocesses (e.g., `ghcr.io/stnmrshx/mcps/weather:master` for weather tool).
- E2E suite hooks in `cogito_suite_test.go`: `SetupKraken()` starts the container before all tests; `StopKrakenContainer()` stops it after. Don't run `ginkgo` twice without cleaning up — old containers may linger on port 8080.
- For single e2e test: `ginkgo --label-filter="e2e" --focus="autoplan"` or use the `--focus` flag with any It() label.
- E2E tests are expensive (Docker spin-up + API calls). Use `--label-filter="!e2e"` in CI to speed up runs.

## Style / conventions

- Uses Ginkgo/Gomega (`github.com/onsi/ginkgo/v2`, `github.com/onsi/gomega`) — dot-imports used in test files (`. "github.com/stnmrshx/cogito"`).
- Prompt templates use sprig functions (`toJson`, `add1`) via `github.com/Masterminds/sprig/v3`.
- The `KrakENClient` adds a `reasoning` field to the OpenAI API response (for models that emit chain-of-thought reasoning tokens). GBNF grammar constraints can be passed for structured output.
