package cogito

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/stnmrshx/cogito/prompt"
	"github.com/stnmrshx/xlog"
	"github.com/sashabaranov/go-openai"
	"github.com/sashabaranov/go-openai/jsonschema"
)

var (
	ErrNoToolSelected              error = errors.New("gk ada tool yang dipilih sama LLM")
	ErrLoopDetected                error = errors.New("loop ketahuan: tool yang sama dipanggil terus-terusan pake params yg sama")
	ErrToolCallCallbackInterrupted error = errors.New("nggak lanjut karena ToolCallCallback nge-gate")
)

type ToolStatus struct {
	Executed      bool
	ToolArguments ToolChoice
	Result        string
	Name          string
	ResultData    any
}

type SessionState struct {
	ToolChoice *ToolChoice `json:"tool_choice"`
	Fragment   Fragment    `json:"fragment"`
}

// decisionResult itu nampung hasil keputusan tool dari LLM
type decisionResult struct {
	toolChoices []*ToolChoice
	message     string
	reasoning   string
	usage       LLMUsage
}

type ToolDefinitionInterface interface {
	Tool() openai.Tool
	// Execute jalanin tools pake args yang dikasih (format JSON map) terus balik hasilnya
	Execute(args map[string]any) (string, any, error)
}

type Tool[T any] interface {
	Run(args T) (string, any, error)
}

type ToolDefinition[T any] struct {
	ToolRunner        Tool[T]
	InputArguments    any
	Name, Description string
}

// NewToolDefinition tuh bikin tool definition baru pake generics
func NewToolDefinition[T any](toolRunner Tool[T], inputArguments any, name, description string) ToolDefinitionInterface {
	return &ToolDefinition[T]{
		ToolRunner:     toolRunner,
		InputArguments: inputArguments,
		Name:           name,
		Description:    description,
	}
}

var _ ToolDefinitionInterface = &ToolDefinition[any]{}

func (t ToolDefinition[T]) Tool() openai.Tool {
	var schema *jsonschema.Definition

	// Kalau InputArguments itu map[string]interface{}, langsung handle pake JSON schema format
	if inputMap, ok := t.InputArguments.(map[string]any); ok {
		dat, err := json.Marshal(inputMap)
		if err != nil {
			panic(err)
		}
		s := &jsonschema.Definition{}
		err = json.Unmarshal(dat, s)
		if err != nil {
			panic(err)
		}
		schema = s
	} else {
		// Kalau bukan map, coba generate schema dari struct type-nya
		var err error
		schema, err = jsonschema.GenerateSchemaForType(t.InputArguments)
		if err != nil {
			panic(fmt.Errorf("unsupported InputArguments type: %T, error: %w", t.InputArguments, err))
		}
	}

	return openai.Tool{
		Type: openai.ToolTypeFunction,
		Function: &openai.FunctionDefinition{
			Name:        t.Name,
			Description: t.Description,
			Parameters:  *schema,
		},
	}
}

// Execute tuh jalani ToolDef.Execute — map args jadi JSON, terus panggil ToolRunner.Run
func (t *ToolDefinition[T]) Execute(args map[string]any) (string, any, error) {
	if t.ToolRunner == nil {
		return "", nil, fmt.Errorf("tool %s gk punya ToolRunner", t.Name)
	}

	argsPtr := new(T)

	// Map args di-serialize jadi JSON, terus di-unmarshal ke struct typed
	argsBytes, err := json.Marshal(args)
	if err != nil {
		return "", nil, fmt.Errorf("gagal marshal tool arguments: %w", err)
	}

	err = json.Unmarshal(argsBytes, argsPtr)
	if err != nil {
		return "", nil, fmt.Errorf("gagal unmarshal tool arguments: %w", err)
	}

	// Trus panggil Run pake typed args
	return t.ToolRunner.Run(*argsPtr)
}

type Tools []ToolDefinitionInterface

// Find itu nyari tools berdasarkan nama, kalau gk ketemu balik nil
func (t Tools) Find(name string) ToolDefinitionInterface {
	for _, tool := range t {
		if tool.Tool().Function.Name == name {
			return tool
		}
	}
	return nil
}

// ToOpenAI konversi semua tools jadi format OpenAI yang bisa dipake
func (t Tools) ToOpenAI() []openai.Tool {
	openaiTools := []openai.Tool{}
	for _, tool := range t {
		openaiTools = append(openaiTools, tool.Tool())
	}
	return openaiTools
}

// Definitions nge-return cuma function definition aja (gk include type-nya)
func (t Tools) Definitions() []*openai.FunctionDefinition {
	defs := []*openai.FunctionDefinition{}
	for _, tool := range t {
		if tool.Tool().Function != nil {
			defs = append(defs, tool.Tool().Function)
		}
	}
	return defs
}

// Names nge-return semua nama tools yang ada
func (t Tools) Names() []string {
	names := make([]string, len(t))
	for i, tool := range t {
		names[i] = tool.Tool().Function.Name
	}
	return names
}

// checkForLoop itu ngeliatin apakah tools yang sama dipanggil terus-terusan pake parameter yang sama juga
func checkForLoop(pastActions []ToolStatus, currentTool *ToolChoice, loopDetectionSteps int) bool {
	if loopDetectionSteps <= 0 || currentTool == nil {
		return false
	}

	count := 0
	for _, pastAction := range pastActions {
		if pastAction.Name == currentTool.Name {
			// Bandingin arguments-nya, simple comparison doang (bisa enhanced pake deep equality nanti)
			if fmt.Sprintf("%v", pastAction.ToolArguments.Arguments) == fmt.Sprintf("%v", currentTool.Arguments) {
				count++
			}
		}
	}

	return count >= loopDetectionSteps
}

// normalizeSystemMessages itu nyatetin semua system message di awal percakapan. 
// Beberapa models (misalnya Qwen) butuh system message cuma di awal, nanti reject kalau ada tengah-tengah conversation.
func normalizeSystemMessages(messages []openai.ChatCompletionMessage) []openai.ChatCompletionMessage {
	if len(messages) == 0 {
		return messages
	}

	// Cek apakah perlu normalisasi: cari system message yang muncul setelah posisi 0
	needsNormalization := false
	for i, msg := range messages {
		if i > 0 && msg.Role == "system" {
			needsNormalization = true
			break
		}
	}
	if !needsNormalization {
		return messages
	}

	var systemParts []string
	var nonSystem []openai.ChatCompletionMessage

	for _, msg := range messages {
		if msg.Role == "system" {
			if msg.Content != "" {
				systemParts = append(systemParts, msg.Content)
			}
		} else {
			nonSystem = append(nonSystem, msg)
		}
	}

	if len(systemParts) == 0 {
		return nonSystem
	}

	result := make([]openai.ChatCompletionMessage, 0, len(nonSystem)+1)
	result = append(result, openai.ChatCompletionMessage{
		Role:    "system",
		Content: strings.Join(systemParts, "\n\n"),
	})
	result = append(result, nonSystem...)

	return result
}

