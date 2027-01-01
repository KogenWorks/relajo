# model: none — tools/list is a stateless serialization of static schemas with no ordering or concurrency
# The "tests pass" half of Acceptance 2 is not a scenario: it is the configured `go test` check, which scenarios must not call.
@adopt-relajo-mcp-schema-diet
Feature: Trim relajo MCP tool schemas

  Scenario: Every tool schema is valid, trimmed and keeps its parameters, enum and validation rules
    Given a relajo MCP client with the tiers cheap and deep
    When the schema client initializes and lists the tools
    Then each of the 8 tools has exactly its trimmed input schema

  Scenario: Calls to every tool still work and invalid calls are still refused
    Given a relajo MCP client with the tiers cheap and deep
    When the schema client calls every tool with arguments from its schema
    Then every schema client call succeeds
    And the schema client gets a refusal for each broken validation rule
