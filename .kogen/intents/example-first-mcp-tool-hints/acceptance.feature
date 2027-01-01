# model: none — static MCP tool description text has no state, order, or concurrency
@example-first-mcp-tool-hints
Feature: Example-first MCP tool hints

  Scenario: tools/list includes 1-line usage examples and common error-avoidance hints
    Given a configured relajo environment for MCP tool listing
    When I request tools/list from rel mcp
    Then every MCP tool description ends with a 1-line usage example and error-avoidance hint
    And every usage example contains a valid JSON object matching its tool input schema
