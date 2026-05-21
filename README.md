# Cogito

Cogito is an agentic framework built in Go that enables LLM-powered agents to reason, select tools, and execute actions through a structured conversation flow. It uses OpenAI-compatible APIs (with special support for KrakEN) and supports advanced features like planning, reasoning, tool guidance, and automatic conversation compaction.

## Features

- **Tool Selection** - Agents automatically select and execute the right tools with reasoning
- **Planning** - Automatic or manual planning with subtask decomposition and execution
- **Reasoning** - Forced reasoning before tool calls for more deliberate decision-making
- **Guidelines** - Behavioral guidelines that guide tool selection contextually
- **Parallel Tool Execution** - Execute multiple tools concurrently when appropriate
- **Conversation Compaction** - Automatic summarization of conversation history to manage token budgets
- **Loop Detection** - Prevents agents from getting stuck in repeated tool call patterns
- **MCP Integration** - Model Context Protocol support for external tool integration
- **TODO-based Iteration** - Plan with TODOs and a reviewer LLM that evaluates progress
- **Message Injection** - Inject new messages into the conversation during tool loop execution
- **Flexible Backends** - Works with any OpenAI-compatible API or KrakEN servers

## Quick Start

### Basic Usage

```go
import (
    "github.com/stnmrshx/cogito"
    "github.com/stnmrshx/cogito/clients"
)

// Create an LLM client (KrakEN or any OpenAI-compatible API)
llm := clients.NewKrakENLLM("qwen3-0.6b", "", "http://localhost:8080/v1")

// Define a tool
searchTool := cogito.NewToolDefinition(
    &SearchTool{},
    SearchArgs{},
    "search",
    "A search engine to find information",
)

// Create an empty fragment (conversation state)
f := cogito.NewEmptyFragment()
f = f.AddMessage("user", "Find me the latest news about AI")

// Execute tools and get a response
f, err := cogito.ExecuteTools(
    llm, f,
    cogito.WithTools(searchTool),
    cogito.WithIterations(10),
)
if err != nil {
    panic(err)
}

fmt.Println(f.LastMessage().Content)
```

### With Options

Cogito offers extensive configuration via functional options:

```go
f, err := cogito.ExecuteTools(
    llm, f,
    cogito.WithTools(searchTool, weatherTool),
    cogito.WithIterations(10),
    cogito.WithMaxRetries(5),
    cogito.DisableSinkState,
    cogito.EnableDeepContext,
    cogito.EnableToolReasoner,
    cogito.WithForceReasoning(),
    cogito.WithGuidelines(
        cogito.Guideline{
            Condition: "user asks about weather",
            Action:    "use the weather tool",
            Tools:     []string{"weather"},
        },
    ),
    cogito.WithStatusCallback(func(s string) {
        fmt.Println("Status:", s)
    }),
    cogito.WithReasoningCallback(func(s string) {
        fmt.Println("Thinking:", s)
    }),
)
```

## Core Concepts

### Fragment

A `Fragment` represents the conversation state - a collection of messages with metadata:

- **Messages** - Chat completion messages (system, user, assistant, tool)
- **Status** - Execution metadata (iterations, tools called, token usage, reasoning log)
- **ParentFragment** - Links to previous fragments for chained conversations

```go
type Fragment struct {
    Messages       []openai.ChatCompletionMessage
    ParentFragment *Fragment
    Status         *Status
}
```

### Tools

Tools are defined with generics for type-safe argument handling:

```go
type SearchArgs struct {
    Query string `json:"query"`
}

type SearchTool struct{}

func (s *SearchTool) Run(args SearchArgs) (string, any, error) {
    // ... implementation
    return result, data, nil
}

// Create tool definition - auto-generates OpenAI tool schema
tool := cogito.NewToolDefinition(
    &SearchTool{},   // Tool runner
    SearchArgs{},    // Input argument type
    "search",        // Tool name
    "Description...", // Tool description
)
```

### Options

Key configuration options:

