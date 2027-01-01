# model: none — routing is a deterministic score selection over cached host snapshots and capability filters without concurrent state transitions
Feature: Route jobs by cached host load, RTT, and quota

  Scenario: Dispatch selects the healthier host over a saturated host
    Given two remote hosts "alpha" and "beta" advertising capability "linux-build"
    And cached host snapshot for "alpha" has 12 active workers, load 9.5 on 8 cores, 8 GiB total memory, 56 MiB free memory, and 40 ms RTT
    And cached host snapshot for "beta" has 2 active workers, load 1.2 on 8 cores, 8 GiB total memory, 5 GiB free memory, and 25 ms RTT
    When a job requiring capability "linux-build" is dispatched
    Then the job is dispatched to host "beta"

  Scenario: Dispatch uses fresh cached host snapshots without synchronous SSH probes
    Given two remote hosts "alpha" and "beta" advertising capability "linux-build"
    And cached host snapshot for "alpha" has 12 active workers, load 9.5 on 8 cores, 8 GiB total memory, 56 MiB free memory, and 40 ms RTT
    And cached host snapshot for "beta" has 2 active workers, load 1.2 on 8 cores, 8 GiB total memory, 5 GiB free memory, and 25 ms RTT
    When a job requiring capability "linux-build" is dispatched
    Then the job is dispatched to host "beta"
    And no synchronous SSH host probe is executed

  Scenario: Dispatch refreshes stale cached snapshots once and reuses them
    Given two remote hosts "alpha" and "beta" advertising capability "linux-build"
    And stale cached snapshots exist for "alpha" and "beta"
    And live SSH probes report "alpha" saturated and "beta" healthy
    When a job requiring capability "linux-build" is dispatched
    Then the job is dispatched to host "beta"
    And 2 SSH host probes are executed
    When another job requiring capability "linux-build" is dispatched
    Then the job is dispatched to host "beta"
    And 2 SSH host probes are executed

  Scenario: Capability filter excludes healthy hosts that do not advertise the required capability
    Given remote host "alpha" advertising capability "linux-build" and remote host "gamma" advertising capability "darwin-checkout"
    And remote host "beta" advertising capability "linux-build"
    And cached host snapshot for "alpha" has 12 active workers, load 9.5 on 8 cores, 8 GiB total memory, 56 MiB free memory, and 40 ms RTT
    And cached host snapshot for "beta" has 2 active workers, load 1.2 on 8 cores, 8 GiB total memory, 5 GiB free memory, and 25 ms RTT
    And cached host snapshot for "gamma" has 0 active workers, load 0.1 on 16 cores, 64 GiB total memory, 50 GiB free memory, and 5 ms RTT
    When a job requiring capability "linux-build" is dispatched
    Then the job is dispatched to host "beta"
    And host "gamma" is never contacted over SSH
