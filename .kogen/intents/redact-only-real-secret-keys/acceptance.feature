# model: none — redaction is a pure function of one string; no state, order or concurrency
# Acceptance 3 is not a scenario: it constrains the files of the change, not what the product does; the sample key is joined from parts at run time.
Feature: Redact only real secret keys

  Scenario: The word task-notification stays intact in session output
    Given redact-only-real-secret-keys: a claude session
    When redact-only-real-secret-keys: the user submits a task notice question holding a real API key
    Then redact-only-real-secret-keys: the session output shows the word task-notification unchanged

  Scenario: A real API key in the same text is still redacted
    Given redact-only-real-secret-keys: a claude session
    When redact-only-real-secret-keys: the user submits a task notice question holding a real API key
    Then redact-only-real-secret-keys: the session output shows the API key as [REDACTED]
