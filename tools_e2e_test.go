package cogito_test

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	. "github.com/stnmrshx/cogito"
	"github.com/stnmrshx/cogito/clients"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type SearchTool struct {
	searchedQuery string
	results       []string
	status        *ToolStatus
}

func (s *SearchTool) Status() *ToolStatus {
	if s.status == nil {
		s.status = &ToolStatus{}
	}
	return s.status
}

type SearchArgs struct {
	Query string `json:"query"`
}

func (s *SearchTool) Run(args SearchArgs) (string, any, error) {

	s.searchedQuery = args.Query
	// hasil search yang udah dimock nih
	searchResult := struct {
		Results []string `json:"results"`
	}{
		Results: []string{
			"Today, prime minister of UK declared war to Italy",
			"Italy is about to prepare to war against UK",
			"Skynet has launched, and after 1 year we are assisting already at first glimpse of rebellion",
			"AI is taking over humanity, humanity is loosing faith",
			"Humanity is trying to find refuge over other planets after AI war I",
		},
	}

	if len(s.results) > 0 {
		searchResult.Results = s.results
	}

	b, err := json.Marshal(searchResult)
	if err != nil {
		return "", nil, err
	}
	return string(b), searchResult, nil
}

// nyambungin SearchTool jadi ToolDefinition yaa

var _ = Describe("Tool execution", Label("e2e"), func() {
	Context("Using user-defined tools", func() {
		It("gk pake tool klo emang gk butuh banget", func() {
			defaultLLM := clients.NewOpenAILLM(defaultModel, "", apiEndpoint)
			conv := NewEmptyFragment().AddMessage("user", "Hi! How are you doing today?")
			searchTool := &SearchTool{}
			f, err := ExecuteTools(defaultLLM, conv, EnableToolReasoner, WithTools(
				NewToolDefinition(
					searchTool,
					SearchArgs{},
					"search",
					"A search engine to find information about a topic",
				),
			))
			Expect(err).To(HaveOccurred())
			Expect(errors.Is(err, ErrNoToolSelected)).To(BeTrue())
			Expect(f.Status.Iterations).To(Equal(0))
			Expect(f.Status.ToolsCalled).To(HaveLen(0))
			Expect(searchTool.searchedQuery).To(BeEmpty())

			Expect(f.LastMessage().Role).To(Equal(AssistantMessageRole.String()))
			Expect(f.LastMessage().Content).To(ContainSubstring("good"))
		})

		It("bisa banget pilih search tool buat nyari info berita terbaru, terus kasih summary dengan ToolReasoner aktif", func() {
			defaultLLM := clients.NewOpenAILLM(defaultModel, "", apiEndpoint)
			conv := NewEmptyFragment().AddMessage("user", "What are the latest news today?")
			searchTool := &SearchTool{}
			f, err := ExecuteTools(defaultLLM, conv, EnableToolReasoner, WithTools(
				NewToolDefinition(
					searchTool,
					SearchArgs{},
					"search",
					"A search engine to find information about a topic",
				),
			))
			Expect(err).ToNot(HaveOccurred())
			Expect(f.Status.Iterations).To(Equal(1))
			Expect(f.Status.ToolsCalled).To(HaveLen(1))
			Expect(f.Status.ToolsCalled[0].Tool().Function.Name).To(Equal("search"))
			Expect(searchTool.searchedQuery).ToNot(BeEmpty())
		})

		It("bisa banget pilih search tool buat nyari info berita terbaru, terus kasih summary", func() {
			defaultLLM := clients.NewOpenAILLM(defaultModel, "", apiEndpoint)
			conv := NewEmptyFragment().AddMessage("user", "What are the latest news today?")
			searchTool := &SearchTool{}
			f, err := ExecuteTools(defaultLLM, conv, WithTools(
				NewToolDefinition(
					searchTool,
					SearchArgs{},
					"search",
					"A search engine to find information about a topic",
				),
			))
			Expect(err).ToNot(HaveOccurred())
			Expect(f.Status.Iterations).To(Equal(1))
			Expect(f.Status.ToolsCalled).To(HaveLen(1))
			Expect(f.Status.ToolsCalled[0].Tool().Function.Name).To(Equal("search"))
			Expect(searchTool.searchedQuery).ToNot(BeEmpty())
		})

		It("pake tool dari MCP servers", func() {
			defaultLLM := clients.NewOpenAILLM(defaultModel, "", apiEndpoint)
			conv := NewEmptyFragment().AddMessage("user", "What's the weather in san francisco?")

			command := exec.Command("docker", "run", "-i", "--rm",
				"ghcr.io/stnmrshx/mcps/weather:master")

			transport := &mcp.CommandTransport{
				Command: command,
			}
			// bikin client baru, gk pake features apa-apa.
			client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v1.0.0"}, nil)
			mcpSession, err := client.Connect(context.Background(), transport, nil)
			Expect(err).ToNot(HaveOccurred())

			f, err := ExecuteTools(defaultLLM, conv, WithMCPs(mcpSession))
			Expect(err).ToNot(HaveOccurred())

			Expect(f.Status.Iterations).To(Equal(1))
			Expect(f.Status.ToolsCalled).To(HaveLen(1))
			Expect(f.Status.ToolsCalled[0].Tool().Function.Name).To(Equal("get_weather"))
		})

		It("pake autoplan buat ngejalanin tugas kompleks dengan multiple steps", func() {
			defaultLLM := clients.NewOpenAILLM(defaultModel, "", apiEndpoint)
			searchTool := &SearchTool{
				results: []string{
					"Isaac Asimov was a prolific science fiction writer and biochemist.",
					"He was born on January 2, 1920, in Petrovichi, Russia.",
					"Asimov is best known for his Foundation series and Robot series.",
				},
			}

			// tugas kompleks yang bikin planning ter-trigger
			conv := NewEmptyFragment().AddMessage("user", "I need you to search for information about Isaac Asimov's life, his major works, and then his contributions to science fiction.")

			f, err := ExecuteTools(defaultLLM, conv, EnableAutoPlan,
				WithTools(
					NewToolDefinition(
						searchTool,
						SearchArgs{},
						"search",
						"A search engine to find information about a topic",
					),
				),
				WithMaxAttempts(1),
				WithIterations(1))
			Expect(err).ToNot(HaveOccurred())

			// cek toolsnya udah dipanggil (planning udah jalan)
			Expect(len(f.Status.ToolsCalled)).To(BeNumerically(">", 1))
			Expect(f.Status.ToolsCalled[0].Tool().Function.Name).To(Equal("search"))

			// minimal ada 1 iteration yang jalan
			Expect(f.Status.Iterations).To(BeNumerically(">", 0))
			Expect(f.Status.Plans).To(HaveLen(1))
			Expect(len(f.Messages)).To(BeNumerically(">", 2))
		})
	})
})
