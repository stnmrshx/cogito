package cogito

import "fmt"

// ReasoningResponse dipakai buat nge-extract reasoning dari reasoning tool
type ReasoningResponse struct {
	Reasoning string `json:"reasoning"`
}

// IntentionResponseSingle dipakai buat nge-extract satu tool choice dari intention tool
type IntentionResponseSingle struct {
	Tool      string `json:"tool"`
	Reasoning string `json:"reasoning"`
}

// IntentionResponseMultiple dipakai buat nge-extract beberapa tool choice dari intention tool
type IntentionResponseMultiple struct {
	Tools     []string `json:"tools"`
	Reasoning string   `json:"reasoning"`
}

// reasoningToolRunner jalannya reasoning tool (cuma nangkap reasoning, gk dieksekusi)
type reasoningToolRunner struct{}

func (r *reasoningToolRunner) Run(args ReasoningResponse) (string, any, error) {
	// The reasoning tool doesn't actually execute anything - it just captures the reasoning
	return args.Reasoning, args, nil
}

func (r *reasoningToolRunner) NewArgs() *ReasoningResponse {
	return &ReasoningResponse{}
}

// reasoningTool bikin tool yang make si LLM buat kasih reasoning terstruktur
func reasoningTool() ToolDefinitionInterface {
	return &ToolDefinition[ReasoningResponse]{
		ToolRunner: &reasoningToolRunner{},
		InputArguments: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"reasoning": map[string]interface{}{
					"type":        "string",
					"description": "Your detailed reasoning about the current task and which tool(s) to use. Explain your thought process clearly.",
				},
			},
			"required": []string{"reasoning"},
		},
		Name:        "reasoning",
		Description: "Use this tool to provide your reasoning about the current task and which tool(s) should be used. This is required before selecting a tool.",
	}
}

// intentionToolWrapperSingle wraps single intention tool biar match sama Tool interface
type intentionToolWrapperSingle struct{}

func (i *intentionToolWrapperSingle) Run(args IntentionResponseSingle) (string, any, error) {
	return "", nil, fmt.Errorf("intention tool should not be executed")
}

func (i *intentionToolWrapperSingle) NewArgs() *IntentionResponseSingle {
	return &IntentionResponseSingle{}
}

// intentionToolWrapperMultiple wraps multiple intention tool biar match sama Tool interface
type intentionToolWrapperMultiple struct{}

func (i *intentionToolWrapperMultiple) Run(args IntentionResponseMultiple) (string, any, error) {
	return "", nil, fmt.Errorf("intention tool should not be executed")
}

func (i *intentionToolWrapperMultiple) NewArgs() *IntentionResponseMultiple {
	return &IntentionResponseMultiple{}
}

// intentionToolSingle bikin tool yang make si LLM buat pilih satu dari available tools
func intentionToolSingle(toolNames []string, sinkStateName string) *ToolDefinition[IntentionResponseSingle] {
	// Build enum for the tool names
	enumValues := toolNames
	if sinkStateName != "" {
		enumValues = append(enumValues, sinkStateName)
	}

	description := "Pick the most appropriate tool to use based on the reasoning."
	if sinkStateName != "" {
		description += " Choose '" + sinkStateName + "' if no tool is needed."
	}
	return &ToolDefinition[IntentionResponseSingle]{
		ToolRunner: &intentionToolWrapperSingle{},
		Name:       "pick_tool",
		InputArguments: map[string]interface{}{
			"description": description,
			"type":        "object",
			"properties": map[string]interface{}{
				"tool": map[string]interface{}{
					"type":        "string",
					"description": "The tool to use",
					"enum":        enumValues,
				},
				"reasoning": map[string]interface{}{
					"type":        "string",
					"description": "The reasoning for the tool choice",
				},
			},
			"required": []string{"tool"},
		},
	}
}

// intentionToolMultiple bikin tool yang make si LLM buat pilih beberapa tools
func intentionToolMultiple(toolNames []string, sinkStateName string) *ToolDefinition[IntentionResponseMultiple] {
	// Build enum for the tool names
	enumValues := toolNames
	if sinkStateName != "" {
		enumValues = append(enumValues, sinkStateName)
	}

	description := "Pick the most appropriate tools to use based on the reasoning. You can select multiple tools if they can be executed in parallel."
	if sinkStateName != "" {
		description += " Choose '" + sinkStateName + "' if no tool is needed."
	}
	return &ToolDefinition[IntentionResponseMultiple]{
		ToolRunner: &intentionToolWrapperMultiple{},
		Name:       "pick_tools",
		InputArguments: map[string]interface{}{
			"description": description,
			"type":        "object",
			"properties": map[string]interface{}{
				"tools": map[string]interface{}{
					"type":        "array",
					"description": "The list of tools to use (can select multiple for parallel execution)",
					"items": map[string]interface{}{
						"type": "string",
						"enum": enumValues,
					},
					"minItems": 1,
				},
				"reasoning": map[string]interface{}{
					"type":        "string",
					"description": "The reasoning for the tool choices",
				},
			},
			"required": []string{"tools"},
		},
	}
}