// decision itu paksa LLM milih tool dengan retry logic kalau gagal
// Mirip fungsi decision di agent.go tapi udah disesuaikan buat arsitektur cogito
func decision(ctx context.Context, llm LLM, conversation []openai.ChatCompletionMessage,
	tools Tools, forceTool string, maxRetries int) (*decisionResult, error) {

	decision := openai.ChatCompletionRequest{
		Messages: normalizeSystemMessages(conversation),
		Tools:    tools.ToOpenAI(),
	}

	if forceTool != "" {
		decision.ToolChoice = openai.ToolChoice{
			Type:     openai.ToolTypeFunction,
			Function: openai.ToolFunction{Name: forceTool},
		}
	}

	xlog.Debug("[decision] tools yang tersedia buat dipilih", "tools", tools.Names())

	var lastErr error
	for attempts := 0; attempts < maxRetries; attempts++ {
		resp, usage, err := llm.CreateChatCompletion(ctx, decision)
		if err != nil {
			lastErr = err
			xlog.Warn("Gagal ambil keputusan", "attempt", attempts+1, "error", err)
			time.Sleep(time.Duration(attempts+1) * time.Second)
			continue
		}

		if len(resp.ChatCompletionResponse.Choices) != 1 {
			lastErr = fmt.Errorf("gk ada choices: %d", len(resp.ChatCompletionResponse.Choices))
			xlog.Warn("Gagal ambil keputusan", "attempt", attempts+1, "error", lastErr)
			time.Sleep(time.Duration(attempts+1) * time.Second)
			continue
		}

		msg := resp.ChatCompletionResponse.Choices[0].Message
		reasoning := resp.ReasoningContent
		//reasoning := resp.Choices[0].Reasoning
		xlog.Debug("[decision] selesai", "message", msg.Content, "reasoning", reasoning)

		if len(msg.ToolCalls) == 0 {
			// Gk ada tool call — LLM cuma balikin teks biasa
			return &decisionResult{message: msg.Content, reasoning: reasoning, usage: usage}, nil
		}

		// Proses semua tool calls yang dipilih
		toolChoices := make([]*ToolChoice, 0, len(msg.ToolCalls))
		for _, toolCall := range msg.ToolCalls {
			arguments := make(map[string]any)

			if err := json.Unmarshal([]byte(toolCall.Function.Arguments), &arguments); err != nil {
				lastErr = err
				xlog.Warn("Gagal parse arguments tool", "attempt", attempts+1, "error", err)
				time.Sleep(time.Duration(attempts+1) * time.Second)
				continue
			}

			toolChoices = append(toolChoices, &ToolChoice{
				Name:      toolCall.Function.Name,
				Arguments: arguments,
			})
		}

		xlog.Debug("[decision] tools udah dipilih", "message", msg.Content, "toolChoices", len(toolChoices))

		// Kalau semua tool call berhasil di-parse, langsung return hasilnya
		if len(toolChoices) == len(msg.ToolCalls) {
			result := &decisionResult{
				toolChoices: toolChoices,
				message:     msg.Content,
				reasoning:   reasoning,
				usage:       usage,
			}
			return result, nil
		}
	}

	return nil, fmt.Errorf("gagal ambil keputusan setelah %d percobaan: %w", maxRetries, lastErr)
}

// formatToolParameters itu nge-format parameter tools buat dipake di prompt
func formatToolParameters(params interface{}) string {
	// Convert parameter ke JSON biar gampang di-inspect
	paramsJSON, err := json.MarshalIndent(params, "", "  ")
	if err != nil {
		return fmt.Sprintf("%v", params)
	}
	return string(paramsJSON)
}

// generateToolParameters tuh ngasilin parameter spesifik buat tool tertentu + enhanced reasoning
func generateToolParameters(o *Options, llm LLM, tool ToolDefinitionInterface, conversation []openai.ChatCompletionMessage,
	reasoning string) (*ToolChoice, error) {

	toolFunc := tool.Tool().Function
	if toolFunc == nil {
		return nil, fmt.Errorf("tool gk punya function definition")
	}

	// Cek dulu apakah tools ini butuh parameters
	if toolFunc.Parameters == nil {
		// Gk perlu parameter sama sekali
		return &ToolChoice{
			Name:      toolFunc.Name,
			Arguments: make(map[string]any),
		}, nil
	}

	conv := conversation
	if o.forceReasoning && reasoning != "" {

		// Step 1: Ambil reasoning spesifik parameter dari LLM pake reasoning tool
		// Ini ngasih tau LLM buat output JSON terstruktur alih-alih teks bebas
		prompter := o.prompts.GetPrompt(prompt.PromptParameterReasoningType)

		paramPromptData := struct {
			ToolName   string
			Parameters string
		}{
			ToolName:   toolFunc.Name,
			Parameters: formatToolParameters(toolFunc.Parameters),
		}

		paramPrompt, err := prompter.Render(paramPromptData)
		if err != nil {
			return nil, err
		}

		// Pake decision + reasoning tool biar outputnya terstruktur
		paramReasoningResult, err := decision(o.context, llm,
			append(conversation, openai.ChatCompletionMessage{
				Role:    "system",
				Content: paramPrompt,
			}),
			Tools{reasoningTool()}, "reasoning", o.maxRetries)
		if err != nil {
			xlog.Warn("Gagal ambil parameter reasoning, pake reasoning aslinya doang", "error", err)
			// Kalau gagal, fallback ke pendekatan single-step biasa
			conv = append([]openai.ChatCompletionMessage{
				{
					Role: "system",
					Content: fmt.Sprintf("Tool %s harus dipake pake reasoning ini: %s\n\n"+
						"Ngasilin parameter terbaik buat tool ini. Fokus ke kualitas dan kelengkapan.",
						toolFunc.Name, reasoning),
				},
			}, conversation...)
		} else {
			// Step 2: Gabungin reasoning asli + reasoning spesifik parameter
			enhancedReasoning := reasoning
			if len(paramReasoningResult.toolChoices) > 0 {
				reasoningData, _ := json.Marshal(paramReasoningResult.toolChoices[0].Arguments)
				var paramResp ReasoningResponse
				if err := json.Unmarshal(reasoningData, &paramResp); err == nil && paramResp.Reasoning != "" {
					enhancedReasoning = fmt.Sprintf("%s\n\nAnalisis Parameter:\n%s",
						reasoning, paramResp.Reasoning)
				}
			}

			// Tambahin reasoning enhanced ke conversation
			conv = append([]openai.ChatCompletionMessage{
				{
					Role: "system",
					Content: fmt.Sprintf("Tool %s harus dipake pake reasoning ini: %s",
						toolFunc.Name, enhancedReasoning),
				},
			}, conversation...)
		}
	}

	// Pake decision buat paksa ngasilin parameter
	result, err := decision(o.context, llm, conv, Tools{tool}, toolFunc.Name, o.maxRetries)
	if err != nil {
		return nil, fmt.Errorf("gagal ngasilin parameter untuk tool %s: %w", toolFunc.Name, err)
	}

	if len(result.toolChoices) == 0 {
		return nil, fmt.Errorf("gk ada parameter yang di-generate buat tool %s", toolFunc.Name)
	}

	return result.toolChoices[0], nil
}

