# model: none — stateless read of host and capability records

Feature: Host and capability lists skip the session catalog

  Scenario Outline: Listing on a large catalog does not scan session records
    Given a skip-sessions catalog holding 5000 sessions, one of them unreadable
    And a skip-sessions local capability "builder" limit 2
    And a skip-sessions configured host "farbox" with capability "ollama" limit 3
    When I run skip-sessions "<command>"
    Then the skip-sessions command succeeds
    And the skip-sessions output includes "<local>"
    And the skip-sessions output includes "<remote>"

    Examples:
      | command         | local                     | remote                   |
      | host list       | capabilities=builder      | host:farbox:             |
      | capability list | :builder:0:0:            | capability:farbox:ollama |
