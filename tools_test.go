package cogito_test

import (
	"fmt"
	"strings"

	. "github.com/stnmrshx/cogito"
	"github.com/stnmrshx/cogito/tests/mock"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/sashabaranov/go-openai"
	"github.com/sashabaranov/go-openai/jsonschema"
)

var _ = Describe("ExecuteTools", func() {
	var mockLLM *mock.MockOpenAIClient
	var originalFragment Fragment

	BeforeEach(func() {
		mockLLM = mock.NewMockOpenAIClient()
		originalFragment = NewEmptyFragment().
			AddMessage(UserMessageRole, "What is photosynthesis?").
			AddMessage(AssistantMessageRole, "Photosynthesis is the process by which plants convert sunlight into energy.")
	})

	Context("ToolDefinition", func() {
		It("bikin ToolDefinition yang valid", func() {
			mockToolDef := mock.NewMockTool("search", "Search for information")
			mockToolDefT := mockToolDef.(*ToolDefinition[map[string]any])
			toolDefinition := ToolDefinition[map[string]any]{
				ToolRunner:  mockToolDefT.ToolRunner,
				Name:        "search",
				Description: "Search for information",
				InputArguments: &struct {
					Query string `json:"query"`
				}{},
			}
			tool := toolDefinition.Tool()
			Expect(tool.Function.Name).To(Equal("search"))
			Expect(tool.Function.Description).To(Equal("Search for information"))
			Expect(tool.Function.Parameters).To(Equal(jsonschema.Definition{
				Type:                 jsonschema.Object,
				AdditionalProperties: false,
				Properties: map[string]jsonschema.Definition{
					"query": {
						Type: jsonschema.String,
						Enum: nil,
					},
				},
				Required: []string{"query"},
				Defs:     map[string]jsonschema.Definition{},
			}))
		})

		It("bikin ToolDefinition yang valid pake enums dan description", func() {
			mockToolDef := mock.NewMockTool("search", "Search for information")
			mockToolDefT := mockToolDef.(*ToolDefinition[map[string]any])
			toolDefinition := ToolDefinition[map[string]any]{
				ToolRunner:  mockToolDefT.ToolRunner,
				Name:        "search",
				Description: "Search for information",
				InputArguments: &struct {
					Query string `json:"query" enum:"foo,bar" description:"The query to search for"`
				}{},
			}
			tool := toolDefinition.Tool()
			Expect(tool.Function.Name).To(Equal("search"))
			Expect(tool.Function.Description).To(Equal("Search for information"))
			Expect(tool.Function.Parameters).To(Equal(jsonschema.Definition{
				Type:                 jsonschema.Object,
				AdditionalProperties: false,
				Properties: map[string]jsonschema.Definition{
					"query": {
						Type:        jsonschema.String,
						Enum:        []string{"foo", "bar"},
						Description: "The query to search for",
					},
				},
				Required: []string{"query"},
				Defs:     map[string]jsonschema.Definition{},
			}))
		})

		It("bikin ToolDefinition yang valid pas argumen gk wajib diisi", func() {
			mockToolDef := mock.NewMockTool("search", "Search for information")
			mockToolDefT := mockToolDef.(*ToolDefinition[map[string]any])
			toolDefinition := ToolDefinition[map[string]any]{
				ToolRunner:  mockToolDefT.ToolRunner,
				Name:        "search",
				Description: "Search for information",
				InputArguments: &struct {
					Query string `json:"query" required:"false"`
				}{},
			}
			tool := toolDefinition.Tool()
			Expect(tool.Function.Name).To(Equal("search"))
			Expect(tool.Function.Description).To(Equal("Search for information"))
			Expect(tool.Function.Parameters).To(Equal(jsonschema.Definition{
				Type:                 jsonschema.Object,
				AdditionalProperties: false,
				Properties: map[string]jsonschema.Definition{
					"query": {
						Type: jsonschema.String,
					},
				},
				Required: nil,
				Defs:     map[string]jsonschema.Definition{},
			}))
		})
	})

	Context("ExecuteTools with tools", func() {
		It("jalain tools dengan bener pas dikasih input", func() {
			mockTool := mock.NewMockTool("search", "Search for information")

			// tool selection dan execution pertama
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "chlorophyll"}`)
			mock.SetRunResult(mockTool, "Chlorophyll is a green pigment found in plants.")
			// setelah tool execution, ToolReEvaluator (toolSelection) pilih tool berikutnya
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "grass"}`)

			// tool selection dan execution kedua
			// ("grass" tool call di atas jadi nextAction)
			mock.SetRunResult(mockTool, "Grass is a plant that grows on the ground.")
			// setelah tool execution, ToolReEvaluator (toolSelection) pilih tool berikutnya
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "baz"}`)

			// tool selection dan execution ketiga
			// ("baz" tool call di atas jadi nextAction)
			mock.SetRunResult(mockTool, "Baz is a plant that grows on the ground.")

			// setelah ToolReEvaluator gk ada tool lagi, Ask() dipanggil buat kasih final response
			mockLLM.SetAskResponse("Here is the final response with all the information gathered.")

			result, err := ExecuteTools(mockLLM, originalFragment, WithIterations(3), WithTools(mockTool))
			Expect(err).ToNot(HaveOccurred())

			// ExecuteTools sekarang panggil Ask() di akhir buat final response
			// saat ToolReEvaluator udah gk ada tool lagi
			Expect(len(mockLLM.FragmentHistory)).To(Equal(1), fmt.Sprintf("Fragment history: %v", mockLLM.FragmentHistory))

			Expect(result).ToNot(BeNil())

			Expect(len(result.Status.ToolsCalled)).To(Equal(3))
			Expect(len(result.Status.ToolResults)).To(Equal(3))

			Expect(result.Status.ToolResults[0].Executed).To(BeTrue())
			Expect(result.Status.ToolResults[0].Name).To(Equal("search"))
			Expect(result.Status.ToolResults[0].Result).To(Equal("Chlorophyll is a green pigment found in plants."))
			Expect(result.Status.ToolResults[1].Executed).To(BeTrue())
			Expect(result.Status.ToolResults[1].Name).To(Equal("search"))
			Expect(result.Status.ToolResults[1].Result).To(Equal("Grass is a plant that grows on the ground."))
			Expect(result.Status.ToolResults[2].Executed).To(BeTrue())
			Expect(result.Status.ToolResults[2].Name).To(Equal("search"))
			Expect(result.Status.ToolResults[2].Result).To(Equal("Baz is a plant that grows on the ground."))
		})

		It("jalain tools dengan guidelines", func() {
			mockTool := mock.NewMockTool("search", "Search for information")
			mockWeatherTool := mock.NewMockTool("get_weather", "Get the weather")
			// iteration pertama
			// 1. Guidelines selection:
			mockLLM.SetAskResponse("Only the first guideline is relevant.")
			mockLLM.AddCreateChatCompletionFunction("json", `{"guidelines": [1]}`)
			// 2. Tool selection (langsung):
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "chlorophyll"}`)
			mock.SetRunResult(mockTool, "Chlorophyll is a green pigment found in plants.")

			// iteration kedua
			// 1. Guidelines selection:
			mockLLM.SetAskResponse("Only the first guideline is relevant.")
			mockLLM.AddCreateChatCompletionFunction("json", `{"guidelines": [1]}`)
			// 2. Tool selection:
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "grass"}`)
			mock.SetRunResult(mockTool, "Grass is a plant that grows on the ground.")

			// iteration ketiga
			// 1. Guidelines selection:
			mockLLM.SetAskResponse("Only the second guideline is relevant.")
			mockLLM.AddCreateChatCompletionFunction("json", `{"guidelines": [2]}`)
			// 2. Tool selection:
			mockLLM.AddCreateChatCompletionFunction("get_weather", `{"query": "baz"}`)
			mock.SetRunResult(mockWeatherTool, "Baz is a plant that grows on the ground.")

			// pas udah max iterations, Ask() dipanggil buat final response
			mockLLM.SetAskResponse("All tasks completed.")

			result, err := ExecuteTools(mockLLM, originalFragment, WithIterations(3), WithTools(mockTool, mockWeatherTool),
				EnableStrictGuidelines,
				WithGuidelines(
					Guideline{
						Condition: "User asks about informations",
						Action:    "Use the search tool to find information.",
						Tools:     Tools{mockTool},
					},
					Guideline{
						Condition: "User asks for the weather in a city",
						Action:    "Use the weather tool to find the weather in the city.",
						Tools:     Tools{mockWeatherTool},
					},
				))
			Expect(err).ToNot(HaveOccurred())

			// cek fragments history buat liat behavior kita udah bener
			// Guidelines selection: 3 iterations × 1 Ask() + Final response saat max iterations: 1 Ask() = total 4 Ask() calls
			Expect(len(mockLLM.FragmentHistory)).To(Equal(4), fmt.Sprintf("Fragment history: %v", mockLLM.FragmentHistory))

			// Iteration 1: [0] Guidelines
			Expect(mockLLM.FragmentHistory[0].String()).To(ContainSubstring("You are an AI assistant that needs to understand if any of the guidelines should be applied"))

			// Iteration 2: [1] Guidelines
			Expect(mockLLM.FragmentHistory[1].String()).To(ContainSubstring("You are an AI assistant that needs to understand if any of the guidelines should be applied"))

			// Iteration 3: [2] Guidelines
			Expect(mockLLM.FragmentHistory[2].String()).To(ContainSubstring("You are an AI assistant that needs to understand if any of the guidelines should be applied"))

			// [3] Final Ask saat max iterations - cek dia ada conversation nya
			Expect(mockLLM.FragmentHistory[3].String()).To(ContainSubstring(`get_weather({"query":"baz"})`))
			Expect(result).ToNot(BeNil())

			Expect(len(result.Status.ToolsCalled)).To(Equal(3))
			Expect(len(result.Status.ToolResults)).To(Equal(3))

			Expect(result.Status.ToolResults[0].Executed).To(BeTrue())
			Expect(result.Status.ToolResults[0].Name).To(Equal("search"))
			Expect(result.Status.ToolResults[0].Result).To(Equal("Chlorophyll is a green pigment found in plants."))
			Expect(result.Status.ToolResults[1].Executed).To(BeTrue())
			Expect(result.Status.ToolResults[1].Name).To(Equal("search"))
			Expect(result.Status.ToolResults[1].Result).To(Equal("Grass is a plant that grows on the ground."))
			Expect(result.Status.ToolResults[2].Executed).To(BeTrue())
			Expect(result.Status.ToolResults[2].Name).To(Equal("get_weather"))
			Expect(result.Status.ToolResults[2].Result).To(Equal("Baz is a plant that grows on the ground."))
		})

		It("jalain autoplan basic functionality", func() {
			mockTool := mock.NewMockTool("search", "Search for information")

			// Mock planning decision - putusin kalau planning emang butuh
			mockLLM.SetAskResponse("Yes, this task requires planning to be completed effectively.")
			mockLLM.AddCreateChatCompletionFunction("json", `{"extract_boolean": true}`)

			// Mock goal extraction
			mockLLM.SetAskResponse("The goal is to research information about photosynthesis.")
			mockLLM.AddCreateChatCompletionFunction("json", `{"goal": "Research information about photosynthesis"}`)

			// Mock plan creation (step pertama dari plan extraction)
			mockLLM.SetAskResponse("Here is a plan with subtasks: 1. Search for basic information about photosynthesis")

			// Mock subtask extraction (step kedua dari plan extraction) - ini pake CreateChatCompletion
			mockLLM.AddCreateChatCompletionFunction("json", `{"subtasks": ["Search for basic information about photosynthesis"]}`)

			// Mock eksekusi subtask pertama - search
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "photosynthesis basics"}`)
			mockLLM.SetAskResponse("Photosynthesis is the process by which plants convert sunlight into energy.")
			mock.SetRunResult(mockTool, "Photosynthesis is the process by which plants convert sunlight into energy.")
			mockLLM.SetAskResponse("Photosynthesis is the process by which plants convert sunlight into energy.")

			// Mock cek goal achievement buat subtask pertama
			mockLLM.AddCreateChatCompletionFunction("json", `{"extract_boolean": true}`)

			result, err := ExecuteTools(mockLLM, originalFragment,
				EnableAutoPlan,
				WithTools(mockTool))

			Expect(err).ToNot(HaveOccurred())
			Expect(result).ToNot(BeNil())

			// cek planning udah jalan dengan liat fragment history
			// PlanDecision + GoalExtraction + PlanCreation + GoalCheck = 4 Ask() calls
			// ToolReEvaluator pake toolSelection (CreateChatCompletion), gk pake Ask()
			Expect(len(mockLLM.FragmentHistory)).To(BeNumerically("==", 5), fmt.Sprintf("Fragment history: %v", mockLLM.FragmentHistory))

			// cek planning decision udah dipindahin
			Expect(mockLLM.FragmentHistory[0].String()).To(
				And(
					ContainSubstring("You are an AI assistant that decides if planning and executing subtasks in sequence is needed from a conversation"),
					ContainSubstring("What is photosynthesis"),
				))

			// cek goal extraction udah dipanggil
			Expect(mockLLM.FragmentHistory[1].String()).To(
				ContainSubstring("Analyze the following text and the context to identify the goal"))

			// cek plan creation udah dipanggil
			Expect(mockLLM.FragmentHistory[2].String()).To(
				ContainSubstring("You are an AI assistant that breaks down a goal into a series of actionable steps"))

			Expect(len(result.Messages)).To(Equal(4), fmt.Sprintf("Messages: %+v", result.Messages))

			Expect(result.Messages[len(result.Messages)-1].Content).To(
				And(
					ContainSubstring("hotosynthesis is the process by which plants convert sunlight into energy"),
				),
				fmt.Sprintf("Result: %+v", result),
			)

			Expect(len(result.Status.Plans)).To(Equal(1))

			// cek tools udah dipanggil dengan bener
			Expect(len(result.Status.ToolsCalled)).To(Equal(1))
			Expect(len(result.Status.ToolResults)).To(Equal(1))

			Expect(result.Status.ToolResults[0].Executed).To(BeTrue())
			Expect(result.Status.ToolResults[0].Name).To(Equal("search"))
			Expect(result.Status.ToolResults[0].Result).To(Equal("Photosynthesis is the process by which plants convert sunlight into energy."))
		})

		It("gk jalain autoplan pas planning gk butuh", func() {
			mockTool := mock.NewMockTool("search", "Search for information")

			// Mock planning decision - putusin kalau planning TIDAK dibutuhkan
			mockLLM.SetAskResponse("No, this task does not require planning.")
			mockLLM.AddCreateChatCompletionFunction("json", `{"extract_boolean": false}`)

			// Mock regular tool execution (karena planning gk perlu, dia fallback ke normal tool execution)
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "photosynthesis"}`)
			mockLLM.SetAskResponse("Photosynthesis is the process by which plants convert sunlight into energy.")
			mock.SetRunResult(mockTool, "Photosynthesis is the process by which plants convert sunlight into energy.")
			// setelah tool execution, ToolReEvaluator (toolSelection) gk return tool (text response)
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			result, err := ExecuteTools(mockLLM, originalFragment,
				EnableAutoPlan,
				WithTools(mockTool))

			Expect(err).ToNot(HaveOccurred())
			Expect(result).ToNot(BeNil())

			// cek planning decision udah dipindahin tapi plan gk dieksekusi
			// PlanDecision = 1 Ask() call
			// ToolReEvaluator pake toolSelection (CreateChatCompletion), gk pake Ask()
			Expect(len(mockLLM.FragmentHistory)).To(Equal(2), fmt.Sprintf("Fragment history: %v", mockLLM.FragmentHistory))

			// cek planning decision udah dipindahin
			Expect(mockLLM.FragmentHistory[0].String()).To(
				And(
					ContainSubstring("You are an AI assistant that decides if planning and executing subtasks in sequence is needed from a conversation"),
					ContainSubstring("What is photosynthesis"),
				))

			// cek tools udah dipanggil (regular tool execution, bukan planning)
			Expect(len(result.Status.ToolsCalled)).To(Equal(1))
			Expect(len(result.Status.ToolResults)).To(Equal(1))

			Expect(result.Status.ToolResults[0].Executed).To(BeTrue())
			Expect(result.Status.ToolResults[0].Name).To(Equal("search"))
			Expect(result.Status.ToolResults[0].Result).To(Equal("Photosynthesis is the process by which plants convert sunlight into energy."))
		})

	})

	Context("Tool Call Callbacks", func() {
		It("panggil callback dengan ToolChoice dan SessionState", func() {
			mockTool := mock.NewMockTool("search", "Search for information")
			var receivedTool *ToolChoice
			var receivedState *SessionState

			// tool selection pertama
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "test"}`)
			mock.SetRunResult(mockTool, "Test result")
			mockLLM.SetAskResponse("LLM result")
			// setelah tool execution, ToolReEvaluator gk return tool
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			result, err := ExecuteTools(mockLLM, originalFragment, WithTools(mockTool),
				WithToolCallBack(func(tool *ToolChoice, state *SessionState) ToolCallDecision {
					receivedTool = tool
					receivedState = state
					return ToolCallDecision{Approved: true}
				}))

			Expect(err).ToNot(HaveOccurred())
			Expect(receivedTool).ToNot(BeNil())
			Expect(receivedTool.Name).To(Equal("search"))
			Expect(receivedState).ToNot(BeNil())
			Expect(receivedState.ToolChoice).To(Equal(receivedTool))
			Expect(len(result.Status.ToolsCalled)).To(Equal(1))
		})

		It("interrupt eksekusi pas Approved false", func() {
			mockTool := mock.NewMockTool("search", "Search for information")

			// tool selection pertama
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "test"}`)

			result, err := ExecuteTools(mockLLM, originalFragment, WithTools(mockTool),
				WithToolCallBack(func(tool *ToolChoice, state *SessionState) ToolCallDecision {
					return ToolCallDecision{Approved: false}
				}))

			Expect(err).To(HaveOccurred())
			Expect(err).To(Equal(ErrToolCallCallbackInterrupted))
			Expect(len(result.Status.ToolsCalled)).To(Equal(0))
		})

		It("skip tool call pas Skip itu true", func() {
			mockTool := mock.NewMockTool("search", "Search for information")

			// tool selection pertama
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "test"}`)
			// setelah skip, ToolReEvaluator gk return tool (ini terjadi setelah skip)
			mockLLM.SetAskResponse("LLM result")
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			result, err := ExecuteTools(mockLLM, originalFragment, WithTools(mockTool),
				WithToolCallBack(func(tool *ToolChoice, state *SessionState) ToolCallDecision {
					return ToolCallDecision{Approved: true, Skip: true}
				}))

			// pas skip pake DisableToolReEvaluator, bisa kena ErrNoToolSelected
			// karena gk ada tool yang sebenernya dieksekusi. ini normal kok.
			if err != nil {
				Expect(err).To(Equal(ErrNoToolSelected))
			}
			// tool harusnya gk dieksekusi
			Expect(len(result.Status.ToolsCalled)).To(Equal(0))
			// tapi harusnya ada di conversation
			Expect(len(result.Messages)).To(BeNumerically(">", 0))
			// cek skip message udah ditambahkan
			foundSkipMessage := false
			for _, msg := range result.Messages {
				if msg.Role == "tool" && msg.Content == "Tool call skipped by user" {
					foundSkipMessage = true
					break
				}
			}
			Expect(foundSkipMessage).To(BeTrue())
		})

		It("pake modified tool choice pas Modified itu diset", func() {
			mockTool := mock.NewMockTool("search", "Search for information")

			// tool selection pertama (akan dimodifikasi)
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "original"}`)
			mock.SetRunResult(mockTool, "Modified result")
			mockLLM.SetAskResponse("LLM result")

			var executedArgs map[string]any
			result, err := ExecuteTools(mockLLM, originalFragment, WithTools(mockTool),
				WithToolCallBack(func(tool *ToolChoice, state *SessionState) ToolCallDecision {
					// langsung modifikasi tool arguments nya
					modified := *tool
					modified.Arguments = map[string]any{
						"query": "modified_query",
					}
					return ToolCallDecision{
						Approved: true,
						Modified: &modified,
					}
				}))

			Expect(err).ToNot(HaveOccurred())
			Expect(len(result.Status.ToolsCalled)).To(Equal(1))
			Expect(result.LastMessage().Content).To(Equal("LLM result"))
			// cek modified arguments udah dipake
			executedArgs = result.Status.ToolResults[0].ToolArguments.Arguments
			Expect(executedArgs["query"]).To(Equal("modified_query"))
		})

		It("tangkep adjustment feedback dan re-evaluate tool call", func() {
			mockTool := mock.NewMockTool("search", "Search for information")
			callbackCount := 0

			// tool selection pertama (original)
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "original"}`)
			// Adjustment: LLM re-evaluate pake feedback
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "adjusted"}`)
			mock.SetRunResult(mockTool, "Adjusted result")
			mockLLM.SetAskResponse("LLM result")
			// setelah tool execution, ToolReEvaluator gk return tool
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			result, err := ExecuteTools(mockLLM, originalFragment, WithTools(mockTool),
				WithMaxAdjustmentAttempts(3),
				WithToolCallBack(func(tool *ToolChoice, state *SessionState) ToolCallDecision {
					callbackCount++
					if callbackCount == 1 {
						// panggilan pertama: kasih adjustment feedback
						return ToolCallDecision{
							Approved:   true,
							Adjustment: "Please use a more specific query",
						}
					}
					// panggilan kedua: approve adjusted tool nya
					return ToolCallDecision{Approved: true}
				}))

			Expect(err).ToNot(HaveOccurred())
			Expect(callbackCount).To(Equal(2)) // dipanggil dua kali: original + adjusted
			Expect(len(result.Status.ToolsCalled)).To(Equal(1))
			// cek adjusted arguments udah dipake
			Expect(result.Status.ToolResults[0].ToolArguments.Arguments["query"]).To(Equal("adjusted"))
		})

		It("patuh sama max adjustment attempts limit", func() {
			mockTool := mock.NewMockTool("search", "Search for information")
			callbackCount := 0

			// tool selection pertama
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "original"}`)
			// adjustment attempts (akan kena max limit)
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "adjusted1"}`)
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "adjusted2"}`)
			mock.SetRunResult(mockTool, "Final result")
			mockLLM.SetAskResponse("LLM result")
			// setelah tool execution, ToolReEvaluator gk return tool
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			result, err := ExecuteTools(mockLLM, originalFragment, WithTools(mockTool),
				WithMaxAdjustmentAttempts(2), // limit 2 attempts
				WithToolCallBack(func(tool *ToolChoice, state *SessionState) ToolCallDecision {
					callbackCount++
					// selalu kasih adjustment buat test max limit
					if callbackCount < 3 {
						return ToolCallDecision{
							Approved:   true,
							Adjustment: "Keep adjusting",
						}
					}
					return ToolCallDecision{Approved: true}
				}))

			Expect(err).ToNot(HaveOccurred())
			// harusnya kena max attempts (2 adjustments + 1 final = 3 calls max)
			Expect(callbackCount).To(BeNumerically("<=", 3))
			Expect(len(result.Status.ToolsCalled)).To(Equal(1))
		})

		It("tangkep skip pas adjustment loop", func() {
			mockTool := mock.NewMockTool("search", "Search for information")
			callbackCount := 0

			// tool selection pertama
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "original"}`)
			// adjustment attempt
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "adjusted"}`)
			mockLLM.SetAskResponse("LLM result")

			result, err := ExecuteTools(mockLLM, originalFragment, WithTools(mockTool),
				WithToolCallBack(func(tool *ToolChoice, state *SessionState) ToolCallDecision {
					callbackCount++
					if callbackCount == 1 {
						// panggilan pertama: kasih adjustment
						return ToolCallDecision{
							Approved:   true,
							Adjustment: "Please adjust",
						}
					}
					// panggilan kedua: skip
					return ToolCallDecision{
						Approved: true,
						Skip:     true,
					}
				}))

			// pas skip pake DisableToolReEvaluator, bisa kena ErrNoToolSelected
			if err != nil {
				Expect(err).To(Equal(ErrNoToolSelected))
			}
			Expect(callbackCount).To(Equal(2))
			// tool harusnya gk dieksekusi
			Expect(len(result.Status.ToolsCalled)).To(Equal(0))
		})

		It("tangkep direct modification pas adjustment loop", func() {
			mockTool := mock.NewMockTool("search", "Search for information")
			mock.SetRunResult(mockTool, "Directly modified result")

			// tool selection pertama
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "original"}`)
			// adjustment attempt (nanti dimodifikasi langsung, jadi ini gk dipake)
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "adjusted"}`)
			mockLLM.SetAskResponse("LLM result")
			// setelah modification, ToolReEvaluator gk return tool
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			result, err := ExecuteTools(mockLLM, originalFragment, WithTools(mockTool),
				WithToolCallBack(func(tool *ToolChoice, state *SessionState) ToolCallDecision {
					// panggilan pertama: kasih adjustment
					if tool.Arguments["query"] == "original" {
						return ToolCallDecision{
							Approved:   true,
							Adjustment: "Please adjust",
						}
					}
					// pas adjustment: langsung modifikasi
					modified := *tool
					modified.Arguments = map[string]any{
						"query": "directly_modified",
					}
					return ToolCallDecision{
						Approved: true,
						Modified: &modified,
					}
				}))

			Expect(err).ToNot(HaveOccurred())
			Expect(len(result.Status.ToolsCalled)).To(Equal(1))
			// cek directly modified arguments udah dipake
			Expect(result.Status.ToolResults[0].ToolArguments.Arguments["query"]).To(Equal("directly_modified"))
		})
	})

	Context("SessionState and Resume", func() {
		It("bikin SessionState dengan ToolChoice dan Fragment", func() {
			mockTool := mock.NewMockTool("search", "Search for information")
			var savedState *SessionState

			// tool selection pertama
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "test"}`)
			mock.SetRunResult(mockTool, "Test result")
			mockLLM.SetAskResponse("LLM result")
			// setelah tool execution, ToolReEvaluator gk return tool
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			_, err := ExecuteTools(mockLLM, originalFragment, WithTools(mockTool),
				WithToolCallBack(func(tool *ToolChoice, state *SessionState) ToolCallDecision {
					savedState = state
					return ToolCallDecision{Approved: true}
				}))

			Expect(err).ToNot(HaveOccurred())
			Expect(savedState).ToNot(BeNil())
			Expect(savedState.ToolChoice).ToNot(BeNil())
			Expect(savedState.ToolChoice.Name).To(Equal("search"))
			Expect(savedState.Fragment).ToNot(BeNil())
		})

		It("resume eksekusi dari SessionState", func() {
			mockTool := mock.NewMockTool("search", "Search for information")
			var savedState *SessionState

			// eksekusi pertama - interrupt setelah nyimpen state
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "test"}`)
			mockLLM.SetAskResponse("LLM result")
			_, err := ExecuteTools(mockLLM, originalFragment, WithTools(mockTool),
				WithToolCallBack(func(tool *ToolChoice, state *SessionState) ToolCallDecision {
					savedState = state
					return ToolCallDecision{Approved: false} // interrupt
				}))

			Expect(err).To(HaveOccurred())
			Expect(savedState).ToNot(BeNil())

			// resume eksekusi
			mock.SetRunResult(mockTool, "Resumed result")
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			resumedFragment, err := savedState.Resume(mockLLM, WithTools(mockTool))
			Expect(err).ToNot(HaveOccurred())
			Expect(len(resumedFragment.Status.ToolsCalled)).To(Equal(1))
			Expect(resumedFragment.Status.ToolResults[0].Result).To(Equal("Resumed result"))
		})
	})

	Context("WithStartWithAction", func() {
		It("mulai eksekusi dengan pre-selected tool", func() {
			mockTool := mock.NewMockTool("search", "Search for information")
			mock.SetRunResult(mockTool, "Pre-selected result")
			mockLLM.SetAskResponse("LLM result")
			// setelah tool execution, ToolReEvaluator gk return tool
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			initialTool := &ToolChoice{
				Name: "search",
				Arguments: map[string]any{
					"query": "pre_selected_query",
				},
			}

			result, err := ExecuteTools(mockLLM, originalFragment, WithTools(mockTool),
				WithStartWithAction(initialTool))

			Expect(err).ToNot(HaveOccurred())
			Expect(len(result.Status.ToolsCalled)).To(Equal(1))
			Expect(result.Status.ToolResults[0].ToolArguments.Arguments["query"]).To(Equal("pre_selected_query"))
		})

		It("mulai eksekusi dengan multiple pre-selected tools", func() {
			mockSearchTool := mock.NewMockTool("search", "Search for information")
			mockWeatherTool := mock.NewMockTool("get_weather", "Get weather information")
			mock.SetRunResult(mockSearchTool, "Search result")
			mock.SetRunResult(mockWeatherTool, "Weather result")
			mockLLM.SetAskResponse("LLM result")
			// setelah tool execution, ToolReEvaluator gk return tool
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			initialTools := []*ToolChoice{
				{
					Name: "search",
					Arguments: map[string]any{
						"query": "test query",
					},
				},
				{
					Name: "get_weather",
					Arguments: map[string]any{
						"city": "San Francisco",
					},
				},
			}

			result, err := ExecuteTools(mockLLM, originalFragment, WithTools(mockSearchTool, mockWeatherTool),
				WithStartWithAction(initialTools...))

			Expect(err).ToNot(HaveOccurred())
			Expect(len(result.Status.ToolsCalled)).To(Equal(2))
			Expect(result.Status.ToolResults[0].ToolArguments.Arguments["query"]).To(Equal("test query"))
			Expect(result.Status.ToolResults[1].ToolArguments.Arguments["city"]).To(Equal("San Francisco"))
		})
	})

	Context("Multiple Tool Selection", func() {
		It("tangkep multiple tool selections secara sequential", func() {
			mockSearchTool := mock.NewMockTool("search", "Search for information")
			mockWeatherTool := mock.NewMockTool("get_weather", "Get weather information")
			mock.SetRunResult(mockSearchTool, "Search result")
			mock.SetRunResult(mockWeatherTool, "Weather result")
			mockLLM.SetAskResponse("LLM result")

			// LLM pilih multiple tools dalam satu response
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role: AssistantMessageRole.String(),
							ToolCalls: []openai.ToolCall{
								{
									ID:   "call_1",
									Type: openai.ToolTypeFunction,
									Function: openai.FunctionCall{
										Name:      "search",
										Arguments: `{"query": "test"}`,
									},
								},
								{
									ID:   "call_2",
									Type: openai.ToolTypeFunction,
									Function: openai.FunctionCall{
										Name:      "get_weather",
										Arguments: `{"city": "SF"}`,
									},
								},
							},
						},
					},
				},
			})

			// setelah tool execution, ToolReEvaluator gk return tool
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			result, err := ExecuteTools(mockLLM, originalFragment, WithTools(mockSearchTool, mockWeatherTool))
			Expect(err).ToNot(HaveOccurred())
			Expect(len(result.Status.ToolsCalled)).To(Equal(2))
			Expect(result.Status.ToolResults[0].Name).To(Equal("search"))
			Expect(result.Status.ToolResults[1].Name).To(Equal("get_weather"))
		})
	})

	Context("Parallel Tool Execution", func() {
		It("jalain multiple tools secara parallel pas diaktifin", func() {
			mockSearchTool := mock.NewMockTool("search", "Search for information")
			mockWeatherTool := mock.NewMockTool("get_weather", "Get weather information")
			mock.SetRunResult(mockSearchTool, "Search result")
			mock.SetRunResult(mockWeatherTool, "Weather result")
			mockLLM.SetAskResponse("LLM result")
			// LLM pilih multiple tools pake parallel intention tool
			// pertama, reasoning step - sekarang pake reasoning tool
			mockLLM.AddCreateChatCompletionFunction("reasoning", `{"reasoning": "I need to search and get weather information."}`)

			// terus, tool selection dengan multiple tools
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role: AssistantMessageRole.String(),
							ToolCalls: []openai.ToolCall{
								{
									ID:   "call_1",
									Type: openai.ToolTypeFunction,
									Function: openai.FunctionCall{
										Name:      "pick_tools",
										Arguments: `{"tools": ["search", "get_weather"], "reasoning": "Both tools are needed"}`,
									},
								},
							},
						},
					},
				},
			})

			// parameter generation buat search (pake forced reasoning, butuh parameter reasoning dulu)
			// 1. Parameter reasoning untuk search - sekarang pake reasoning tool
			mockLLM.AddCreateChatCompletionFunction("reasoning", `{"reasoning": "The search tool needs a query parameter to search for information."}`)
			// 2. Parameter generation untuk search
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "test"}`)
			// parameter generation buat weather (pake forced reasoning, butuh parameter reasoning dulu)
			// 3. Parameter reasoning untuk weather - sekarang pake reasoning tool
			mockLLM.AddCreateChatCompletionFunction("reasoning", `{"reasoning": "The weather tool needs a city parameter to get weather information."}`)
			// 4. Parameter generation untuk weather
			mockLLM.AddCreateChatCompletionFunction("get_weather", `{"city": "SF"}`)

			// setelah tool execution, ToolReEvaluator pake forced reasoning, jadi butuh:
			// 1. Reasoning step response - sekarang pake reasoning tool
			mockLLM.AddCreateChatCompletionFunction("reasoning", `{"reasoning": "The tools have been executed successfully. No more tools are needed."}`)
			// 2. Intention tool response (return sink state "reply" buat indikasi gk butuh tools lagi)
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role: AssistantMessageRole.String(),
							ToolCalls: []openai.ToolCall{
								{
									ID:   "call_reval",
									Type: openai.ToolTypeFunction,
									Function: openai.FunctionCall{
										Name:      "pick_tools",
										Arguments: `{"tools": ["reply"], "reasoning": "No more tools needed"}`,
									},
								},
							},
						},
					},
				},
			})

			result, err := ExecuteTools(mockLLM, originalFragment,
				WithTools(mockSearchTool, mockWeatherTool),
				EnableParallelToolExecution,
				WithForceReasoning(),
				WithForceReasoningTool())
			Expect(err).ToNot(HaveOccurred())
			Expect(len(result.Status.ToolsCalled)).To(Equal(2))
		})
	})

	Context("WithMaxAdjustmentAttempts", func() {
		It("pake default max adjustment attempts klo gk diset", func() {
			mockTool := mock.NewMockTool("search", "Search for information")
			callbackCount := 0

			// tool selection pertama
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "original"}`)
			// adjustment attempts
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "adjusted"}`)
			mock.SetRunResult(mockTool, "Result")
			mockLLM.SetAskResponse("LLM result")
			// setelah tool execution, ToolReEvaluator gk return tool
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			result, err := ExecuteTools(mockLLM, originalFragment, WithTools(mockTool),
				// gk specify WithMaxAdjustmentAttempts - bakal pake default (5)
				WithToolCallBack(func(tool *ToolChoice, state *SessionState) ToolCallDecision {
					callbackCount++
					if callbackCount == 1 {
						return ToolCallDecision{
							Approved:   true,
							Adjustment: "Adjust",
						}
					}
					return ToolCallDecision{Approved: true}
				}))

			Expect(err).ToNot(HaveOccurred())
			Expect(callbackCount).To(Equal(2))
			Expect(len(result.Status.ToolsCalled)).To(Equal(1))
		})
	})
})

var _ = Describe("ExecuteTools with Compaction", func() {
	var mockLLM *mock.MockOpenAIClient
	var originalFragment Fragment

	BeforeEach(func() {
		mockLLM = mock.NewMockOpenAIClient()
		originalFragment = NewEmptyFragment().
			AddMessage(UserMessageRole, "Task 1").
			AddMessage(AssistantMessageRole, "Done 1")
	})

	Context("WithCompactionThreshold", func() {
		It("gk compact klo threshold disabled (0)", func() {
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "test"}`)

			mockTool := mock.NewMockTool("search", "Search for information")
			mock.SetRunResult(mockTool, "Result")
			mockLLM.SetAskResponse("LLM result")
			mockLLM.SetUsage(100, 100, 1000)
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Usage: openai.Usage{
					TotalTokens:      1000,
					PromptTokens:     100,
					CompletionTokens: 100,
				},
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			result, err := ExecuteTools(mockLLM, originalFragment, WithTools(mockTool),
				WithCompactionThreshold(0),
			)

			Expect(err).ToNot(HaveOccurred())
			Expect(len(result.Messages)).ToNot(Equal(len(originalFragment.Messages)), fmt.Sprintf("result: %+v", result))
			Expect(result.Status.LastUsage.TotalTokens).To(BeNumerically(">", 0))
			Expect(len(result.Messages)).To(Equal(5))
		})

		It("gk compact klo tokens di bawah threshold", func() {
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "test"}`)
			mockTool := mock.NewMockTool("search", "Search for information")
			mock.SetRunResult(mockTool, "Result")
			mockLLM.SetAskResponse("LLM result")
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			// bikin fragment dengan token count rendah
			smallFragment := NewEmptyFragment().
				AddMessage(UserMessageRole, "Hi").
				AddMessage(AssistantMessageRole, "Hello")

			result, err := ExecuteTools(mockLLM, smallFragment, WithTools(mockTool),
				WithCompactionThreshold(100000),
				WithCompactionKeepMessages(2))

			Expect(err).ToNot(HaveOccurred())
			// harusnya gk di-compacted - masih ada messages asli nya
			Expect(len(result.Messages)).To(BeNumerically(">", 2))
		})

		It("compact klo token threshold kelewatan", func() {
			mockTool := mock.NewMockTool("search", "Search for information")

			// tool selection pertama
			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "test"}`)
			mock.SetRunResult(mockTool, "Result")
			mockLLM.SetAskResponse("LLM result")

			// setelah tool execution, gk butuh tools lagi
			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			// bikin fragment besar dengan token count tinggi
			largeFragment := NewEmptyFragment().
				AddMessage(UserMessageRole, "Task 1").
				AddMessage(AssistantMessageRole, "Answer to task 1").
				AddMessage(ToolMessageRole, "Result 1").
				AddMessage(UserMessageRole, "Task 2").
				AddMessage(AssistantMessageRole, "Answer to task 2").
				AddMessage(ToolMessageRole, "Result 2")

			// set usage buat kelewatan threshold
			mockLLM.SetUsage(100, 100, 5000)

			// mock compaction summary response
			summaryFragment := NewEmptyFragment().
				AddMessage(AssistantMessageRole, "Summary of conversation history.")
			mockLLM.AskResponses = append([]Fragment{summaryFragment}, mockLLM.AskResponses...)

			result, err := ExecuteTools(mockLLM, largeFragment, WithTools(mockTool),
				WithCompactionThreshold(1000),
				WithCompactionKeepMessages(1))

			Expect(err).ToNot(HaveOccurred())

			Expect(len(result.Messages)).To(BeNumerically(">", 0))

			Expect(result.Messages[0].Role).To(Equal("system"), fmt.Sprintf("result: %+v", result))
			Expect(result.Messages[0].Content).To(ContainSubstring("compacted"), fmt.Sprintf("result: %+v", result))
			Expect(len(result.Messages)).To(BeNumerically("<", len(largeFragment.Messages)))
		})

		It("tetep simpen parent fragment setelah compaction", func() {
			mockTool := mock.NewMockTool("search", "Search for information")

			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "test"}`)
			mock.SetRunResult(mockTool, "Result")
			mockLLM.SetAskResponse("LLM result")

			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			// bikin fragment dengan parent
			parentFragment := NewEmptyFragment().AddMessage(UserMessageRole, "Parent task")
			largeFragment := NewEmptyFragment().
				AddMessage(UserMessageRole, "Task 1").
				AddMessage(AssistantMessageRole, strings.Repeat("response ", 5000))
			largeFragment.ParentFragment = &parentFragment

			// set usage buat kelewatan threshold
			mockLLM.SetUsage(100, 100, 5000)

			// mock compaction summary response (bisa dipake in-loop dan lagi sebelum final Ask)
			summaryFragment := NewEmptyFragment().
				AddMessage(AssistantMessageRole, "Summary of conversation.")
			mockLLM.AskResponses = append([]Fragment{summaryFragment}, mockLLM.AskResponses...)
			mockLLM.AskResponses = append([]Fragment{summaryFragment}, mockLLM.AskResponses...)

			result, err := ExecuteTools(mockLLM, largeFragment, WithTools(mockTool),
				WithCompactionThreshold(1000),
				WithCompactionKeepMessages(1))

			Expect(err).ToNot(HaveOccurred())
			Expect(result.ParentFragment).ToNot(BeNil())
			Expect(result.ParentFragment.Messages[0].Role).To(Equal(UserMessageRole.String()))
		})

		It("tetep simpen status setelah compaction", func() {
			mockTool := mock.NewMockTool("search", "Search for information")

			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "test"}`)
			mock.SetRunResult(mockTool, "Result")
			mockLLM.SetAskResponse("LLM result")

			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			// bikin fragment dengan status
			largeFragment := NewEmptyFragment().
				AddMessage(UserMessageRole, "Task 1").
				AddMessage(AssistantMessageRole, strings.Repeat("response ", 5000))
			largeFragment.Status = &Status{
				Iterations:   5,
				ReasoningLog: []string{"reasoning1", "reasoning2"},
			}

			// set usage buat kelewatan threshold
			mockLLM.SetUsage(100, 100, 5000)

			// mock compaction summary response (bisa dipake in-loop dan lagi sebelum final Ask)
			summaryFragment := NewEmptyFragment().
				AddMessage(AssistantMessageRole, "Summary of conversation.")
			mockLLM.AskResponses = append([]Fragment{summaryFragment}, mockLLM.AskResponses...)
			mockLLM.AskResponses = append([]Fragment{summaryFragment}, mockLLM.AskResponses...)

			result, err := ExecuteTools(mockLLM, largeFragment, WithTools(mockTool),
				WithCompactionThreshold(1000),
				WithCompactionKeepMessages(1))

			Expect(err).ToNot(HaveOccurred())
			Expect(result.Status).ToNot(BeNil())
			// yang asli ada Iterations: 5; satu tool loop iteration dijalanin, jadi total 6
			Expect(result.Status.Iterations).To(Equal(6))
			Expect(result.Status.ReasoningLog).To(Equal([]string{"reasoning1", "reasoning2"}))
		})

		It("pake rough token estimate klo LastUsage gk diset", func() {
			mockTool := mock.NewMockTool("search", "Search for information")

			mockLLM.AddCreateChatCompletionFunction("search", `{"query": "test"}`)
			mock.SetRunResult(mockTool, "Result")
			mockLLM.SetAskResponse("LLM result")

			mockLLM.SetCreateChatCompletionResponse(openai.ChatCompletionResponse{
				Choices: []openai.ChatCompletionChoice{
					{
						Message: openai.ChatCompletionMessage{
							Role:    AssistantMessageRole.String(),
							Content: "No more tools needed.",
						},
					},
				},
			})

			// fragment besar tanpa LastUsage diset
			largeFragment := NewEmptyFragment().
				AddMessage(UserMessageRole, "Task 1").
				AddMessage(AssistantMessageRole, strings.Repeat("response with lots of content ", 500)).
				AddMessage(ToolMessageRole, "Result 1")

			// mock compaction summary response (bisa dipake in-loop dan lagi sebelum final Ask)
			summaryFragment := NewEmptyFragment().
				AddMessage(AssistantMessageRole, "Summary.")
			mockLLM.AskResponses = append([]Fragment{summaryFragment}, mockLLM.AskResponses...)
			mockLLM.AskResponses = append([]Fragment{summaryFragment}, mockLLM.AskResponses...)

			result, err := ExecuteTools(mockLLM, largeFragment, WithTools(mockTool),
				WithCompactionThreshold(1000),
				WithCompactionKeepMessages(1))

			Expect(err).ToNot(HaveOccurred())
			// harusnya udah di-compacted berdasarkan rough estimate
			if len(result.Messages) > 0 {
				Expect(result.Messages[0].Role).To(Equal("system"))
			}
		})
	})
})