// pickTool itu milih tools dari daftar yang tersedia + enhanced reasoning
func pickTool(ctx context.Context, llm LLM, fragment Fragment, tools Tools, opts ...Option) (*decisionResult, error) {
	o := defaultOptions()
	o.Apply(opts...)

	messages := fragment.Messages
	// Step 2: Bikin list nama tools buat intention tool
	toolNames := []string{}
	for _, tool := range tools {
		toolNames = append(toolNames, tool.Tool().Function.Name)

	}
	xlog.Debug("[pickTool] Mulai milih tools",
		"tools", toolNames,
		"forceReasoning", o.forceReasoning, "parallelToolExecution", o.parallelToolExecution)

	// Kalau gk force reasoning, coba langsung milih tools aja
	if !o.forceReasoning {
		xlog.Debug("[pickTool] Pake direct tool selection")
		result, err := decision(ctx, llm, messages, tools, "", o.maxRetries)
		if err != nil {
			return nil, fmt.Errorf("gagal milih tools: %w", err)
		}

		xlog.Debug("[pickTool] Tools udah dipilih", "count", len(result.toolChoices))
		return result, nil
	}

	// Pakai pendekatan force reasoning
	xlog.Debug("[pickTool] Pake pendekatan forced reasoning + intention tool", "forceReasoningTool", o.forceReasoningTool)

	var reasoning string

	// Step 1: Biarin LLM mikirin dulu tools apa yang cocok buat dipake
	// Cuma pake reasoning tool kalau forceReasoningTool diaktifkan

	// Pake decision + reasoning tool biar outputnya terstruktur
	// Ini ngefaggin LLM dari pada gak sengaja output JSON tool call sebagai teks biasa
	reasoningPrompt := "Cek situasi sekarang dan tools yang ada. " +
		"Jelasin reasoning detail soal tools mana yang paling cocok dan kenapa. " +
		"Pertimbangkan requirements task plus kemampuan tools.\n\n" +
		"Available tools:\n"

	for _, tool := range tools {
		toolFunc := tool.Tool().Function
		if toolFunc != nil {
			reasoningPrompt += fmt.Sprintf("- %s: %s\n", toolFunc.Name, toolFunc.Description)
		}
	}

	reasoningResult, err := decision(ctx, llm,
		append(messages, openai.ChatCompletionMessage{
			Role:    "user",
			Content: reasoningPrompt,
		}),
		Tools{reasoningTool()}, "reasoning", o.maxRetries)
	if err != nil {
		return nil, fmt.Errorf("gagal ambil reasoning: %w", err)
	}

	// Ambil reasoning dari response tool call
	if len(reasoningResult.toolChoices) > 0 {
		reasoningData, _ := json.Marshal(reasoningResult.toolChoices[0].Arguments)
		var reasoningResponse ReasoningResponse
		if err := json.Unmarshal(reasoningData, &reasoningResponse); err != nil {
			return nil, fmt.Errorf("gagal parse response reasoning: %w", err)
		}
		reasoning = reasoningResponse.Reasoning
	}

	xlog.Debug("[pickTool]udah dapet reasoning", "reasoning", reasoning)

	// Step 2: Bikin list nama tools buat intention tool
	toolNames = []string{}
	for _, tool := range tools {
		if tool.Tool().Function != nil {
			toolNames = append(toolNames, tool.Tool().Function.Name)
		}
	}

	// Step 3: Paksa LLM milih tools pake intention tool yang cocok
	xlog.Debug(
		"[pickTool] Nge-paksa tool pick lewat intention tool",
		"available_tools", toolNames,
		"parallel", o.parallelToolExecution,
	)

	sinkStateName := ""
	if o.sinkState {
		sinkStateName = o.sinkStateTool.Tool().Function.Name
	}

	var intentionTools Tools
	intentionToolName := ""
	if o.parallelToolExecution {
		if o.sinkState {
			intentionToolName = "pick_tools"
		}
		intentionTools = Tools{intentionToolMultiple(toolNames, sinkStateName)}
	} else {
		if o.sinkState {
			intentionToolName = "pick_tool"
		}
		intentionTools = Tools{intentionToolSingle(toolNames, sinkStateName)}
	}

	// Messages yang bakal dipake buat intention
	intentionMessages := messages

	// Kalau ada reasoning, tambahin ke intentionMessages
	if reasoning != "" {
		intentionMessages = append(intentionMessages, openai.ChatCompletionMessage{
			Role:    "assistant",
			Content: reasoning,
		})
	}

	intentionResult, err := decision(ctx, llm,
		intentionMessages,
		intentionTools, intentionToolName, o.maxRetries)
	if err != nil {
		return nil, fmt.Errorf("gagal milih tool via intention: %w", err)
	}

	if len(intentionResult.toolChoices) == 0 {
		xlog.Debug("[pickTool] Gk ada tool yang dipilih dari intention")
		return &decisionResult{message: intentionResult.message, reasoning: reasoning}, nil
	}

	// Kalau reasoning masih kosong, pake reasoning dari intention
	if reasoning == "" {
		reasoning = intentionResult.reasoning
	}

	// Step 4: Ekstrak nama tool yang dipilih (bisa lebih dari satu)
	var toolChoices []*ToolChoice
	var hasSinkState bool

	if o.parallelToolExecution {
		// Milih lebih dari satu tools sekaligus
		var intentionResponse IntentionResponseMultiple
		intentionData, _ := json.Marshal(intentionResult.toolChoices[0].Arguments)
		if err := json.Unmarshal(intentionData, &intentionResponse); err != nil {
			return nil, fmt.Errorf("gagal unmarshal intention response: %w", err)
		}

		intentionReasoning := reasoning
		if intentionReasoning == "" {
			intentionReasoning = intentionResponse.Reasoning
		}

		for _, toolName := range intentionResponse.Tools {
			// Cek sink state — kalau ada, skip aja soalnya nanti diproses terpisah
			if o.sinkState && toolName == o.sinkStateTool.Tool().Function.Name {
				hasSinkState = true
				xlog.Debug("[pickTool] Sink state ketahuan di multiple selection", "hasSinkState", hasSinkState)
				continue
			}

			chosenTool := tools.Find(toolName)
			if chosenTool == nil {
				xlog.Debug("[pickTool] Tool yang dipilih gk ditemukan", "tool", toolName)
				continue
			}

			toolChoices = append(toolChoices, &ToolChoice{
				Name:      toolName,
				Arguments: make(map[string]any),
				Reasoning: intentionReasoning,
			})
		}
	} else {
		// Milih satu tool doang — dibungkusin array aja
		var intentionResponse IntentionResponseSingle
		intentionData, _ := json.Marshal(intentionResult.toolChoices[0].Arguments)
		if err := json.Unmarshal(intentionData, &intentionResponse); err != nil {
			return nil, fmt.Errorf("gagal unmarshal intention response: %w", err)
		}

		intentionReasoning := reasoning
		if intentionReasoning == "" {
			intentionReasoning = intentionResponse.Reasoning
		}

		if intentionResponse.Tool == "" {
			xlog.Debug("[pickTool] Gk ada tool yang dipilih")
			return nil, fmt.Errorf("gk ada tool yang dipilih")
		}

		chosenTool := tools.Find(intentionResponse.Tool)
		if chosenTool == nil {
			xlog.Debug("[pickTool] Tool yang dipilih gk ditemukan", "tool", intentionResponse.Tool)
			return nil, fmt.Errorf("tool yang dipilih gk ditemukan")
		}

		toolChoices = append(toolChoices, &ToolChoice{
			Name:      intentionResponse.Tool,
			Arguments: make(map[string]any),
			Reasoning: intentionReasoning,
		})
	}

	xlog.Debug("[pickTool] Tools selected via intention", "count", len(toolChoices), "hasSinkState", hasSinkState)
	if hasSinkState {
		xlog.Debug("[pickTool] Sink state found, returning tools to execute first", "tool_count", len(toolChoices))
	}

	// Balikin tool choices tanpa parameter — nanti di-generate terpisah
	return &decisionResult{toolChoices: toolChoices, reasoning: reasoning, usage: intentionResult.usage}, nil
}

