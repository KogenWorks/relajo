# model: none — each transcript is classified on its own from the signals it records
@fix-sessions-scan-kind-classification
Feature: Scanned subagent and headless sessions are workers

  Scenario: Scanning classifies native subagents and automated headless runs as workers
    Given a scan-kind home with subagent, headless and human transcripts
    When the scan-kind home is scanned
    Then every scan-kind automated session is shown as "worker"
    And every scan-kind human session is shown as "interactive"

  Scenario: The interactive session list excludes automated runs
    Given a scan-kind home with subagent, headless and human transcripts
    When the scan-kind home is scanned
    Then the scan-kind list of interactive sessions holds only the human sessions
