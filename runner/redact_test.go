package runner

import (
	"strings"
	"testing"
)

func TestRedactSecretsRedactsOnlyWholeSecretKeys(t *testing.T) {
	sampleKey := strings.Join([]string{"sk", strings.Repeat("a1b2", 5)}, "-")
	cases := []struct {
		name string
		text string
		want string
	}{
		{name: "task notice", text: "<task-notification>", want: "<task-notification>"},
		{name: "key alone", text: sampleKey, want: "[REDACTED]"},
		{name: "key after equals", text: "OPENAI=" + sampleKey, want: "OPENAI=[REDACTED]"},
		{name: "key beside task notice", text: "task-notification " + sampleKey, want: "task-notification [REDACTED]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RedactSecrets(tc.text); got != tc.want {
				t.Fatalf("RedactSecrets() got %q, want %q", got, tc.want)
			}
		})
	}
}