// decideToPlan itu ngecek apakah perlu planning atau nggak
func decideToPlan(llm LLM, f Fragment, tools Tools, opts ...Option) (bool, error) {
	o := defaultOptions()
	o.Apply(opts...)

	prompter := o.prompts.GetPrompt(prompt.PromptPlanDecisionType)

	additionalContext := ""
	if f.ParentFragment != nil {
		if o.deepContext {
			additionalContext = f.ParentFragment.AllFragmentsStrings()
		} else {
			additionalContext = f.ParentFragment.String()
		}
	}

	xlog.Debug("definitions", "tools", tools.Definitions())
	prompt, err := prompter.Render(
		struct {
			Context           string
			Tools             []*openai.FunctionDefinition
			AdditionalContext string
		}{
			Context:           f.String(),
			Tools:             tools.Definitions(),
			AdditionalContext: additionalContext,
		},
	)
	if err != nil {
		return false, fmt.Errorf("gagal render content improver prompt: %w", err)
	}

	planDecision, err := llm.Ask(o.context, NewEmptyFragment().AddMessage("user", prompt))
	if err != nil {
		return false, fmt.Errorf("gagal nanya LLM soal plan decision: %w", err)
	}

	boolean, err := ExtractBoolean(llm, planDecision, opts...)
	if err != nil {
		return false, fmt.Errorf("gagal extract boolean: %w", err)
	}

	return boolean.Boolean, nil
}

// doPlan tuh jalanin planning kalau memang perlu
func doPlan(llm LLM, f Fragment, tools Tools, opts ...Option) (Fragment, bool, error) {
	planDecision, err := decideToPlan(llm, f, tools, opts...)
	if err != nil {
		return f, false, fmt.Errorf("gagal nentuin apakah planning perlu: %w", err)
	}
	if planDecision {
		xlog.Debug("Planning emang butuh")
		goal, err := ExtractGoal(llm, f, opts...)
		if err != nil {
			return f, false, fmt.Errorf("gagal extract goal: %w", err)
		}
		xlog.Debug("Goal udah di-extract dari Plan", "goal", goal.Goal)
		plan, err := ExtractPlan(llm, f, goal, opts...)
		if err != nil {
			return f, false, fmt.Errorf("gagal extract plan: %w", err)
		}
		xlog.Debug("Subtasks plan udah di-extract", "goal", goal.Goal, "subtasks", plan.Subtasks)
		xlog.Debug("Deskripsi plan", "description", plan.Description)

		// opts tanpa autoplan disabled
		f, err = ExecutePlan(llm, f, plan, goal, append(opts, func(o *Options) { o.autoPlan = false })...)
		if err != nil {
			return f, false, fmt.Errorf("gagal execute plan: %w", err)
		}
		return f, true, nil
	}
	return f, false, nil
}

func toolSelection(llm LLM, f Fragment, tools Tools, guidelines Guidelines, toolPrompts []openai.ChatCompletionMessage, opts ...Option) (Fragment, []*ToolChoice, bool, string, error) {
	o := defaultOptions()
	o.Apply(opts...)

	xlog.Debug("[toolSelection] Mulai milih tools", "tools_count", len(tools), "forceReasoning", o.forceReasoning)

	// Build conversation buat tool selection
	messages := slices.Clone(f.Messages)

	// Tambahin guidelines ke conversation kalau ada
	if len(guidelines) > 0 {
		guidelinesPrompt := "Guidelines yang harus dipertimbangkan waktu milih tools:\n"
		for i, guideline := range guidelines {
			guidelinesPrompt += fmt.Sprintf("%d. If %s then %s", i+1, guideline.Condition, guideline.Action)
			if len(guideline.Tools) > 0 {
				toolsJSON, _ := json.Marshal(guideline.Tools)
				guidelinesPrompt += fmt.Sprintf(" (Suggested Tools: %s)", string(toolsJSON))
			}
			guidelinesPrompt += "\n"
		}
		// Prepend guidelines jadi system message
		messages = append([]openai.ChatCompletionMessage{
			{
				Role:    "system",
				Content: guidelinesPrompt,
			},
		}, messages...)
	}

	// Tambahin additional prompts kalau ada
	if len(toolPrompts) > 0 {
		// Prepend additional prompts ke conversation
		messages = append(toolPrompts, messages...)
	}

	if o.messagesManipulator != nil {
		messages = o.messagesManipulator(messages)
	}

	if o.sinkState {
		xlog.Debug("[toolSelection] Sink state on, ditambahin ke available tools", "sink", o.sinkStateTool.Tool().Function.Name)
		tools = append(tools, o.sinkStateTool)
		for _, t := range tools {
			xlog.Debug("[toolSelection] tool=", "tool", t.Tool().Function.Name)

		}

	}

	// Pake fungsi enhanced pickTool
	results, err := pickTool(o.context, llm, Fragment{Messages: messages}, tools, opts...)
	if err != nil {
		return f, nil, false, "", fmt.Errorf("gagal milih tool: %w", err)
	}

	selectedTools, reasoning := results.toolChoices, results.reasoning

	if len(selectedTools) == 0 {
		f.Status.LastUsage = results.usage

		// Gk ada tool yang dipilih, reasoning isinya response-nya
		xlog.Debug("[toolSelection] Gk ada tool yang dipilih", "reasoning", reasoning)
		o.statusCallback(reasoning)
		o.reasoningCallback(reasoning)
		return f, nil, true, results.message, nil
	}

	if reasoning != "" {
		o.reasoningCallback(reasoning)
	}

	for _, t := range selectedTools {
		xlog.Debug("[toolSelection] Tool udah dipilih", "name", t.Name)
	}

	xlog.Debug("[toolSelection] Tools dipilih", "count", len(selectedTools), "reasoning", reasoning)
	o.statusCallback(fmt.Sprintf("%d tool(s) yang dipilih", len(selectedTools)))

	// Track reasoning di fragment
	if reasoning != "" {
		f.Status.ReasoningLog = append(f.Status.ReasoningLog, reasoning)
	}

	// Process tiap tool yang dipilih
	var toolCalls []openai.ToolCall
	for _, selectedTool := range selectedTools {

		// Cek apakah perlu generate atau refine parameter
		selectedToolObj := tools.Find(selectedTool.Name)
		if selectedToolObj == nil {
			return f, nil, false, "", fmt.Errorf("tool %s yang dipilih gk ditemukan di available tools", selectedTool.Name)
		}

		// Kalau force reasoning aktif dan parameter-nya belum lengkap, regenerate lagi
		toolFunc := selectedToolObj.Tool().Function
		if o.forceReasoning && toolFunc != nil && toolFunc.Parameters != nil {
			xlog.Debug("[toolSelection] Regenerate parameter + reasoning", "tool", selectedTool.Name)

			enhancedChoice, err := generateToolParameters(o, llm, selectedToolObj, messages, reasoning)
			if err != nil {
				xlog.Warn("[toolSelection] Gagal regenerate parameter, pake yang lama doang", "error", err, "tool", selectedTool.Name)
			} else {
				selectedTool.Name = enhancedChoice.Name
				selectedTool.Arguments = enhancedChoice.Arguments
				selectedTool.Reasoning = reasoning
			}
		}

		// Generate ID buat tool call sebelum bikin message
		toolCallID := uuid.New().String()
		selectedTool.ID = toolCallID

		toolCalls = append(toolCalls, openai.ToolCall{
			ID:   toolCallID,
			Type: openai.ToolTypeFunction,
			Function: openai.FunctionCall{
				Name:      selectedTool.Name,
				Arguments: string(mustMarshal(selectedTool.Arguments)),
			},
		})
	}

	// Bikin fragment yang isinya semua tool selection buat tracking
	resultFragment := NewEmptyFragment()
	resultFragment.Messages = append(resultFragment.Messages, openai.ChatCompletionMessage{
		Role:      AssistantMessageRole.String(),
		ToolCalls: toolCalls,
	})
	resultFragment.Status.LastUsage = results.usage
	return resultFragment, selectedTools, false, "", nil
}

