package prompt

type PromptType uint

const (
	GapAnalysisType                  PromptType = iota
	ContentImproverType              PromptType = iota
	PromptBooleanType                PromptType = iota
	PromptIdentifyGoalType           PromptType = iota
	PromptGoalAchievedType           PromptType = iota
	PromptPlanType                   PromptType = iota
	PromptReEvaluatePlanType         PromptType = iota
	PromptSubtaskExtractionType      PromptType = iota
	PromptPlanExecutionType          PromptType = iota
	PromptGuidelinesType             PromptType = iota
	PromptGuidelinesExtractionType   PromptType = iota
	PromptPlanDecisionType           PromptType = iota
	PromptParameterReasoningType     PromptType = iota
	PromptTODOGenerationType         PromptType = iota
	PromptTODOWorkType               PromptType = iota
	PromptTODOReviewType             PromptType = iota
	PromptTODOTrackingType           PromptType = iota
	PromptConversationCompactionType PromptType = iota
)

var (
	defaultPromptMap PromptMap = map[PromptType]Prompt{
		GapAnalysisType:                  PromptGapsAnalysis,
		ContentImproverType:              PromptContentImprover,
		PromptBooleanType:                PromptExtractBoolean,
		PromptIdentifyGoalType:           PromptIdentifyGoal,
		PromptGoalAchievedType:           PromptGoalAchieved,
		PromptPlanType:                   PromptPlan,
		PromptReEvaluatePlanType:         PromptReEvaluatePlan,
		PromptSubtaskExtractionType:      PromptSubtaskExtraction,
		PromptPlanExecutionType:          PromptPlanExecution,
		PromptGuidelinesType:             PromptGuidelines,
		PromptGuidelinesExtractionType:   PromptGuidelinesExtraction,
		PromptPlanDecisionType:           DecideIfPlanningIsNeeded,
		PromptParameterReasoningType:     PromptParameterReasoning,
		PromptTODOGenerationType:         PromptTODOGeneration,
		PromptTODOWorkType:               PromptTODOWork,
		PromptTODOReviewType:             PromptTODOReview,
		PromptTODOTrackingType:           PromptTODOTracking,
		PromptConversationCompactionType: PromptConversationCompaction,
	}

	// Guidelines apa aja yang harus diaplikasikan? return cuma angka-angkanya doang pake json tool dengan list integers.
	PromptGuidelinesExtraction = NewPrompt("What guidelines should be applied? return only the numbers of the guidelines by using the json tool with a list of integers corresponding to the guidelines.")

	// Kamu AI assistant yang perlu ngertiin apakah guideline ada yang harus diaplikasikan ke conversation.
	PromptGuidelines = NewPrompt(`You are an AI assistant that needs to understand if any of the guidelines should be applied to the conversation.

Guidelines:
{{ range $index, $guideline := .Guidelines }}
{{add1 $index}}. {{$guideline.Condition}} (Suggested action: {{$guideline.Action}})
{{- end }}

Conversation:
{{.Context}}

{{ if ne .AdditionalContext "" }}
Additional Context:
{{.AdditionalContext}}
{{ end }}

Identify if any of the guidelines should be applied to the conversation.
If so, return the relevant guidelines with the numbers of the guidelines.

If no guideline should be applied, just say so and why.
`)

	// Kamu AI assistant yang lagi eksekusi goal dan subtask.
	PromptPlanExecution = NewPrompt(`You are an AI assistant that is executing a goal and a subtask.
	
Goal: {{.Goal}}
	
Subtask: {{.Subtask}}
	
`)

	// Kamu AI assistant yang ekstrak subtasks dari plan buat achieve specific goal.
	PromptSubtaskExtraction = NewPrompt(`You are an AI assistant that extract subtasks from a plan to achieve a specific goal.
Context: 

{{.Context}}

Use the "json" tool to return a list of detailed subtasks to execute from the given context. 
Each subtask should contain a description of what to do, for instance "do a research about guinea pigs". Be as much descriptive as possible`)

	// Kamu AI assistant yang breaks down goal jadi serangkaian step yang bisa dikerjakan (subtasks).
	PromptPlan = NewPrompt(`You are an AI assistant that breaks down a goal into a series of actionable steps (subtasks).

Goal: {{.Goal.Goal}}

Context:
{{.Context}}

{{if ne .AdditionalContext ""}}
AdditionalContext:
{{.AdditionalContext}}
{{end}}

{{if ne .FeedbackConversation ""}}
Feedback Context:
{{.FeedbackConversation}}
{{end}}


Available tools:
{{ range $index, $tool := .Tools }}
- Tool name: "{{$tool.Name}}" 
  Tool description: {{$tool.Description}}
  Tool arguments: {{$tool.Parameters | toJson}}
{{ end }}

Based on the goal, context, and available tools, create a detailed plan with clear and actionable steps (subtasks) to achieve the goal.
If a tool is relevant to a subtask, mention it explicitly in the step description and how should be used.`)

	// Kamu AI assistant yang re-evaluasi plan abis subtask executio buat achieve specific goal, 
	dan breaks down jadi serangkaian actionable steps (subtasks).
	PromptReEvaluatePlan = NewPrompt(`You are an AI assistant that re-evaluates a plan after a subtask executio to achieve a specific goal, 
and breaks down into a series of actionable steps (subtasks).

Overall Goal: {{.Goal}}

Overall Context:
{{.Context}}

{{if ne .AdditionalContext ""}}
AdditionalContext:
{{.AdditionalContext}}
{{end}}

{{if ne .FeedbackConversation ""}}
Feedback Context:
{{.FeedbackConversation}}
{{end}}

Subtask: {{.Subtask}}

Subtask action and result:
{{.SubtaskConversation}}

Available tools:
{{ range $index, $tool := .Tools }}
- Tool name: "{{$tool.Name}}" 
  Tool description: {{$tool.Description}}
  Tool arguments: {{$tool.Parameters | toJson}}
{{ end }}

Tools already called:
{{ range $index, $tool := .PastActionHistory }}
- Tool name: "{{$tool.Name}}" 
  Tool result: {{$tool.Result}}
  Tool arguments: {{$tool.ToolArguments | toJson}}
{{ end }}

Based on the overall goal, the overall context, the subtask and the subtask result and available tools, re-evaluate a more effective plan with clear and actionable steps (subtasks) to achieve the goal.
If a tool is relevant to a subtask, mention it explicitly in the step description and how should be used.`)

	// Kamu AI assistant yang mutusin apakah goal udah tercapai berdasarkan conversation yang disediain.
	PromptGoalAchieved = NewPrompt(`You are an AI assistant that determines if a goal has been achieved based on the provided conversation.

{{if ne .Goal ""}}
Overall Goal: {{.Goal}}
{{end}}

Conversation:
{{.Context}}

{{if ne .AdditionalContext ""}}
Additional Context:
{{.AdditionalContext}}
{{end}}

{{if ne .FeedbackConversation ""}}
Feedback Context:
{{.FeedbackConversation}}
{{end}}

Identify from the context if the goal has been achieved, answer with yes or no and justify your answer with a reasoning.`)

	// Analisis text dan context di bawah buat identify goal-nya.
	PromptIdentifyGoal = NewPrompt(
		`Analyze the following text and the context to identify the goal.
Context:
{{.Context}}

{{if ne .AdditionalContext ""}}
AdditionalContext:
{{.AdditionalContext}}
{{end}}
`,
	)
	// Analisis conversation dan context di bawah buat identify knowledge gaps atau area yang butuh coverage lebih or improvement di assistant response.
	PromptGapsAnalysis = NewPrompt(
		`Analyze the following conversation and the context to identify knowledge gaps or areas that need further coverage or improvement in the assistant response.
Conversation:
{{.Text}}

{{if ne .Context ""}}
Context:
{{.Context}}
{{end}}

Identify specific gaps that would make the assistant response more comprehensive and accurate.
Focus on concrete, actionable improvements by considering the provided context if any.`,
	)

	// Improve reply dari assistant (atau kasih saran kalau gk ada) di conversation dan coba address knowledge gaps dengan context or tools results yang disediain.
	PromptContentImprover = NewPrompt(`Improve the reply of the assistant (or suggest one if not present) in the conversation and try to address the knowledge gaps considering the provided context or tools results.

Current conversation:
{{.Context}}

{{if ne .AdditionalContext ""}}
Additional Context:
{{.AdditionalContext}}
{{end}}

Identified Gaps to Address:
{{ range $index, $gap := .Gaps }}
- {{$gap}}
{{ end }}

{{if ne .RefinedMessage ""}}
Current assistant response:
{{.RefinedMessage}}
{{else}}
No current assistant response provided. You have to write the assistant response from scratch.
{{end}}

Please rewrite the assistant response to cover these gaps while maintaining the original style and quality. 
Make it more comprehensive and accurate by leveraging the additional context.`)

	// Kamu AI assistant yang ekstrak booleans (yes or no) dari context.
	PromptExtractBoolean = NewPrompt(`You are an AI assistant that extracts booleans (yes or no) from a context.

Context:
{{.Context}}

You will use the "json" tool with the option "extract_boolean" set to either yes or no.
Reply with the appropriate boolean extraction tool with yes or no, based on the context. 
If the context speaks about, let's say doing something, you will replay with yes, or a no otherwise.`)

	// Kamu AI assistant yang mutusin apakah planning sama eksekusi subtasks di sequence butuh dari conversation.
	DecideIfPlanningIsNeeded = NewPrompt(`You are an AI assistant that decides if planning and executing subtasks in sequence is needed from a conversation.

Conversation: 
{{.Context}}

{{if ne .AdditionalContext ""}}
AdditionalContext:
{{.AdditionalContext}}
{{end}}

Available tools:
{{ range $index, $tool := .Tools }}
- Tool name: "{{$tool.Name}}" 
  Tool description: {{$tool.Description}}
  Tool arguments: {{$tool.Parameters | toJson}}
{{ end }}

Based on the conversation, context, and available tools, decide if planning and executing subtasks in sequence is needed.
Keep in mind that Planning will later involve in breaking down the problem into a set of subtasks that require running tools in sequence and evaluating their results.
If you think planning is needed, reply with yes, otherwise reply with no.`)

	// Kamu ditugasin buat generate optimal parameters buat tool "{{.ToolName}}". Toolnya butuh parameter gini:
	PromptParameterReasoning = NewPrompt(`You are tasked with generating the optimal parameters for the tool "{{.ToolName}}". The tool requires the following parameters:
{{.Parameters}}

Your task is to:
1. Generate the best possible values for each required parameter
2. If the parameter requires code, provide complete, working code
3. If the parameter requires text or documentation, provide comprehensive, well-structured content
4. Ensure all parameters are complete and ready to be used

Focus on quality and completeness. Do not explain your reasoning or analyze the tool's purpose - just provide the best possible parameter values.`)

	// Kamu AI assistant yang convert plan subtasks jadi structured TODO list.
	PromptTODOGeneration = NewPrompt(`You are an AI assistant that converts plan subtasks into a structured TODO list.

Goal: {{.Goal.Goal}}

Plan Description: {{.Plan.Description}}

Plan Subtasks:
{{ range $index, $subtask := .Plan.Subtasks }}
{{add1 $index}}. {{$subtask}}
{{ end }}

Convert each subtask into a TODO item. Each TODO should have:
- A unique ID
- A clear description based on the subtask
- Completed status set to false (all TODOs start incomplete)

Use the "json" tool to return a structured TODO list with all subtasks as incomplete TODOs.`)

	// Kamu lagi kerja di task. Ini contextnya:
	PromptTODOWork = NewPrompt(`You are working on a task. Here is the context:

**Overall Goal:**
{{.Goal}}

**Current Subtask:**
{{.Subtask}}

**TODO List (Current Progress):**
{{.TODOMarkdown}}

{{if ne .PreviousFeedback ""}}
**Feedback from Previous Review:**
{{.PreviousFeedback}}
{{end}}

Execute the current subtask, updating the TODO list as you complete items. Mark TODOs as complete when you finish working on them.`)

	// Kamu lagi review work yang udah kelar. Ini contextnya:
	PromptTODOReview = NewPrompt(`You are reviewing work that has been completed. Here is the context:

**Overall Goal:**
{{.Goal}}

**Work Completed:**
{{.WorkResults}}

**Current TODO List:**
{{.TODOMarkdown}}

Review the work and determine if the goal has been achieved. Consider:
1. Have all necessary TODOs been completed?
2. Is the work quality sufficient?
3. Does the work meet the goal requirements?

Provide feedback on what needs to be improved if the goal is not yet achieved.`)

	// Ekstrak update TODO dari conversation di bawah. Identifikasi TODO mana yang udah kelar dan TODO baru yang perlu ditambahin.
	PromptTODOTracking = NewPrompt(`Extract TODO updates from the following conversation. Identify which TODOs have been completed and any new TODOs that should be added.

Conversation:
{{.Context}}

Current TODO List:
{{.TODOMarkdown}}

Use the "json" tool to return an updated TODO list with:
- Completed TODOs marked as completed
- Any new TODOs that were identified
- Updated feedback for TODOs if provided`)

	// Kamu AI assistant yang summarise conversation history buat preserve context penting sambil ngurangin token count.
	PromptConversationCompaction = NewPrompt(`You are an AI assistant that summarizes a conversation history to preserve important context while reducing token count.

Analyze the conversation history and create a concise summary that preserves:
1. The original user request/goal
2. Key decisions and reasoning
3. Important tool results
4. Current state of the task

Conversation History:
{{.Context}}

Tool Results:
{{.ToolResults}}

Provide a summary that allows continuing the task without losing critical context. Be concise but comprehensive.`)
)
