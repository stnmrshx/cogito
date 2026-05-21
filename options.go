package cogito

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stnmrshx/cogito/prompt"
	"github.com/stnmrshx/cogito/structures"
	"github.com/stnmrshx/xlog"
	"github.com/sashabaranov/go-openai"
)

// MessageInjectionResult itu feedback soal message yang berhasil di-inject
type MessageInjectionResult struct {
	Count    int // Jumlah message yang berhasil di-inject
	Position int // Posisi di fragment tempat message ditambahanin
}

// Options tuh isinya semua config option buat Cogito agent
// Bisa customize behavior, tools, prompts, sama execution parameters
type Options struct {
	prompts                           prompt.PromptMap
	maxIterations                     int
	tools                             Tools
	deepContext                       bool
	toolReasoner                      bool
	autoPlan                          bool
	planReEvaluator                   bool
	statusCallback, reasoningCallback func(string)
	gaps                              []string
	context                           context.Context
	infiniteExecution                 bool
	maxAttempts                       int
	feedbackCallback                  func() *Fragment
	toolCallCallback                  func(*ToolChoice, *SessionState) ToolCallDecision
	maxAdjustmentAttempts             int
	toolCallResultCallback            func(ToolStatus)
	strictGuidelines                  bool
	mcpSessions                       []*mcp.ClientSession
	guidelines                        Guidelines
	mcpPrompts                        bool
	mcpArgs                           map[string]string
	maxRetries                        int
	loopDetectionSteps                int
	forceReasoning                    bool
	forceReasoningTool                bool
	guidedTools                       bool
	parallelToolExecution             bool

	startWithAction []*ToolChoice

	sinkState bool

	sinkStateTool ToolDefinitionInterface

	// Message injection buat concurrent conversation updates
	messageInjectionChan       chan openai.ChatCompletionMessage
	messageInjectionResultChan chan MessageInjectionResult

	// TODO-based iterative execution options
	reviewerLLMs        []LLM
	todoPersistencePath string
	todos               *structures.TODOList

	messagesManipulator func([]openai.ChatCompletionMessage) []openai.ChatCompletionMessage

	// Compaction options - otomatis compaction conversation based token count
	compactionThreshold    int // Token count threshold yang trigger compaction (0 = disabled)
	compactionKeepMessages int // Jumlah recent messages yang dicostumize abis compaction
}

type Option func(*Options)

func defaultOptions() *Options {
	return &Options{
		maxIterations:          1,
		maxAttempts:            1,
		maxRetries:             5,
		loopDetectionSteps:     0,
		forceReasoning:         false,
		maxAdjustmentAttempts:  5,
		sinkStateTool:          &defaultSinkStateTool{},
		sinkState:              true,
		context:                context.Background(),
		statusCallback:         func(s string) {},
		reasoningCallback:      func(s string) {},
		compactionThreshold:    0,  // Disabled defaultnya
		compactionKeepMessages: 10, // Njaga 10 recent messages defaultnya
	}
}

func (o *Options) Apply(opts ...Option) {
	for _, opt := range opts {
		opt(o)
	}
}

var (
	// EnableDeepContext aktifin full context ke LLM pas chaining conversations
	// Bisa kasih hasil lebih bagus tapi konteksnya jadi lebih gede.
	EnableDeepContext Option = func(o *Options) {
		o.deepContext = true
	}

	// EnableToolReasoner aktifin reasoning soal perlunya call tool lain
	// Sebelum tiap tool call, biar gk kebanyakan call tools yang gk perlu.
	EnableToolReasoner Option = func(o *Options) {
		o.toolReasoner = true
	}

	// DisableSinkState matengin penggunaan sink state
	// pas LLM mutusin kalau gk ada tool yang dipanggil
	DisableSinkState Option = func(o *Options) {
		o.sinkState = false
	}

	// EnableInfiniteExecution aktifin infinite, long-term execution di Plans
	EnableInfiniteExecution Option = func(o *Options) {
		o.infiniteExecution = true
	}

	// EnableStrictGuidelines ngeforcir cogito buat milih tool cuma dari guidelines
	EnableStrictGuidelines Option = func(o *Options) {
		o.strictGuidelines = true
	}

	// EnableAutoPlan aktifin cogito buat otomatis pake planning kalau butuh
	EnableAutoPlan Option = func(o *Options) {
		o.autoPlan = true
	}

	// EnableAutoPlanReEvaluator aktifin cogito buat re-evaluasi otomatis perlunya planning
	EnableAutoPlanReEvaluator Option = func(o *Options) {
		o.planReEvaluator = true
	}

	// EnableMCPPrompts aktifin penggunaan MCP prompts
	EnableMCPPrompts Option = func(o *Options) {
		o.mcpPrompts = true
	}

	// EnableGuidedTools aktifin filtering tools pake guidance berdasarkan deskripsinya.
	// Kalau gk ada guidelines, bikin virtual guidelines buat semua tools lewat deskripsinya.
	// Kalau guidelines udah ada, bikin virtual guidelines buat tools yang gk ada di guideline mana pun.
	EnableGuidedTools Option = func(o *Options) {
		o.guidedTools = true
	}

	// EnableParallelToolExecution aktifin parallel execution beberapa tool calls.
	// kalau aktif, LLM bisa milih beberapa tools dan mereka bakal dieksekusi barengan.
	EnableParallelToolExecution Option = func(o *Options) {
		o.parallelToolExecution = true
	}
)