// mustMarshal tuh helper buat marshal ke JSON atau return kosong kalau error
func mustMarshal(v interface{}) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte("{}")
	}
	return b
}

func (s *SessionState) Resume(llm LLM, opts ...Option) (Fragment, error) {
	return ExecuteTools(llm, s.Fragment, append(opts, WithStartWithAction(s.ToolChoice))...)
}

// ExecuteTools ngejalanin fragment lewat LLM, terus execute Tools. Balikin fragment baru yang isinya hasil tool di akhir
// Hasilnya pasti bisa dipake lagi dengan llm.Ask() buat jelasin hasilnya ke user.
func ExecuteTools(llm LLM, f Fragment, opts ...Option) (Fragment, error) {
	o := defaultOptions()
	o.Apply(opts...)

	if !o.sinkState && o.forceReasoning {
		return f, fmt.Errorf("force reasoning is enabled but sink state is not enabled")
	}

	// perlu planning?
	if o.autoPlan {
		xlog.Debug("Cek apakah planning butuh")
		tools, _, _, err := usableTools(llm, f, opts...)
		if err != nil {
			return f, fmt.Errorf("gagal ambil guidelines yang relevan: %w", err)
		}
		var executedPlan bool
		// Nentuin apakah planning butuh dan jalanin
		f, executedPlan, err = doPlan(llm, f, tools, opts...)
		if err != nil {
			return f, fmt.Errorf("gagal execute planning: %w", err)
		}
		if executedPlan {
			xlog.Debug("Plan udah dieksekusi")
		} else {
			xlog.Debug("Planning gk butuh")
		}
		if len(f.Status.ToolsCalled) == 0 {
			xlog.Debug("Gk ada tool yang dipanggil lewat planning, lanjut ke tool selection")
		} else {
			return f, nil
		}
	}

	totalIterations := 0 // Track total iterations to prevent infinite loops
	if o.maxIterations <= 0 {
		o.maxIterations = 1
	}

	// startingActions nge-store tools buat mulai
	var startingActions []*ToolChoice

	if len(o.startWithAction) > 0 {
		startingActions = o.startWithAction
		o.startWithAction = []*ToolChoice{}
	}
	var hasSinkState bool

TOOL_LOOP:
	for {
		// Cek context cancellation dan handle message injection lewat select
		select {
		case <-o.context.Done():
			xlog.Warn("ExecuteTools context cancelled")
			return f, o.context.Err()
		case msg, ok := <-o.messageInjectionChan:
			if !ok {
				// Channel udah ditutup, lanjutin loop biasa
				xlog.Debug("Message injection channel ditutup")
			} else {
				// Inject message di posisi sekarang
				position := len(f.Messages)
				f = f.AddMessage(MessageRole(msg.Role), msg.Content)
				xlog.Debug("Injected message at position", "position", position, "role", msg.Role)

				// Kirim result feedback
				if o.messageInjectionResultChan != nil {
					select {
					case o.messageInjectionResultChan <- MessageInjectionResult{Count: 1, Position: position}:
					default:
						// Non-blocking send, drop aja kalau channel penuh
						xlog.Debug("Gk bisa kirim injection result feedback (channel full atau nil)")
					}
				}

				// Track message yang di-inject
				f.Status.InjectedMessages = append(f.Status.InjectedMessages, InjectedMessage{
					Message:   msg,
					Iteration: totalIterations,
				})

				// Gk proses loop body, loop lagi buat handle next injection atau lanjut
				continue
			}
		default:
		}

		// Cek total iterations biar nggak infinite loop
		// Ini batas absolut di semua tool executions termasuk re-evaluations
		if totalIterations >= o.maxIterations {
			xlog.Warn("Max total iterations reached, stopping execution",
				"totalIterations", totalIterations, "maxIterations", o.maxIterations)
			if o.statusCallback != nil {
				o.statusCallback("Max total iterations reached, stopping execution")
			}

			// Compact sebelum final Ask kalau threshold udah dilewatin (kita gk bakal dapet compaction check di iteration berikutnya)
			if o.compactionThreshold > 0 {
				var compacted bool
				var compactErr error
				f, compacted, compactErr = checkAndCompact(o.context, llm, f, o.compactionThreshold, o.compactionKeepMessages, o.prompts)
				if compactErr != nil {
					return f, fmt.Errorf("failed to compact: %w", compactErr)
				}
				if compacted {
					xlog.Debug("Fragment udah di-compact sebelum final response")
				}
			}

			status := f.Status
			parentBeforeAsk := f.ParentFragment
			f, err := llm.Ask(o.context, f)
			if err != nil {
				return f, fmt.Errorf("gagal nanya LLM: %w", err)
			}
			f.Status.ToolResults = status.ToolResults
			f.Status.ToolsCalled = status.ToolsCalled
			f.Status.LastUsage = status.LastUsage
			f.Status.Iterations = status.Iterations
			f.Status.ReasoningLog = status.ReasoningLog
			f.Status.TODOs = status.TODOs
			f.Status.TODOIteration = status.TODOIteration
			f.Status.TODOPhase = status.TODOPhase
			// Preserve original parent (LLM.Ask sering set response.ParentFragment ke request fragment)
			if parentBeforeAsk != nil {
				f.ParentFragment = parentBeforeAsk
			}

			return f, nil
		}

		totalIterations++

		// Cek dan compact kalau token threshold udah dilewatin (sebelum jalanin next tool loop iteration)
		if o.compactionThreshold > 0 {
			compactedF, compacted, compactErr := checkAndCompact(o.context, llm, f, o.compactionThreshold, o.compactionKeepMessages, o.prompts)
			if compactErr != nil {
				return f, fmt.Errorf("failed to compact: %w", compactErr)
			}
			if compacted {
				f = compactedF
				xlog.Debug("Fragment compacted successfully before next tool loop iteration")
			}
		}

		// ambil guidelines dan tools buat fragment sekarang
		tools, guidelines, toolPrompts, err := usableTools(llm, f, opts...)
		if err != nil {
			return f, fmt.Errorf("failed to get relevant guidelines: %w", err)
		}

		var selectedToolFragment Fragment
		var selectedToolResults []*ToolChoice
		var noTool bool
		var reasoning string

		// Kalau ToolReEvaluator udah set next action, pake langsung aja
		if len(startingActions) > 0 {
			xlog.Debug("Start dari actions", "count", len(startingActions))
			for _, t := range startingActions {
				selectedToolResults = append(selectedToolResults, t)
				// Generate ID before creating the message
				t.ID = uuid.New().String()
			}
			startingActions = []*ToolChoice{} // Clear it so we don't reuse it

			// Bikin fragment yang isinya tool selection
			selectedToolFragment = NewEmptyFragment()

			msg := openai.ChatCompletionMessage{
				Role: AssistantMessageRole.String(),
			}

			for _, t := range selectedToolResults {
				msg.ToolCalls = append(msg.ToolCalls, openai.ToolCall{
					ID:   t.ID,
					Type: openai.ToolTypeFunction,
					Function: openai.FunctionCall{
						Name:      t.Name,
						Arguments: string(mustMarshal(t.Arguments)),
					},
				})
			}
			selectedToolFragment.Messages = append(selectedToolFragment.Messages, msg)
		} else {

			// cek apakah perlu planning?
			if o.autoPlan && o.planReEvaluator {
				xlog.Debug("Cek apakah planning butuh")
				// Nentuin apakah planning butuh
				var executedPlan bool
				f, executedPlan, err = doPlan(llm, f, tools, opts...)
				if err != nil {
					return f, fmt.Errorf("gagal execute planning: %w", err)
				}
				if executedPlan {
					xlog.Debug("Plan udah dieksekusi")
					continue
				} else {
					xlog.Debug("Planning gk butuh")
				}
			}

			// Flow tool selection biasa
			var reasoning string
			selectedToolFragment, selectedToolResults, noTool, reasoning, err = toolSelection(llm, f, tools, guidelines, toolPrompts, opts...)
			if noTool {
				if o.statusCallback != nil {
					o.statusCallback("No tool was selected")
				}
				return f.AddMessage(AssistantMessageRole, reasoning), nil
			}
			if err != nil {
				return f, fmt.Errorf("gagal milih tool: %w", err)
			}
		}

		if len(selectedToolResults) == 0 {
			xlog.Debug("Gk ada tool yang dipilih sama LLM")
			if o.statusCallback != nil {
				o.statusCallback("No tool was selected by the LLM")
			}

			if reasoning != "" {
				f = f.AddMessage(AssistantMessageRole, reasoning)
			}
			return f, nil
		}

		o.statusCallback(selectedToolFragment.LastMessage().Content)

		// Pastiin ToolCall punya ID buat tiap tool
		// Ambil IDs dari ToolCalls kalau ada, kalau gk generate aja
		if len(selectedToolFragment.Messages) > 0 {
			lastMsg := selectedToolFragment.Messages[len(selectedToolFragment.Messages)-1]
			if len(lastMsg.ToolCalls) > 0 {
				for i, toolCall := range lastMsg.ToolCalls {
					if i < len(selectedToolResults) {
						if toolCall.ID == "" {
							selectedToolResults[i].ID = uuid.New().String()
							lastMsg.ToolCalls[i].ID = selectedToolResults[i].ID
						} else {
							selectedToolResults[i].ID = toolCall.ID
						}
					}
				}
				selectedToolFragment.Messages[len(selectedToolFragment.Messages)-1] = lastMsg
			}
		}

		// Generate ID buat tools yang masih gk punya
		for _, toolResult := range selectedToolResults {
			if toolResult.ID == "" {
				toolResult.ID = uuid.New().String()
			}
		}

		xlog.Debug("Picked tools with args", "count", len(selectedToolResults))

		// Cek sink state dan pisahin tools
		var toolsToExecute []*ToolChoice
		sinkStateName := ""
		if o.sinkState {
			sinkStateName = o.sinkStateTool.Tool().Function.Name
		}

		for _, toolResult := range selectedToolResults {
			if o.sinkState && toolResult.Name == sinkStateName {
				hasSinkState = true
				xlog.Debug("Sink state detected, will stop after executing other tools", "tool", toolResult.Name)
			} else {
				toolsToExecute = append(toolsToExecute, toolResult)
			}
		}

		// Cek loop detection di semua tools
		for _, toolResult := range toolsToExecute {
			if checkForLoop(f.Status.PastActions, toolResult, o.loopDetectionSteps) {
				xlog.Warn("Loop detected, stopping execution", "tool", toolResult.Name)
				return f, ErrLoopDetected
			}
		}

		// Kalau gk ada tools yang dieksekusi dan sink state ketemu, stop di sini aja
		if len(toolsToExecute) == 0 && hasSinkState {
			xlog.Debug("Cuma sink state yang dipilih, stopping execution")
			break
		}

		// Process tool call callbacks buat tiap tool
		var finalToolsToExecute []*ToolChoice
		var toolsToSkip []*ToolChoice

	reprocessCallbacks:
		if o.toolCallCallback != nil {
			for _, toolResult := range toolsToExecute {
				sessionState := &SessionState{
					ToolChoice: toolResult,
					Fragment:   f,
				}

				decision := o.toolCallCallback(toolResult, sessionState)
				if !decision.Approved {
					return f, ErrToolCallCallbackInterrupted
				}

				if decision.Skip {
					xlog.Debug("Skip tool call sesuai request dari callback", "tool", toolResult.Name)
					toolsToSkip = append(toolsToSkip, toolResult)
					continue
				}

				if decision.Modified != nil {
					xlog.Debug("Pake tool choice yang udah dimodifikasi langsung", "tool", decision.Modified.Name)
					finalToolsToExecute = append(finalToolsToExecute, decision.Modified)
				} else if decision.Adjustment != "" {
					// Buat adjustment pake multiple tools, jalanin ulang toolSelection + adjustment prompt
					// Ini simplified approach — nanti bisa adjust individual tools juga
					xlog.Debug("Nge-adjust tool selection", "adjustment", decision.Adjustment)

					adjustmentPrompt := fmt.Sprintf(
						`User udah review tool calls yang diusulin dan kasih feedback.

TOOL CALL YANG DIUSULIN:
- Tool: %s
- Arguments: %s
- Reasoning: %s

FEEDBACK DARI USER:
%s

INSTRUCTIONS:
1. Baca baik-baik feedback dari user
2. Kalau feedbackny usulin argument lain, revise argument-nya
3. Kalau feedbackny usulin tool beda, milih tool itu
4. Kalau feedbackny kurang jelas, interpretasi sendiri aja yang terbaik
5. Pastiin revised tool call-nya nge-address concerns dari user

Tolong kasih revised tool call based on feedback ini.`,
						toolResult.Name,
						string(mustMarshal(toolResult.Arguments)),
						toolResult.Reasoning,
						decision.Adjustment,
					)

					adjustedFragment, adjustedTools, noTool, _, err := toolSelection(llm, f, tools, guidelines, append(toolPrompts, openai.ChatCompletionMessage{
						Role:    "system",
						Content: adjustmentPrompt,
					}), opts...)
					if noTool {
						xlog.Debug("Gk ada tool yang dipilih setelah adjustment, stop")
						hasSinkState = true
						break TOOL_LOOP
					}
					if err != nil {
						return f, fmt.Errorf("gagal adjust tool selection: %w", err)
					}
					if o.sinkState {
						for _, t := range adjustedTools {
							if t.Name == o.sinkStateTool.Tool().Function.Name {
								xlog.Debug("Gk ada tool yang dipilih setelah adjustment, stop")
								hasSinkState = true
								break TOOL_LOOP
							}
						}
					}
					// Process tools yang udah di-adjust lewat callbacks lagi
					// Replace toolsToExecute dengan adjusted tools dan re-process callbacks
					toolsToExecute = adjustedTools
					// Update fragment pake adjusted tool selection
					selectedToolFragment = adjustedFragment
					selectedToolResults = adjustedTools
					// Reset finalToolsToExecute to reprocess all tools
					finalToolsToExecute = []*ToolChoice{}
					// Re-process callbacks buat adjusted tools
					goto reprocessCallbacks
				} else {
					finalToolsToExecute = append(finalToolsToExecute, toolResult)
				}
			}
		} else {
			finalToolsToExecute = toolsToExecute
		}

		// Tambahin tools yang di-skip ke fragment
		for _, skippedTool := range toolsToSkip {
			f = f.AddToolMessage("Tool call skipped by user", skippedTool.ID)
		}

		// Update fragment pake message (ID udah di-set di ToolCall)
		f = f.AddLastMessage(selectedToolFragment)
		f.Status.LastUsage = selectedToolFragment.Status.LastUsage

		// Cek context sebelum execute tools
		select {
		case <-o.context.Done():
			xlog.Warn("ExecuteTools context cancelled before tool execution")
			return f, o.context.Err()
		default:
		}

		// Eksekusi tools (parallel atau sequential)
		type toolExecutionResult struct {
			toolChoice *ToolChoice
			result     string
			status     ToolStatus
			err        error
		}

		var executionResults []toolExecutionResult

		if o.parallelToolExecution && len(finalToolsToExecute) > 1 {
			// Eksekusi paralel
			xlog.Debug("Nge-execute tools secara paralel", "count", len(finalToolsToExecute))
			resultChan := make(chan toolExecutionResult, len(finalToolsToExecute))

			for _, toolChoice := range finalToolsToExecute {
				go func(tc *ToolChoice) {
					toolResult := tools.Find(tc.Name)
					if toolResult == nil {
						resultChan <- toolExecutionResult{
							toolChoice: tc,
							result:     fmt.Sprintf("Error: tool %s not found", tc.Name),
							err:        fmt.Errorf("tool %s not found", tc.Name),
						}
						return
					}

					attempts := 1
					var result string
					var execErr error
				RETRY:
					for range o.maxAttempts {
						result, _, execErr = toolResult.Execute(tc.Arguments)
						if execErr != nil {
							if attempts >= o.maxAttempts {
								result = fmt.Sprintf("Error running tool: %v", execErr)
								xlog.Warn("Tool execution failed after all attempts", "tool", tc.Name, "error", execErr)
								break RETRY
							}
							xlog.Warn("Tool execution failed, retrying", "tool", tc.Name, "attempt", attempts, "error", execErr)
							attempts++
						} else {
							break RETRY
						}
					}

					resultChan <- toolExecutionResult{
						toolChoice: tc,
						result:     result,
						status: ToolStatus{
							Result:        result,
							Executed:      true,
							ToolArguments: *tc,
							Name:          tc.Name,
						},
						err: execErr,
					}
				}(toolChoice)
			}

			// Nge-collect semua results
			for i := 0; i < len(finalToolsToExecute); i++ {
				executionResults = append(executionResults, <-resultChan)
			}
		} else {
			// Eksekusi sequential
			for _, toolChoice := range finalToolsToExecute {
				toolResult := tools.Find(toolChoice.Name)
				if toolResult == nil {
					return f, fmt.Errorf("tool %s not found", toolChoice.Name)
				}

				attempts := 1
				var result string
				var resultData any
			RETRY:
				for range o.maxAttempts {
					result, resultData, err = toolResult.Execute(toolChoice.Arguments)
					if err != nil {
						if attempts >= o.maxAttempts {
							result = fmt.Sprintf("Error running tool: %v", err)
							xlog.Warn("Tool execution failed after all attempts", "tool", toolChoice.Name, "error", err)
							break RETRY
						}
						xlog.Warn("Tool execution failed, retrying", "tool", toolChoice.Name, "attempt", attempts, "error", err)
						attempts++
					} else {
						break RETRY
					}
				}

				executionResults = append(executionResults, toolExecutionResult{
					toolChoice: toolChoice,
					result:     result,
					status: ToolStatus{
						Result:        result,
						ResultData:    resultData,
						Executed:      true,
						ToolArguments: *toolChoice,
						Name:          toolChoice.Name,
					},
					err: err,
				})
			}
		}

		// Process semua execution results
		for _, execResult := range executionResults {
			o.statusCallback(execResult.result)

			// Tambahin tool result ke fragment pake tool_call_id-nya
			f = f.AddToolMessage(execResult.result, execResult.toolChoice.ID)
			xlog.Debug("Tool result", "tool", execResult.toolChoice.Name, "result", execResult.result)

			toolResult := tools.Find(execResult.toolChoice.Name)
			if toolResult != nil {
				f.Status.ToolsCalled = append(f.Status.ToolsCalled, toolResult)
			}
			f.Status.ToolResults = append(f.Status.ToolResults, execResult.status)
			f.Status.PastActions = append(f.Status.PastActions, execResult.status) // Track for loop detection

			if o.toolCallResultCallback != nil {
				o.toolCallResultCallback(execResult.status)
			}
		}

		f.Status.Iterations = f.Status.Iterations + 1

		xlog.Debug("Tools called", "tools", f.Status.ToolsCalled.Names())

	}

	// Kalau sink state ketemu, stop execution setelah semua tools diproses
	if hasSinkState {
		xlog.Debug("Sink state udah ditemukan, stopping execution setelah process tools")
		status := f.Status
		var err error
		f, err = llm.Ask(o.context, f)
		if err != nil {
			return f, fmt.Errorf("failed to ask LLM: %w", err)
		}

		f.Status.ToolResults = status.ToolResults
		f.Status.ToolsCalled = status.ToolsCalled
		f.Status.LastUsage = status.LastUsage
		f.Status.Iterations = status.Iterations
		f.Status.ReasoningLog = status.ReasoningLog
		f.Status.TODOs = status.TODOs
		f.Status.TODOIteration = status.TODOIteration
		f.Status.TODOPhase = status.TODOPhase
	}

	if len(f.Status.ToolsCalled) == 0 {
		return f, ErrNoToolSelected
	}

	// Defensively, kalau kita udah sampai sini dan message terakhir bukan dari LLM
	// Kita panggil langsung aja
	// if f.LastMessage().Role == "tool" {
	// 	var err error
	// 	status := f.Status
	// 	f, err = llm.Ask(o.context, f)
	// 	if err != nil {
	// 		return f, fmt.Errorf("failed to ask LLM: %w", err)
	// 	}

	// 	f.Status = status
	// }

	return f, nil
}

