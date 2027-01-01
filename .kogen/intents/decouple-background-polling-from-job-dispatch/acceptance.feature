# Behaviour that must not change, quoted from the request:
# "Existing job dispatch, lease reaping, and wakeup behavior remain unchanged when meters and remote hosts respond normally."
# The daemon polls an account again only after five minutes, so "does not block subsequent polls" is driven with repeated `rel meter list --refresh` calls.
Feature: Background polling is decoupled from job dispatch

  Scenario: Slow meters and remote hosts do not delay local jobs
    Given a daemon whose meter command and remote host both hang
    When a local job is queued while both polls are still running
    Then the local job finishes within three seconds

  Scenario: A hanging meter command is terminated and blocks nothing else
    Given one account whose meter command hangs and one whose meter command answers
    When the meters are refreshed
    Then the hanging meter command and its children are terminated
    And the answering account has a reading and the hanging account has an error
    And the meters can be refreshed again

  Scenario: One meter wait event per wait state
    Given two queued jobs on a tier whose only account is exhausted
    When the daemon runs for many ticks
    Then one meter wait event is recorded
    And a changed reset time records exactly one more
    And waiting again after a successful dispatch records exactly one more

  Scenario: Dispatch, lease reaping and wakeup work with healthy meters
    Given a daemon with an exhausted and a healthy metered account and a parent session
    When the parent session queues a metered job
    Then the job runs on the healthy account and the parent session is woken once
    And a job whose daemon died is reaped after its lease expires
