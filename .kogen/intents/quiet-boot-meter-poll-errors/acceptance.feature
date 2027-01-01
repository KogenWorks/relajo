Feature: Quiet boot meter poll errors

  Scenario: A remote meter poll that finds the network unreachable logs one line
    Given a boot meter account that reads its usage over SSH
    And the boot meter SSH command prints a traceback and fails with network unreachable
    When rel serve polls the boot meter
    Then rel serve logs exactly one line about the boot meter saying the network is unreachable
    And the rel serve log has no multi-line traceback