// compactFragment itu compact conversation dengan generate summary dari history
// plus keep message yang paling baru aja.
// Balikin fragment baru yang isinya summary di awal dan recent messages di akhir.
func compactFragment(ctx context.Context, llm LLM, f Fragment, keepMessages int, prompts prompt.PromptMap) (Fragment, error) {
	xlog.Debug("[compactFragment] Mulai compact conversation", "currentMessages", len(f.Messages), "keepMessages", keepMessages)

	// Ambil conversation context (semua kecuali message yang paling baru)
	var contextMessages []openai.ChatCompletionMessage
	var toolResults []string

	if len(f.Messages) > keepMessages {
		contextMessages = f.Messages[:len(f.Messages)-keepMessages]
	} else {
		contextMessages = f.Messages
	}

	// Extract tool results dari context
	for _, msg := range contextMessages {
		if msg.Role == "tool" {
			toolResults = append(toolResults, msg.Content)
		}
	}

	// Build konteks string
	contextStr := ""
	for _, msg := range contextMessages {
		if msg.Role == "system" {
			continue // Skip system messages in summary
		}
		contextStr += fmt.Sprintf("%s: %s\n", msg.Role, msg.Content)
	}

	// Build string buat tool results
	toolResultsStr := ""
	for i, result := range toolResults {
		toolResultsStr += fmt.Sprintf("Hasil tool %d: %s\n", i+1, result)
	}

	// Render prompt buat compaction
	prompter := prompts.GetPrompt(prompt.PromptConversationCompactionType)
	compactionData := struct {
		Context     string
		ToolResults string
	}{
		Context:     contextStr,
		ToolResults: toolResultsStr,
	}

	compactionPrompt, err := prompter.Render(compactionData)
	if err != nil {
		return f, fmt.Errorf("gagal render compaction prompt: %w", err)
	}

	// Nanya LLM buat generate summary
	summaryFragment := NewEmptyFragment().AddMessage("user", compactionPrompt)
	summaryFragment, err = llm.Ask(ctx, summaryFragment)
	if err != nil {
		return f, fmt.Errorf("gagal generate compaction summary: %w", err)
	}

	// Ambil summary dari response LLM
	var summary string
	if len(summaryFragment.Messages) > 0 {
		summary = summaryFragment.Messages[len(summaryFragment.Messages)-1].Content
	}

	xlog.Debug("[compactFragment] Generated summary", "summaryLength", len(summary))

	// Build fragment baru pake summary + recent messages
	newFragment := NewEmptyFragment()

	// Tambahin system message yang nge-indicate compaction
	newFragment = newFragment.AddMessage("system", "[Conversation ini udah di-compact buat kurangi token count. Ini ringkasan context sebelumnya:]")

	// Tambahin summary-nya
	newFragment = newFragment.AddMessage("assistant", summary)

	// Tambahin recent messages yang mau kita keep
	if len(f.Messages) > keepMessages {
		recentMessages := f.Messages[len(f.Messages)-keepMessages:]
		for _, msg := range recentMessages {
			newFragment = newFragment.AddMessage(MessageRole(msg.Role), msg.Content)
	// Preserve tool calls kalau ada
			if len(msg.ToolCalls) > 0 {
				lastMsg := newFragment.Messages[len(newFragment.Messages)-1]
				lastMsg.ToolCalls = msg.ToolCalls
				newFragment.Messages[len(newFragment.Messages)-1] = lastMsg
			}
		}
	} else {
		// Kalau gk lebih dari keepMessages, pake apa adanya doang
		for _, msg := range f.Messages {
			newFragment = newFragment.AddMessage(MessageRole(msg.Role), msg.Content)
		}
	}

	// Preserve parent fragment + status
	newFragment.ParentFragment = f.ParentFragment
	if f.Status != nil {
		newFragment.Status = &Status{
			ReasoningLog:     f.Status.ReasoningLog,
			ToolsCalled:      f.Status.ToolsCalled,
			ToolResults:      f.Status.ToolResults,
			PastActions:      f.Status.PastActions,
			InjectedMessages: f.Status.InjectedMessages,
			Iterations:       f.Status.Iterations,
		}
	}

	xlog.Debug("[compactFragment] Compaction complete", "newMessages", len(newFragment.Messages))

	return newFragment, nil
}