// WithIterations bisa buat set jumlah refinement iterations
func WithIterations(i int) func(o *Options) {
	return func(o *Options) {
		o.maxIterations = i
	}
}

func WithSinkState(tool ToolDefinitionInterface) func(o *Options) {
	return func(o *Options) {
		o.sinkState = true
		o.sinkStateTool = tool
	}
}

// WithPrompt bisa buat set custom prompt buat PromptType tertentu
func WithPrompt(t prompt.PromptType, p prompt.StaticPrompt) func(o *Options) {
	return func(o *Options) {
		if o.prompts == nil {
			o.prompts = make(prompt.PromptMap)
		}

		o.prompts[t] = p
	}
}

// WithTools bisa buat set tools yang tersedia buat Agent.
// Pass *ToolDefinition[T] instances - mereka bakal auto-generate openai.Tool via method Tool().
// Contoh: WithTools(&ToolDefinition[SearchArgs]{...}, &ToolDefinition[WeatherArgs]{...})
func WithTools(tools ...ToolDefinitionInterface) func(o *Options) {
	return func(o *Options) {
		o.tools = append(o.tools, tools...)
	}
}

// WithStatusCallback set callback function buat terima status updates selama execution
func WithStatusCallback(fn func(string)) func(o *Options) {
	return func(o *Options) {
		o.statusCallback = fn
	}
}

// WithGaps nambahin knowledge gaps yang harus dikejar sama agent
func WithGaps(gaps ...string) func(o *Options) {
	return func(o *Options) {
		o.gaps = append(o.gaps, gaps...)
	}
}

// WithContext set execution context buat agent
func WithContext(ctx context.Context) func(o *Options) {
	return func(o *Options) {
		o.context = ctx
	}
}

// WithMaxAttempts set jumlah maximum execution attempts
func WithMaxAttempts(i int) func(o *Options) {
	return func(o *Options) {
		o.maxAttempts = i
	}
}

// WithFeedbackCallback set callback buat get continous feedback selama execution plans
func WithFeedbackCallback(fn func() *Fragment) func(o *Options) {
	return func(o *Options) {
		o.feedbackCallback = fn
	}
}

// WithToolCallBack bisa buat set callback buat intercept dan modify tool calls sebelum execution
// Callbacknya terima proposed tool choice sama session state, terus balik dengan ToolCallDecision
// yang bisa approve, reject, kasih adjustment feedback, atau langsung modify tool choice
func WithToolCallBack(fn func(*ToolChoice, *SessionState) ToolCallDecision) func(o *Options) {
	return func(o *Options) {
		o.toolCallCallback = fn
	}
}

// WithMaxAdjustmentAttempts set jumlah maximum adjustment attempts pas pake tool call callbacks
// Ini mencegah infinite loop kalau user kasih adjustment feedback
// Defaultnya 5 attempts
func WithMaxAdjustmentAttempts(attempts int) func(o *Options) {
	return func(o *Options) {
		o.maxAdjustmentAttempts = attempts
	}
}

// WithToolCallResultCallback jalankan callback tiap tool result
func WithToolCallResultCallback(fn func(ToolStatus)) func(o *Options) {
	return func(o *Options) {
		o.toolCallResultCallback = fn
	}
}

// WithGuidelines nambahin behavioral guidelines buat diikuti agent.
// Guidelinesnya bikin milih tool yang lebih curated dan cuma yang relevan aja yang ditampilin ke LLM pas pemilihan tool.
func WithGuidelines(guidelines ...Guideline) func(o *Options) {
	return func(o *Options) {
		o.guidelines = append(o.guidelines, guidelines...)
	}
}

// WithMCPs nambahin Model Context Protocol client sessions buat integrasi tools eksternal.
// Kalau dispecific, tools yang available di MCPs bakal tersedia buat cogito pipelines
func WithMCPs(sessions ...*mcp.ClientSession) func(o *Options) {
	return func(o *Options) {
		o.mcpSessions = append(o.mcpSessions, sessions...)
	}
}

// WithMCPArgs set arguments buat MCP prompts
func WithMCPArgs(args map[string]string) func(o *Options) {
	return func(o *Options) {
		o.mcpArgs = args
	}
}

// WithMessagesManipulator bisa buat manipulate messages sebelum dikirim ke LLM
// Ini useful buat tambahin tambahan system messages atau context lain yang perlu berubah selama execution
func WithMessagesManipulator(fn func([]openai.ChatCompletionMessage) []openai.ChatCompletionMessage) func(o *Options) {
	return func(o *Options) {
		o.messagesManipulator = fn
	}
}

