# model: none — resume reads one stored record and builds one command; there is no state, order or concurrency
@preserve-model-on-session-resume
Feature: Preserve stored model when resuming a session

  Scenario Outline: 1. Resume without override flags uses the stored model
    Given a <harness> session recorded with model "stored-model"
    When I resume the recorded session with flags "<flags>"
    Then the resume succeeds
    And <harness> resumed the recorded session with model "stored-model"

    Examples:
      | harness | flags              |
      | claude  |                    |
      | codex   |                    |
      | agy     |                    |
      | claude  | --message continue |
      | codex   | --message continue |
      | agy     | --message continue |

  Scenario Outline: 2. An explicit model override replaces the stored model
    Given a <harness> session recorded with model "stored-model"
    When I resume the recorded session with flags "<flags>"
    Then the resume succeeds
    And <harness> resumed the recorded session with model "requested-model"

    Examples:
      | harness | flags                                       |
      | claude  | --model requested-model                     |
      | codex   | --model requested-model                     |
      | agy     | --model requested-model                     |
      | claude  | --model requested-model --message continue  |
      | codex   | --model requested-model --message continue  |
      | agy     | --model requested-model --message continue  |

  Scenario Outline: 3. An explicit effort override is applied
    Given a <harness> session recorded with model "stored-model"
    When I resume the recorded session with flags "<flags>"
    Then the resume succeeds
    And <harness> resumed the recorded session with model "stored-model"
    And <harness> was given effort "high"

    Examples:
      | harness | flags                           |
      | claude  | --effort high                   |
      | codex   | --effort high                   |
      | agy     | --effort high                   |
      | claude  | --effort high --message continue |
      | codex   | --effort high --message continue |
      | agy     | --effort high --message continue |

  Scenario Outline: 4. Headless resume passes the model-selection rules
    Given a <harness> session recorded with <record>
    When I resume the recorded session with flags "--message continue"
    Then the resume succeeds
    And <harness> received the headless prompt "continue" with a model and effort

    Examples:
      | harness | record               |
      | claude  | model "stored-model" |
      | codex   | model "stored-model" |
      | agy     | model "stored-model" |
      | claude  | no model             |
      | codex   | no model             |
      | agy     | no model             |
