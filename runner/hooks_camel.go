package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

const (
	camelDecisionAllow    = "allow"
	camelDecisionDeny     = "deny"
	camelDecisionContinue = "continue"
)

type camelToolCall struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

type camelSystemMessage struct {
	SystemMessage string `json:"systemMessage"`
}

type camelInjectedStep struct {
	SystemMessage camelSystemMessage `json:"systemMessage"`
}

type camelPreInvocationResponse struct {
	InjectSteps         []camelInjectedStep `json:"injectSteps"`
	TerminationBehavior string              `json:"terminationBehavior"`
}

type camelStopResponse struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

func (in *HookInput) UnmarshalJSON(data []byte) error {
	type snakeCaseInput HookInput
	var payload struct {
		snakeCaseInput
		ConversationID string         `json:"conversationId"`
		RootID         string         `json:"rootConversationId"`
		HookEventName  string         `json:"hookEventName"`
		ToolCall       *camelToolCall `json:"toolCall"`
		TranscriptPath string         `json:"transcriptPath"`
		ModelName      string         `json:"modelName"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return err
	}
	*in = HookInput(payload.snakeCaseInput)
	if payload.ConversationID == "" {
		return nil
	}
	in.CamelCase = true
	in.SessionID = payload.ConversationID
	in.ConversationID = payload.ConversationID
	in.RootConversationID = payload.RootID
	in.HookEventName = payload.HookEventName
	in.TranscriptPath = payload.TranscriptPath
	in.Model = payload.ModelName
	in.Harness = HarnessAgy
	if payload.ToolCall != nil {
		in.ToolName = payload.ToolCall.Name
		in.ToolInput = payload.ToolCall.Args
	}
	return nil
}

func injectedSteps(sections []string) []camelInjectedStep {
	steps := make([]camelInjectedStep, 0, len(sections))
	for _, section := range sections {
		steps = append(steps, camelInjectedStep{SystemMessage: camelSystemMessage{SystemMessage: section}})
	}
	return steps
}

func HandleCamelPreInvocation(ctx context.Context, store *Store, cfg Config, extractor CommitmentExtractor, in HookInput, envSession string) ([]byte, error) {
	sections, err := takePreTurnSections(ctx, store, cfg, extractor, in, envSession)
	if err != nil {
		return nil, err
	}
	if len(sections) == 0 {
		return json.Marshal(struct{}{})
	}
	return json.Marshal(camelPreInvocationResponse{InjectSteps: injectedSteps(sections)})
}

func HandleCamelStop(ctx context.Context, store *Store, cfg Config, extractor CommitmentExtractor, in HookInput, envSession string) ([]byte, error) {
	summary, err := stopSummary(ctx, store, in, in.EffectiveSessionID(envSession))
	if err != nil {
		return nil, err
	}
	sections, err := takePreTurnSections(ctx, store, cfg, extractor, in, envSession)
	if err != nil {
		return nil, err
	}
	response := camelStopResponse{Decision: camelDecisionAllow, Reason: summary}
	if len(sections) > 0 {
		response.Decision = camelDecisionContinue
		response.Reason = strings.Join(append([]string{summary}, sections...), "\n\n")
	}
	return json.Marshal(response)
}

func stopSummary(ctx context.Context, store *Store, in HookInput, sessionID string) (string, error) {
	sess, err := store.GetSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	transcriptPath := in.TranscriptPath
	if transcriptPath == "" {
		transcriptPath = sess.Transcript
	}
	slice := ""
	if transcriptPath != "" {
		slice, _, err = ReadTranscriptFromOffset(transcriptPath, sess.SummaryOffset)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	result, err := LocalSummarizer{}.Summarize(ctx, SummarizeRequest{
		Harness:         sess.Harness,
		PreviousSummary: sess.Summary,
		TranscriptSlice: slice,
	})
	if err != nil {
		return "", err
	}
	lines := []string{fmt.Sprintf("Stop summary for session %s:", sess.ID), result.Summary}
	jobID, err := store.FindJobForSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	if jobID != "" {
		job, err := store.GetJob(ctx, jobID)
		if err != nil {
			return "", err
		}
		if job.CheckStatus != "" {
			lines = append(lines, "Checks: "+job.CheckStatus)
		}
	}
	return strings.Join(lines, "\n"), nil
}