// WithMaxRetries set jumlah maximum retries buat LLM calls
func WithMaxRetries(retries int) func(o *Options) {
	return func(o *Options) {
		o.maxRetries = retries
	}
}

// WithLoopDetection aktifin loop detection biar gk ada tool call berulang-ulang
// Kalau tool yang sama dengan params yang sama dipanggil lebih dari 'steps' kali, bakal ketahuan
func WithLoopDetection(steps int) func(o *Options) {
	return func(o *Options) {
		o.loopDetectionSteps = steps
	}
}

// WithForceReasoning aktifin forcing LLM buat reasoning sebelum milih tools
func WithForceReasoning() func(o *Options) {
	return func(o *Options) {
		o.forceReasoning = true
		o.sinkState = true
	}
}

// WithForceReasoningTool aktifin forcing LLM buat pake reasoning tool sebelum milih tools.
// Ini bikin structured output dari LLM bukan free text yang bisa aja
// ngandung tool call JSON.
func WithForceReasoningTool() func(o *Options) {
	return func(o *Options) {
		o.forceReasoningTool = true
		o.forceReasoning = true
		o.sinkState = true
	}
}

// WithStartWithAction set initial tool choice buat mulai
func WithStartWithAction(tool ...*ToolChoice) func(o *Options) {
	return func(o *Options) {
		o.startWithAction = append(o.startWithAction, tool...)
	}
}

// WithReasoningCallback set callback function buat terima reasoning updates selama execution
func WithReasoningCallback(fn func(string)) func(o *Options) {
	return func(o *Options) {
		o.reasoningCallback = fn
	}
}

// WithReviewerLLM specify judge LLM untuk Planning dengan TODOs.
// Kalau disediain barengan plan, aktifin Planning with TODOs dimana judge LLM
// review work abis tiap iteration dan mutusin apakah goal execution udah kelar atau butuh rework.
func WithReviewerLLM(reviewerLLMs ...LLM) func(o *Options) {
	return func(o *Options) {
		o.reviewerLLMs = append(o.reviewerLLMs, reviewerLLMs...)
	}
}

// WithTODOPersistence aktifin file-based TODO persistence.
// TODOs bakal disimpen ke dan dimuat dari file path yang dispecific.
func WithTODOPersistence(path string) func(o *Options) {
	return func(o *Options) {
		o.todoPersistencePath = path
	}
}

// WithTODOs sediain TODO list in-memory buat TODO-based iterative execution.
// Kalau gk disediain, TODOs bakal auto-generate dari plan subtasks.
func WithTODOs(todoList *structures.TODOList) func(o *Options) {
	return func(o *Options) {
		o.todos = todoList
	}
}

// WithMessageInjectionChan set channel buat inject message baru selama tool loop execution.
// Users bisa kirim messages lewat channel ini, dan mereka bakal di-append ke fragment abis tiap iteration.
// Kalau nil (default), fitur ini disabled.
// Kalau closed channel, gk ada message lagi yang diterima.
func WithMessageInjectionChan(ch chan openai.ChatCompletionMessage) func(o *Options) {
	return func(o *Options) {
		o.messageInjectionChan = ch
	}
}

// WithMessageInjectionResultChan set channel buat terima feedback soal injected messages.
// Setiap message injection attempt, ada MessageInjectionResult yang dikirim balik yang isinya:
// - Count: jumlah message berhasil ditambahin
// - Position: dimana di fragment mereka ditambahanin
// - Err: error kalau validasi atau injection gagal
// Kalau nil (default), feedback disabled.
func WithMessageInjectionResultChan(ch chan MessageInjectionResult) func(o *Options) {
	return func(o *Options) {
		o.messageInjectionResultChan = ch
	}
}

// WithCompactionThreshold set token count threshold yang trigger automatic
// conversation compaction. Kalau total tokens di response >= threshold,
// conversation bakal dicompact biar tetap within limit.
// Set ke 0 (default) buat disable auto compaction.
func WithCompactionThreshold(threshold int) func(o *Options) {
	return func(o *Options) {
		o.compactionThreshold = threshold
	}
}

// WithCompactionKeepMessages set jumlah recent messages yang dijaga abis
// compaction. Defaultnya 10. Ini cuma apply kalau WithCompactionThreshold diset.
func WithCompactionKeepMessages(count int) func(o *Options) {
	return func(o *Options) {
		o.compactionKeepMessages = count
	}
}

type defaultSinkStateTool struct{}

func (d *defaultSinkStateTool) Execute(args map[string]any) (string, any, error) {
	reasoning, ok := args["reasoning"].(string)
	if !ok {
		return "", nil, nil
	}
	xlog.Debug("[defaultSinkStateTool] Jalankan default sink state tool", "reasoning", reasoning)
	return reasoning, reasoning, nil
}

func (d *defaultSinkStateTool) Tool() openai.Tool {
	return openai.Tool{
		Type: openai.ToolTypeFunction,
		Function: &openai.FunctionDefinition{
			Name:        "reply",
			Description: "This tool is used to reply to the user",
		},
	}
}
