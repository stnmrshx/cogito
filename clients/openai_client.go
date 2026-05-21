package clients

import (
	"context"

	"github.com/stnmrshx/cogito"
	"github.com/sashabaranov/go-openai"
)

var _ cogito.LLM = (*OpenAIClient)(nil)

type OpenAIClient struct {
	model  string
	client *openai.Client
}

func NewOpenAILLM(model, apiKey, baseURL string) *OpenAIClient {
	client := openaiClient(apiKey, baseURL)

	return &OpenAIClient{
		model:  model,
		client: client,
	}
}

// Ask nge-prompt ke LLM dengan messages yang diberikan
// dan return Fragment berisi response.
// Metode Fragment.GetMessages() otomatis handle force-text-reply
pas tool calls ada di conversation history.
// Status Fragment's LastUsage di-update pake token usage.
func (llm *OpenAIClient) Ask(ctx context.Context, f cogito.Fragment) (cogito.Fragment, error) {
	// Pake Fragment.GetMessages() yang otomatis nambahin force-text-reply
	// pas system message tool calls terdeteksi di conversation
	messages := f.GetMessages()

	resp, err := llm.client.CreateChatCompletion(
		ctx,
		openai.ChatCompletionRequest{
			Model:    llm.model,
			Messages: messages,
		},
	)

	if err != nil {
		return cogito.Fragment{}, err
	}

	if len(resp.Choices) > 0 {
		usage := cogito.LLMUsage{
			PromptTokens:     resp.Usage.PromptTokens,
			CompletionTokens: resp.Usage.CompletionTokens,
			TotalTokens:      resp.Usage.TotalTokens,
		}
		result := cogito.Fragment{
			Messages:       append(f.Messages, resp.Choices[0].Message),
			ParentFragment: &f,
			Status:         f.Status,
		}
		if result.Status == nil {
			result.Status = &cogito.Status{}
		}
		result.Status.LastUsage = usage
		return result, nil
	}

	return cogito.Fragment{}, nil
}
func (llm *OpenAIClient) CreateChatCompletion(ctx context.Context, request openai.ChatCompletionRequest) (cogito.LLMReply, cogito.LLMUsage, error) {
	request.Model = llm.model
	response, err := llm.client.CreateChatCompletion(ctx, request)
	if err != nil {
		return cogito.LLMReply{}, cogito.LLMUsage{}, err
	}

	usage := cogito.LLMUsage{
		PromptTokens:     response.Usage.PromptTokens,
		CompletionTokens: response.Usage.CompletionTokens,
		TotalTokens:      response.Usage.TotalTokens,
	}

	return cogito.LLMReply{
		ChatCompletionResponse: response,
		ReasoningContent:       response.Choices[0].Message.ReasoningContent,
	}, usage, nil
}

// NewOpenAService bikin instance OpenAI service baru
func openaiClient(apiKey string, baseURL string) *openai.Client {
	config := openai.DefaultConfig(apiKey)
	if baseURL != "" {
		config.BaseURL = baseURL
	}

	return openai.NewClientWithConfig(config)
}
