# model: none — inspection is a read-only request and response with no state, ordering or concurrency
Feature: Inspect live sessions across hosts cleanly

  Scenario: Sessions owned by a configured remote host are inspected on that host
    Given a session that the local database records on a configured remote host with stale cached state
    When I check and show that session from the local machine
    Then both commands report the live state, last action and summary from the remote host

  Scenario Outline: An owning host that <failure> is reported as unreachable
    Given a session that the local database records on a configured remote host with stale cached state
    And the remote host <failure>
    When I check and show that session from the local machine
    Then both commands fail saying the host is unreachable without showing the stale state

    Examples:
      | failure         |
      | refuses ssh     |
      | never answers   |

  Scenario: A local session is inspected directly with its real last tool and summary
    Given a local session whose transcript has a user prompt and tool calls
    When I check and show that session from the local machine
    Then check prints the last tool name and time
    And show summarizes the prompt
    And nothing was sent to a remote host
