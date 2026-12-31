# model: none — a static configuration field that is only displayed; no state, order or concurrency
# "Keep tiers without a description valid and unchanged across all existing spawn, status, fleet, and configuration loading paths."
@describe-worker-tiers
Feature: Worker tier descriptions are advertised to agents

  Scenario: Tier descriptions appear in the spawn tool and in fleet output
    Given a worker tier config where "cheap" is described as "Code and audits; never prose" and "deep" has no description
    When I list the MCP tools and inspect the fleet as text, JSON Lines and through MCP
    Then the spawn tool description shows "Code and audits; never prose" inline for "cheap" and only the name "deep"
    And the fleet text from the CLI and MCP shows "Code and audits; never prose" for "cheap" only
    And the fleet JSON Lines record of "cheap" has the description "Code and audits; never prose" and that of "deep" has none

  Scenario: Configs without tier descriptions load and dispatch unchanged
    Given a worker tier config without any description
    When I list the MCP tools and inspect the fleet as text, JSON Lines and through MCP
    Then the spawn tool and fleet output are the same as before descriptions existed
    And a worker spawned on tier "cheap" runs its configured model and reports its answer
