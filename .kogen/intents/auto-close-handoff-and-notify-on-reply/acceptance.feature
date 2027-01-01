@auto-close-handoff-and-notify-on-reply
Feature: Close handoffs when the receiver replies

  Scenario: A reply closes the answered handoffs and wakes the requester
    Given auto-close-handoff-and-notify-on-reply: a requester and an idle receiver session with a claude harness whose turn takes 3 seconds
    And auto-close-handoff-and-notify-on-reply: the requester asked the receiver to "check the build" and to "check the docs", each with notify-me
    When auto-close-handoff-and-notify-on-reply: the receiver replies "both are green" through relajo_message without wake, with a tool timeout of 1 second
    Then auto-close-handoff-and-notify-on-reply: the requester is resumed once, with "both are green", and that turn finishes
    And auto-close-handoff-and-notify-on-reply: both handoffs are done with that reply as their result message

  Scenario: Only a reply closes the handoff and a third session is still notified
    Given auto-close-handoff-and-notify-on-reply: a requester and an idle receiver session with a claude harness whose turn takes 0 seconds
    And auto-close-handoff-and-notify-on-reply: a third session and a bystander session
    And auto-close-handoff-and-notify-on-reply: the requester asked the receiver to "ship it" with the third session to notify
    When auto-close-handoff-and-notify-on-reply: the bystander writes to the requester, the receiver writes to the bystander and the receiver asks the requester for owner approval
    Then auto-close-handoff-and-notify-on-reply: the handoff is still open and no harness was launched
    When auto-close-handoff-and-notify-on-reply: the receiver replies "shipped" with rel message send
    Then auto-close-handoff-and-notify-on-reply: the requester is resumed with "shipped" and the third session with the completion of the handoff
    And auto-close-handoff-and-notify-on-reply: that handoff is done
