# model: none — account environment is resolved once per launch and adds no state, ordering or concurrency
Feature: Account env commands without a home override

  Scenario: static env without home is injected and the config directory is left alone
    Given a claude account "keyed" with static variable "ACCOUNT_TOKEN" set to "static-secret" and no home
    When the account's queued job is run by the service
    Then the account job finished
    And the account job saw "ACCOUNT_TOKEN" as "static-secret"
    And the account job saw no "CLAUDE_CONFIG_DIR"

  Scenario: env_command without home is injected and the config directory is left alone
    Given a claude account "minted" with an env_command printing "ACCOUNT_TOKEN=minted-secret" and no home
    When the account's queued job is run by the service
    Then the account job finished
    And the account job saw "ACCOUNT_TOKEN" as "minted-secret"
    And the account job saw no "CLAUDE_CONFIG_DIR"

  Scenario: home is still applied together with env and env_command
    Given a claude account "both" with a home, static variable "STATIC_TOKEN" set to "static-secret" and an env_command printing "MINTED_TOKEN=minted-secret"
    When the account's queued job is run by the service
    Then the account job finished
    And the account job saw "STATIC_TOKEN" as "static-secret"
    And the account job saw "MINTED_TOKEN" as "minted-secret"
    And the account job saw the account home as "CLAUDE_CONFIG_DIR"

  Scenario: a failing env_command fails the queued job without launching it
    Given a claude account "broken" with an env_command that prints "vault is locked" to stderr and exits 3
    When the account's queued job is run by the service
    Then the account job failed naming "env_command" and "vault is locked"
    And the account job was never launched

  Scenario: a foreground start gets the account variables
    Given a claude account "minted" with an env_command printing "ACCOUNT_TOKEN=minted-secret" and no home
    When claude is started in the foreground for that account
    Then the foreground start succeeded
    And the account job saw "ACCOUNT_TOKEN" as "minted-secret"
    And the account job saw no "CLAUDE_CONFIG_DIR"

  Scenario: a failing env_command stops a foreground start
    Given a claude account "broken" with an env_command that prints "vault is locked" to stderr and exits 3
    When claude is started in the foreground for that account
    Then the foreground start failed naming "env_command" and "vault is locked"
    And the account job was never launched
