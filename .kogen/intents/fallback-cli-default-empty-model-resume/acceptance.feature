Feature: Resume a session with no stored model on the harness CLI default

  Scenario: Headless claude resume without a matching cheap tier
    Given fallback-cli-default-empty-model-resume: a "claude" session with no stored model and a cheap tier only for "codex"
    When fallback-cli-default-empty-model-resume: I resume that session with the message "carry on"
    Then fallback-cli-default-empty-model-resume: "claude" is resumed once with "carry on" and no model

  Scenario: Headless codex resume without a matching cheap tier
    Given fallback-cli-default-empty-model-resume: a "codex" session with no stored model and a cheap tier only for "claude"
    When fallback-cli-default-empty-model-resume: I resume that session with the message "carry on"
    Then fallback-cli-default-empty-model-resume: "codex" is resumed once with "carry on" and no model

  Scenario: A --then-notify wake resumes a session with no stored model
    Given fallback-cli-default-empty-model-resume: a "claude" session with no stored model and a cheap tier only for "codex"
    And fallback-cli-default-empty-model-resume: a handoff sent with --then-notify naming that session
    When fallback-cli-default-empty-model-resume: the handoff is marked done
    Then fallback-cli-default-empty-model-resume: "claude" is resumed once with "Handoff" and no model