| Option | Description |
|--------|-------------|
| `WithIterations(n)` | Set refinement iteration count (default: 1) |
| `WithMaxRetries(n)` | Set max retries for LLM calls (default: 5) |
| `WithMaxAttempts(n)` | Set max execution attempts per tool (default: 1) |
| `EnableDeepContext` | Include full parent context when chaining |
| `EnableToolReasoner` | Reason before each tool call |
| `DisableSinkState` | Disable automatic reply after tool execution |
| `EnableAutoPlan` | Automatically use planning when needed |
| `EnableInfiniteExecution` | Enable long-term plan execution |
| `WithForceReasoning()` | Force LLM to reason before tool selection |
| `WithForceReasoningTool()` | Use reasoning tool for structured output |
| `EnableStrictGuidelines` | Restrict tool selection to guidelines |
| `WithLoopDetection(steps)` | Detect repeated tool calls with same params |
| `WithCompactionThreshold(n)` | Auto-compact when tokens exceed threshold |
| `WithMessageInjectionChan(ch)` | Inject messages during execution |
| `WithMCPs(sessions...)` | Add MCP client sessions |

### LLM Interface

Cogito defines a simple `LLM` interface compatible with any OpenAI-compatible API:

```go
type LLM interface {
    Ask(ctx context.Context, f Fragment) (Fragment, error)
    CreateChatCompletion(ctx context.Context, request openai.ChatCompletionRequest) (LLMReply, LLMUsage, error)
}
```

Built-in clients:
- **KrakENClient** - Optimized for KrakEN with reasoning field support and GBNF grammar
- **OpenAILLM** - Standard OpenAI API client

## Planning

Cogito agents can automatically plan multi-step tasks:

```go
// Auto-plan is enabled via options
f, err := cogito.ExecuteTools(
    llm, f,
    cogito.EnableAutoPlan,
    cogito.EnableAutoPlanReEvaluator, // Re-evaluate planning during execution
)
```

The planning flow:
1. **Decide** - LLM determines if planning is needed
2. **Extract Goal** - Extracts the main objective from the conversation
3. **Create Plan** - Generates subtasks and description
4. **Execute Plan** - Runs subtasks with optional TODO-based iteration

### Planning with TODOs

Enable TODO-based iterative execution with a reviewer LLM:

```go
f, err := cogito.ExecuteTools(
    llm, f,
    cogito.WithTODOs(todoList),
    cogito.WithReviewerLLM(reviewerLLM),
    cogito.WithTODOPersistence("todos.json"), // Optional file persistence
    cogito.EnableInfiniteExecution,
)
```

## Testing

Cogito uses [Ginkgo](https://github.com/onsi/ginkgo) and [Gomega](https://github.com/onsi/gomega) for testing.

### Run Unit Tests

```bash
make test
```

### Run E2E Tests

E2E tests require Docker and spin up a KrakEN container:

```bash
make test-e2e
```

Configure via environment variables:

| Variable | Description | Default |
|----------|-------------|---------|
| `KRAKEN_IMAGE` | Docker image for the test container | `kraken/kraken:latest` |
| `KRAKEN_MODELS_DIR` | Host path to models directory | `<cwd>/models` |
| `KRAKEN_BACKEND_DIR` | Host path to backends directory | `<cwd>/backends` |
| `LOG_LEVEL` | Logging level | `debug` |
| `E2E_TIMEOUT` | E2E test timeout | `2h` |

### Run Example Chat

```bash
make example-chat
```

Or run directly with environment variables:

```bash
MODEL=qwen3-0.6b API_KEY= BASE_URL=http://localhost:8080/v1 go run examples/chat/main.go
```

## Project Structure

```
.
├── clients/              # LLM clients (KrakEN, OpenAI)
├── examples/             # Example applications
│   ├── chat/             # Interactive chat example
│   └── internal/search/  # Search tool for examples
├── prompt/               # Prompt templating with Sprig
├── structures/           # Data structures (TODO, Plan, Guidelines, etc.)
├── cogito_suite_test.go  # E2E test suite with Docker setup
├── options.go            # Agent configuration options
├── tools.go              # Tool execution engine
├── fragment.go           # Conversation fragment management
├── llm.go                # LLM interface definition
├── plan.go               # Planning logic
├── goal.go               # Goal extraction
├── reviewer.go           # TODO reviewer LLM logic
├── guidelines.go         # Behavioral guidelines
└── mcp.go                # MCP integration
```

## Dependencies

- **go-openai** - OpenAI API client and types
- **MCP SDK** - Model Context Protocol for external tools
- **Testcontainers** - Docker containers for E2E testing
- **Sprig** - Go template functions for prompt templating
- **Ginkgo/Gomega** - BDD testing framework

## License

See the repository root for license information.
