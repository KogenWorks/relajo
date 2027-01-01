@add-wake-and-notify-to-relajo-message
Feature: Wake and notify-me on relajo_message

  This feature lets an agent wake an idle session and ask for a reply notification through MCP.

  Scenario: The tool offers wake and notify-me
    Given add-wake-and-notify-to-relajo-message: a calling session and an idle target session with a claude harness whose turn takes 0 seconds
    When add-wake-and-notify-to-relajo-message: the agent lists the MCP tools
    Then add-wake-and-notify-to-relajo-message: relajo_message offers the optional booleans "wake" and "notify-me"

  Scenario: Wake resumes an idle target and is not cut off by the tool timeout
    Given add-wake-and-notify-to-relajo-message: a calling session and an idle target session with a claude harness whose turn takes 3 seconds
    When add-wake-and-notify-to-relajo-message: the agent sends "wait for me" to the target without wake
    Then add-wake-and-notify-to-relajo-message: "wait for me" is queued and no harness is launched
    When add-wake-and-notify-to-relajo-message: the agent sends "start the review" to the target with wake and a tool timeout of 1 second
    Then add-wake-and-notify-to-relajo-message: the target is resumed with "start the review", its turn finishes and the call succeeds

  Scenario: Notify-me brings the reply notification back to the caller
    Given add-wake-and-notify-to-relajo-message: a calling session and an idle target session with a claude harness whose turn takes 0 seconds
    When add-wake-and-notify-to-relajo-message: the agent sends "review the ledger" to the target with notify-me
    Then add-wake-and-notify-to-relajo-message: an open handoff from the target back to the calling session is recorded and named in the result
    When add-wake-and-notify-to-relajo-message: the handoff is marked done with proof "ledger checked"
    Then add-wake-and-notify-to-relajo-message: the calling session is resumed with a notification containing "ledger checked"

  Scenario: Notify-me without a calling session is refused
    Given add-wake-and-notify-to-relajo-message: a calling session and an idle target session with a claude harness whose turn takes 0 seconds
    When add-wake-and-notify-to-relajo-message: an agent with no session of its own sends "anyone there" with notify-me and wake
    Then add-wake-and-notify-to-relajo-message: the call is refused naming "RELAJO_SESSION" and "anyone there" is not sent
