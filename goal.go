package cogito

import (
	"fmt"

	"github.com/stnmrshx/cogito/prompt"
	"github.com/stnmrshx/cogito/structures"
	"github.com/stnmrshx/xlog"
)

// ExtractGoal itu nyari goal dari conversation
func ExtractGoal(llm LLM, f Fragment, opts ...Option) (*structures.Goal, error) {
	o := defaultOptions()
	o.Apply(opts...)

	// Pertama kita tanya LLM kalau ada goal dari conversation
	prompter := o.prompts.GetPrompt(prompt.PromptIdentifyGoalType)

	goalIdentifierOptions := struct {
		Context           string
		AdditionalContext string
	}{
		Context: f.String(),
	}
	if o.deepContext && f.ParentFragment != nil {
		goalIdentifierOptions.AdditionalContext = f.ParentFragment.AllFragmentsStrings()
	}

	prompt, err := prompter.Render(goalIdentifierOptions)
	if err != nil {
		return nil, fmt.Errorf("failed to render tool reasoner prompt: %w", err)
	}

	goalConv := NewEmptyFragment().AddMessage("user", prompt)

	reasoningGoal, err := llm.Ask(o.context, goalConv)
	if err != nil {
		return nil, fmt.Errorf("failed to ask LLM for goal identification: %w", err)
	}

	identifiedGoal := reasoningGoal.LastMessage()

	structure, goal := structures.StructureGoal()

	goalConv = NewEmptyFragment().AddMessage("user", identifiedGoal.Content)

	err = goalConv.ExtractStructure(o.context, llm, structure)
	if err != nil {
		return nil, fmt.Errorf("failed to extract boolean structure: %w", err)
	}

	return goal, nil
}

// IsGoalAchieved ngecek apakah goal udah tercapai
func IsGoalAchieved(llm LLM, f Fragment, goal *structures.Goal, opts ...Option) (*structures.Boolean, error) {
	o := defaultOptions()
	o.Apply(opts...)

	// Pertama kita tanya LLM kalau ada goal dari conversation
	prompter := o.prompts.GetPrompt(prompt.PromptGoalAchievedType)

	goalAchievedOpts := struct {
		Context              string
		AdditionalContext    string
		Goal                 string
		FeedbackConversation string
	}{
		Context: f.String(),
	}
	if goal != nil {
		goalAchievedOpts.Goal = goal.Goal
	}
	if o.deepContext && f.ParentFragment != nil {
		goalAchievedOpts.AdditionalContext = f.ParentFragment.AllFragmentsStrings()
	}
	var feedbackConv *Fragment
	if o.feedbackCallback != nil {
		feedbackConv = o.feedbackCallback()
		goalAchievedOpts.FeedbackConversation = feedbackConv.String()
	}

	prompt, err := prompter.Render(goalAchievedOpts)
	if err != nil {
		return nil, fmt.Errorf("failed to render tool reasoner prompt: %w", err)
	}

	multimedias := []Multimedia{}
	if feedbackConv != nil {
		multimedias = feedbackConv.Multimedia
	}
	goalAchievedConv := NewEmptyFragment().AddMessage("user", prompt, multimedias...)

	reasoningGoal, err := llm.Ask(o.context, goalAchievedConv)
	if err != nil {
		return nil, fmt.Errorf("failed to ask LLM for goal identification: %w", err)
	}

	boolConv := NewEmptyFragment().AddMessage("user", reasoningGoal.LastMessage().Content)

	xlog.Debug("Ngecek apakah goal tercapai di conversation sekarang", "reasoning", reasoningGoal.LastMessage().Content)

	/// XXX: ExtractBoolean itu cukup brittle
	return ExtractBoolean(llm, boolConv, opts...)
}
