# model: none — each hook call is one process that reads the session's stored kind and its config; no ordering or concurrency requirements
# "Post-tool hooks behave identically while reading config once."
@fast-hook-skip-ps-and-dup-config
Feature: Skip full ps and dup config in hook

  Scenario Outline: A pre-tool hook with an environment role does not scan processes
    Given a fast-hook machine
    When the fast-hook pre-tool hook checks "make deploy" with the environment role "<role>"
    Then the fast-hook command is <verdict>
    And the fast-hook run scanned no processes

    Examples:
      | role        | verdict |
      | coordinator | blocked |
      | worker      | allowed |

  Scenario Outline: A pre-tool hook of an already-known session does not scan processes
    Given a fast-hook machine
    And a fast-hook <launch> claude session that has already run a command
    When the fast-hook session runs "make deploy"
    Then the fast-hook command is <verdict>
    And the fast-hook run scanned no processes

    Examples:
      | launch      | verdict |
      | interactive | blocked |
      | headless    | allowed |

  Scenario: A post-tool hook reads config once and still spools output and delivers messages
    Given a fast-hook machine
    And a fast-hook session with a pending message and a config that can be read only once
    When the fast-hook post-tool hook receives an oversized tool output
    Then the fast-hook output is spooled unchanged and the message is delivered

  Scenario: A pre-compact hook reads config once
    Given a fast-hook machine
    And a fast-hook session with a pending message and a config that can be read only once
    When the fast-hook pre-compact hook runs
    Then the fast-hook compaction is recorded for the session
