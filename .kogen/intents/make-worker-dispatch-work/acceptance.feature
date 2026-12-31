Feature: Worker dispatch and tool server work end to end

  # model: model.qnt covers job claim and executor state
  # "A tier or call requesting a capability registered only on a configured remote host still dispatches remotely (verified with a synthetic remote transport stub), and existing bypass-permission refusals remain enforced."

  Background:
    Given a dispatch machine with a stub worker harness

  Scenario: rel init previews, installs and can skip the background service
    When the dispatch user previews setup
    Then the preview reports the background service definition and writes nothing
    When the dispatch user runs setup twice
    Then one keep-alive service definition for the rel binary is written and left unchanged
    When the dispatch user runs setup without a service on another home
    Then no service definition is written there

  Scenario: A tier without capability runs detached with no daemon
    Given the worker takes two seconds
    When the dispatch agent spawns a worker and is killed with its process group
    Then the job finishes and records the worker output

  Scenario: Working directory and unknown arguments
    When the dispatch agent spawns a worker in another directory
    Then the worker ran in that directory
    When the dispatch agent spawns a worker with an unknown argument
    Then the reply is a plain unknown argument error

  Scenario: Direct session start in the background with a working directory
    When the dispatch user starts a background session in another directory
    Then the job finishes and records the worker output
    And the worker ran in that directory

  Scenario: The tool server exposes four working tools
    Then the tool list has the four described tools with input schemas
    When the dispatch agent spawns a worker and waits for it
    Then the status tool reports the job, its session and its output
    And the sessions tool lists and searches the worker session
    And the message tool queues a message for the worker session

  Scenario: Remote capabilities dispatch remotely and bypass stays refused
    Given a configured remote host offering a capability behind a transport stub
    When the dispatch agent spawns a worker needing that capability
    Then the job is dispatched to the remote host
    And bypass requests are still refused
