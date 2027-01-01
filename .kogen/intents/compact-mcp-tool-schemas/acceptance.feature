# model: none — stateless MCP tools/list schema serialization with no ordering or concurrency requirements
@compact-mcp-tool-schemas
Feature: Compact MCP tool schemas

  Scenario: tools/list response fits within 2,800 bytes
    Given a configured relajo environment for compact MCP tool listing
    When I call tools/list on rel mcp
    Then the tools/list response is at most 2800 bytes

  Scenario: All 8 tools retain their names, required parameters, and 1-line usage hints
    Given a configured relajo environment for compact MCP tool listing
    When I call tools/list on rel mcp
    Then all 8 MCP tools retain their names and required parameters
    And every compact MCP tool description has a 1-line usage hint
