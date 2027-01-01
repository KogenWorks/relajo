# model: none — read commands and MCP listings only shape output, with no new state, order or concurrency
@compact-cli-and-mcp-default-reads
Feature: Compact default CLI and MCP reads

  Scenario: Default CLI and MCP reads stay within 1500 bytes
    Given compact-cli-and-mcp-default-reads: a store with three tiers, 40 jobs and 40 sessions with long text under the home directory
    When compact-cli-and-mcp-default-reads: I make every default CLI read and MCP read
    Then compact-cli-and-mcp-default-reads: each read is at most 1500 bytes
    And compact-cli-and-mcp-default-reads: each read still shows records
    And compact-cli-and-mcp-default-reads: list reads shorten the home directory and omit default values

  Scenario: MCP tool list and instructions are small
    Given compact-cli-and-mcp-default-reads: a store with three tiers, 40 jobs and 40 sessions with long text under the home directory
    When compact-cli-and-mcp-default-reads: an MCP client initializes and lists the tools
    Then compact-cli-and-mcp-default-reads: the tools/list response is at most 2200 bytes and names all 8 tools
    And compact-cli-and-mcp-default-reads: the initialize instructions are at most 450 bytes