// checkAndCompact itu cek apakah actual token count dari response LLM melebihi threshold dan lakuin compaction kalau perlu
// Balikin fragment (mungkin udah di-compact) plus boolean apakah compaction dilakukan
func checkAndCompact(ctx context.Context, llm LLM, f Fragment, threshold int, keepMessages int, prompts prompt.PromptMap) (Fragment, bool, error) {
	if threshold <= 0 {
		return f, false, nil // Compaction disabled
	}

	// Pake actual usage tokens dari LLM call terakhir yang disimpan di Status
	totalUsedTokens := 0
	if f.Status != nil && f.Status.LastUsage.TotalTokens > 0 {
		totalUsedTokens = f.Status.LastUsage.TotalTokens
		xlog.Debug("[checkAndCompact] Pake actual usage tokens dari response LLM", "totalUsedTokens", totalUsedTokens, "threshold", threshold)
	} else {
		// Fallback ke rough estimate kalau gk ada data usage (iteration pertama)
		for _, msg := range f.Messages {
			if msg.Role == "assistant" || msg.Role == "tool" {
				totalUsedTokens += len(msg.Content) / 4 // Kira-kira doang
			}
		}
		// Hitung juga argument tool calls
		for _, msg := range f.Messages {
			for _, tc := range msg.ToolCalls {
				totalUsedTokens += len(tc.Function.Name) + len(tc.Function.Arguments)
			}
		}
		xlog.Debug("[checkAndCompact] Pake rough estimate (gk ada data usage)", "totalUsedTokens", totalUsedTokens, "threshold", threshold)
	}

	if totalUsedTokens >= threshold {
		xlog.Debug("[checkAndCompact] Token threshold udah dilewatin", "totalUsedTokens", totalUsedTokens, "threshold", threshold)
		compacted, err := compactFragment(ctx, llm, f, keepMessages, prompts)
		if err != nil {
			return f, false, err
		}
		return compacted, true, nil
	}

	return f, false, nil
}
