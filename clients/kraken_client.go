package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/stnmrshx/cogito"
	"github.com/sashabaranov/go-openai"
)

// Pastikan KrakENClient itu implement cogito.LLM pas compile time.
var _ cogito.LLM = (*KrakENClient)(nil)

// KrakENClient itu LLM client buat API yang compatible sama KrakEN. Dia pake format request yang sama kaya OpenAI tapi parse tambahan field "reasoning" di response JSON (di choices[].message) terus map ke LLMReply.ReasoningContent.
type KrakENClient struct {
	model   string
	baseURL string
	apiKey  string
	grammar string
	client  *http.Client
}

// NewKrakENLLM nge-create KrakEN client baru pake constructor signature yang sama kaya NewOpenAILLM. baseURL itu API base-nya (contohnya "http://localhost:8080/v1").
func NewKrakENLLM(model, apiKey, baseURL string) *KrakENClient {
	return &KrakENClient{
		model:   model,
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		client:  http.DefaultClient,
	}
}

// SetGrammar nge-set GBNF grammar string yang constrain output-nya model.
// kalo udah diset, grammar-nya bakal diinclude di request body yang dikirim ke KrakEN.
func (llm *KrakENClient) SetGrammar(grammar string) {
	llm.grammar = grammar
}

// KRAKENRequestWithGrammar wrap OpenAI request pake field grammar nya KrakEN.
type KRAKENRequestWithGrammar struct {
	openai.ChatCompletionRequest
	Grammar string `json:"grammar,omitempty"`
}

// KRAKENCompletionMessage extend OpenAI message pake field "reasoning" nya KrakEN.
type KRAKENCompletionMessage struct {
	openai.ChatCompletionMessage
	Reasoning string `json:"reasoning,omitempty"`
}

type KRAKENCompletionChoice struct {
	Index        int                      `json:"index"`
	Message      KRAKENCompletionMessage `json:"message"`
	FinishReason openai.FinishReason      `json:"finish_reason"`
}

type KRAKENChatCompletionResponse struct {
	ID      string                    `json:"id"`
	Object  string                    `json:"object"`
	Created int64                     `json:"created"`
	Model   string                    `json:"model"`
	Choices []KRAKENCompletionChoice `json:"choices"`
	Usage   openai.Usage              `json:"usage"`
}

// UnmarshalJSON itu override unmarshaler yang inherited jadi kita bisa capture custom fields.
func (m *KRAKENCompletionMessage) UnmarshalJSON(data []byte) error {
	// 1. Unmarshal semua standard fields pake unmarshaler dari embedded struct
	if err := json.Unmarshal(data, &m.ChatCompletionMessage); err != nil {
		return err
	}

	// 2. Unmarshal custom field nya KrakEN pake temporary anonymous struct
	var extra struct {
		Reasoning string `json:"reasoning"`
	}
	if err := json.Unmarshal(data, &extra); err != nil {
		return err
	}

	// 3. Assign reasoning yang udah di-capture
	m.Reasoning = extra.Reasoning

	return nil
}

// CreateChatCompletion kirim request chat completion dan parse response-nya,
// termasuk optional field "reasoning" dari KrakEN, ke LLMReply.ReasoningContent.
func (llm *KrakENClient) CreateChatCompletion(ctx context.Context, request openai.ChatCompletionRequest) (cogito.LLMReply, cogito.LLMUsage, error) {
	request.Model = llm.model

	var body []byte
	var err error
	if llm.grammar != "" {
		body, err = json.Marshal(KRAKENRequestWithGrammar{
			ChatCompletionRequest: request,
			Grammar:               llm.grammar,
		})
	} else {
		body, err = json.Marshal(request)
	}
	if err != nil {
		return cogito.LLMReply{}, cogito.LLMUsage{}, fmt.Errorf("kraken: marshal request: %w", err)
	}

	url := llm.baseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return cogito.LLMReply{}, cogito.LLMUsage{}, fmt.Errorf("kraken: new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if llm.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+llm.apiKey)
	}

	resp, err := llm.client.Do(req)
	if err != nil {
		return cogito.LLMReply{}, cogito.LLMUsage{}, fmt.Errorf("kraken: request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return cogito.LLMReply{}, cogito.LLMUsage{}, fmt.Errorf("kraken: read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		var errRes openai.ErrorResponse
		if json.Unmarshal(respBody, &errRes) == nil && errRes.Error != nil {
			return cogito.LLMReply{}, cogito.LLMUsage{}, errRes.Error
		}
		return cogito.LLMReply{}, cogito.LLMUsage{}, &openai.RequestError{
			HTTPStatus:     resp.Status,
			HTTPStatusCode: resp.StatusCode,
			Err:            fmt.Errorf("kraken: %s", string(respBody)),
			Body:           respBody,
		}
	}

	var localResp KRAKENChatCompletionResponse
	if err := json.Unmarshal(respBody, &localResp); err != nil {
		return cogito.LLMReply{}, cogito.LLMUsage{}, fmt.Errorf("kraken: unmarshal response: %w", err)
	}

	if len(localResp.Choices) == 0 {
		return cogito.LLMReply{}, cogito.LLMUsage{}, fmt.Errorf("kraken: no choices in response")
	}

	choice := localResp.Choices[0]
	msg := choice.Message
	reasoning := msg.Reasoning
	if reasoning == "" {
		reasoning = msg.ReasoningContent
	}

	// Build standard OpenAI response biar sisanya di cogito works tanpa ubah-ubah.
	response := openai.ChatCompletionResponse{
		ID:      localResp.ID,
		Object:  localResp.Object,
		Created: localResp.Created,
		Model:   localResp.Model,
		Choices: []openai.ChatCompletionChoice{
			{
				Index:        choice.Index,
				Message:      msg.ChatCompletionMessage,
				FinishReason: choice.FinishReason,
			},
		},
		Usage: localResp.Usage,
	}
	// Pastikan ReasoningContent udah diset buat downstream (contohnya tools.go).
	response.Choices[0].Message.ReasoningContent = reasoning

	usage := cogito.LLMUsage{
		PromptTokens:     localResp.Usage.PromptTokens,
		CompletionTokens: localResp.Usage.CompletionTokens,
		TotalTokens:      localResp.Usage.TotalTokens,
	}

	return cogito.LLMReply{
		ChatCompletionResponse: response,
		ReasoningContent:       reasoning,
	}, usage, nil
}

// Ask prompt LLM pake messages yang dikirim dan return Fragment
// yang isinya response-nya. Pake CreateChatCompletion jadi reasoning-nya tetap preserved.
// Status.LastUsage di Fragment di-update sama token usage-nya.
func (llm *KrakENClient) Ask(ctx context.Context, f cogito.Fragment) (cogito.Fragment, error) {
	messages := f.GetMessages()
	request := openai.ChatCompletionRequest{
		Model:    llm.model,
		Messages: messages,
	}
	reply, usage, err := llm.CreateChatCompletion(ctx, request)
	if err != nil {
		return cogito.Fragment{}, err
	}
	if len(reply.ChatCompletionResponse.Choices) == 0 {
		return cogito.Fragment{}, fmt.Errorf("kraken: no choices in response")
	}
	result := cogito.Fragment{
		Messages:       append(f.Messages, reply.ChatCompletionResponse.Choices[0].Message),
		ParentFragment: &f,
		Status:         f.Status,
	}
	if result.Status == nil {
		result.Status = &cogito.Status{}
	}
	result.Status.LastUsage = usage
	return result, nil
}
