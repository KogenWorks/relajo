package runner

import "encoding/json"

func harnessFinalAnswer(harness, line string) (string, bool) {
	var event struct {
		Type   string `json:"type"`
		Result string `json:"result"`
		Item   struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"item"`
	}
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		return "", false
	}
	switch {
	case harness == HarnessClaude && event.Type == "result" && event.Result != "":
		return event.Result, true
	case harness == HarnessCodex && event.Type == "item.completed" && event.Item.Type == "agent_message" && event.Item.Text != "":
		return event.Item.Text, true
	}
	return "", false
}
