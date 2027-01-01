# model: none — stateless CLI output bounding and row limiting
Feature: Bound sessions find output

  Scenario: rel sessions find defaults to bounded output
    Given a sessions search workspace with 25 indexed sessions matching "boundfindneedle" and long prompts
    When I run rel sessions find "boundfindneedle" without flags
    Then the sessions find output has 20 rows, bounded snippets under 16384 bytes total, and warns that more sessions exist

  Scenario: passing --full returns all matching sessions
    Given a sessions search workspace with 25 indexed sessions matching "boundfindneedle" and long prompts
    When I run rel sessions find "boundfindneedle" with --full
    Then the sessions find output has all 25 rows with untruncated prompts and no truncation warning
