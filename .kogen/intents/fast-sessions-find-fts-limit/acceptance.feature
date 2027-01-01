# model: none — a read-only search and a one-time index rebuild with no ordering or concurrency requirement in the request

Feature: rel sessions find uses the full-text index and limits in the database

  Scenario: a large catalog returns bounded matches, pointer matches included, without reading other rows
    Given an existing catalog of 3000 sessions where 25 carry the pointer "commit:f04953a7" and "ref:PR#42"
    And the rows outside the search result are made unreadable
    When I search the large catalog for "f04953a7"
    Then the search shows the 20 newest pointer matches out of 25
    When I search the large catalog for "PR#42"
    Then the search shows the 20 newest pointer matches out of 25

  Scenario: --full still returns every match
    Given an existing catalog of 3000 sessions where 25 carry the pointer "commit:f04953a7" and "ref:PR#42"
    When I search the large catalog for "f04953a7" with --full
    Then the search shows all 25 pointer matches without a truncation warning
