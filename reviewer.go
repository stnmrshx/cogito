package cogito

import (
	"errors"
	"fmt"

	"github.com/stnmrshx/cogito/prompt"
	"github.com/stnmrshx/xlog"
)

// ContentReview nyempurnain LLM response sampe hitungan iterasi fix atau si LLM gk nemu gap lagi
func ContentReview(llm LLM, originalFragment Fragment, opts ...Option) (Fragment, error) {
	o := defaultOptions()
	o.Apply(opts...)

	gaps := []string{}

	f := originalFragment

	refinedMessage := ""
	// Loop refinement iteratif
	for i := range o.maxIterations {
		var err error
		originalFragment.Status.Iterations = i + 1

		xlog.Debug("Refined message", "refinedMessage", refinedMessage, "iteration", i+1)

		if len(o.tools) > 0 {
			f, err = ExecuteTools(llm, f, append([]Option{WithGaps(gaps...)}, opts...)...)
			if err != nil && !errors.Is(err, ErrNoToolSelected) {
				return Fragment{}, fmt.Errorf("failed to execute tools in iteration %d: %w", i+1, err)
			}

			originalFragment.Status.ToolsCalled = f.Status.ToolsCalled
			originalFragment.Status.ToolResults = f.Status.ToolResults
			originalFragment.Status.Plans = f.Status.Plans
		}

		// Analisa knowledge gaps
		gaps, err = ExtractKnowledgeGaps(llm, f, opts...)
		if err != nil {
			return Fragment{}, fmt.Errorf("failed to analyze gaps in iteration %d: %w", i+1, err)
		}

		// Gk ada gap, we're done
		if len(gaps) == 0 {
			xlog.Debug("No gaps found, stop!")
			break
		}

		xlog.Debug("Knowledge gaps identified", "iteration", i+1, "gaps", gaps)

		// Generate konten yang lebih baik berdasarkan gap
		improvedContent, err := improveContent(llm, f, refinedMessage, gaps, o)
		if err != nil {
			return Fragment{}, fmt.Errorf("failed to improve content in iteration %d: %w", i+1, err)
		}
		refinedMessage = improvedContent.LastMessage().Content
		o.statusCallback(improvedContent.LastMessage().Content)
		xlog.Debug("Improved content generated", "iteration", i+1)
	}

	return originalFragment.AddMessage(AssistantMessageRole, refinedMessage), nil
}

func improveContent(llm LLM, f Fragment, refinedMessage string, gaps []string, o *Options) (Fragment, error) {
	prompter := o.prompts.GetPrompt(prompt.ContentImproverType)

	renderOptions := struct {
		Context           string
		AdditionalContext string
		Gaps              []string
		RefinedMessage    string
	}{
		Context:        f.String(),
		Gaps:           gaps,
		RefinedMessage: refinedMessage,
	}

	if f.ParentFragment != nil {
		if o.deepContext {
			renderOptions.AdditionalContext = f.ParentFragment.AllFragmentsStrings()
		} else {
			renderOptions.AdditionalContext = f.ParentFragment.String()
		}
	}

	p, err := prompter.Render(renderOptions)
	if err != nil {
		return Fragment{}, fmt.Errorf("failed to render content improver prompt: %w", err)
	}

	newFragment := NewEmptyFragment().
		AddMessage("user", p)

	xlog.Debug("Improving content", "prompt", p)

	newFragment.ParentFragment = f.ParentFragment

	return llm.Ask(o.context, newFragment)
}
