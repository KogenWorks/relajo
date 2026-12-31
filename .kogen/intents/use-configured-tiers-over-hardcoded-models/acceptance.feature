@configured-tiers
Feature: Models come from configured tiers
  # model: none — model selection is a single read of configuration and usage readings, with no new state or ordering

  Scenario: Launching without a model uses the cheap tier on an account with remaining usage
    Given two claude accounts and a cheap claude tier with model "my-cheap-model"
    And the preferred claude account has no usage left
    When I start a claude session without naming a model
    Then claude ran model "my-cheap-model" on the second account

  Scenario: Reviewing without a model uses the cheap tier on an account with remaining usage
    Given two claude accounts and a cheap claude tier with model "my-cheap-model"
    And the preferred claude account has no usage left
    And a job done by a codex worker
    When I review the job with claude without naming a model
    Then claude ran model "my-cheap-model" on the second account

  Scenario: Launching without a model and without a configured tier fails clearly
    Given no tiers are configured
    When I start a claude session without naming a model
    Then it fails saying no model is configured and no harness runs

  Scenario: Reviewing without a model and without a configured tier fails clearly
    Given no tiers are configured
    And a job done by a codex worker
    When I review the job with claude without naming a model
    Then it fails saying no model is configured and no harness runs

  Scenario: Spawning with a custom tier resolves to its model
    Given a custom tier "deep-work" with model "my-custom-model"
    When I call the spawn tool with tier "deep-work"
    Then a job is queued that starts claude with model "my-custom-model"

  Scenario: Spawning with an unknown tier is refused
    Given a custom tier "deep-work" with model "my-custom-model"
    When I call the spawn tool with tier "no-such-tier"
    Then the spawn tool refuses the unknown tier "no-such-tier" and queues no job
