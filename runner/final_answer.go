package runner

import (
	"encoding/json"
	"strings"
)

func harnessFinalAnswer(harness, line string) (string, bool) {
	var event struct {
		Event  string `json:"event"`
		Type   string `json:"type"`
		Result any    `json:"result"`
		Item   struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"item"`
	}
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		return "", false
	}
	result, _ := event.Result.(string)
	nested, isNested := event.Result.(map[string]any)
	switch {
	case (harness == HarnessClaude || harness == HarnessAgy) && event.Type == "result" && result != "":
		return result, true
	case harness == HarnessAgy && event.Event == "result" && isNested:
		answer := strings.TrimSpace(extractTextFromAny(nested))
		return answer, answer != ""
	case harness == HarnessCodex && event.Type == "item.completed" && event.Item.Type == "agent_message" && event.Item.Text != "":
		return event.Item.Text, true
	}
	return "", false
}

func plainOutputLine(line string) (text string, isEvent, keep bool) {
	var event struct {
		Type    string          `json:"type"`
		Message json.RawMessage `json:"message"`
		Error   struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(line), &event); err != nil || event.Type == "" {
		return line, false, true
	}
	switch event.Type {
	case "error":
		var message string
		if err := json.Unmarshal(event.Message, &message); err != nil {
			message = event.Error.Message
		}
		return message, true, message != ""
	case "turn.failed":
		return event.Error.Message, true, event.Error.Message != ""
	}
	return "", true, false
}
