# model: none — each command is one independent run of a harness, with no shared state or concurrency
Feature: Headless start, resume, retry and blind review work on every harness

  Scenario Outline: Starting a headless session in a trusted or untrusted directory
    Given a <trust> working directory
    When I run rel session start on <harness> with effort "medium" and prompt "say hello"
    Then the command succeeds
    And <harness> received the prompt "say hello" with effort "medium"

    Examples:
      | harness | trust     |
      | claude  | trusted   |
      | claude  | untrusted |
      | codex   | trusted   |
      | codex   | untrusted |
      | agy     | trusted   |
      | agy     | untrusted |

  Scenario Outline: Resuming a session non-interactively
    Given a untrusted working directory
    And a recorded <harness> session
    When I resume that session with the message "keep going"
    Then the command succeeds
    And <harness> resumed that session id with the prompt "keep going"

    Examples:
      | harness |
      | claude  |
      | codex   |
      | agy     |

  Scenario Outline: Retrying a failed warm session
    Given a untrusted working directory
    And a failed <harness> session indexed from a transcript written <age>
    When I retry that session with effort "high"
    Then the command succeeds
    And <harness> resumed that session id with an explicit model and effort "high"

    Examples:
      | harness | age      |
      | claude  | just now |
      | codex   | just now |
      | agy     | just now |

  Scenario Outline: Retrying a failed cold session
    Given a untrusted working directory
    And a failed <harness> session indexed from a transcript written <age>
    When I retry that session with effort "high"
    Then the command succeeds
    And <harness> was started fresh naming the real session id, with an explicit model and effort "high"

    Examples:
      | harness | age         |
      | claude  | a day ago   |
      | codex   | a day ago   |
      | agy     | a day ago   |

  Scenario Outline: Blind review by another model family
    Given a job worked on by a <worker> session
    When I review the job with <reviewer>
    Then the command succeeds
    And <reviewer> reviewed with an explicit model and effort

    Examples:
      | worker | reviewer |
      | claude | codex    |
      | codex  | agy      |
      | agy    | claude   |

  Scenario Outline: Blind review by the same model family is refused
    Given a job worked on by a <worker> session
    When I review the job with <reviewer> using model "<model>"
    Then the review is refused for the model family and no harness runs

    Examples:
      | worker | reviewer | model                |
      | claude | claude   |                      |
      | codex  | codex    |                      |
      | agy    | agy      |                      |
      | claude | agy      | claude-opus-5-5-low  |
