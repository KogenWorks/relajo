Feature: Spill bulky CLI messages to a ref file

  Scenario: Sending a large message writes it to a file
    Given spill-bulky-cli-messages-to-ref: a session that can receive messages
    When spill-bulky-cli-messages-to-ref: I send a message of 100000 bytes
    Then spill-bulky-cli-messages-to-ref: the spill file of the 100000 byte message holds the whole message

  Scenario Outline: Message reads refer to the file of a bulky message
    Given spill-bulky-cli-messages-to-ref: a session that can receive messages
    When spill-bulky-cli-messages-to-ref: I send messages of 1500 and 100000 bytes with flags "<flags>"
    And spill-bulky-cli-messages-to-ref: I run "<command>"
    Then spill-bulky-cli-messages-to-ref: the output previews the 100000 byte message without its end
    And spill-bulky-cli-messages-to-ref: the output names a file holding the whole 100000 byte message
    And spill-bulky-cli-messages-to-ref: the output holds the whole 1500 byte message

    Examples:
      | flags         | command                |
      |               | message list --full    |
      |               | message list --limit 2 |
      |               | message list --limit 0 |
      |               | message inbox          |
      | --needs-owner | message inbox --owner  |

  Scenario: A large message that cannot be spilled is not sent
    Given spill-bulky-cli-messages-to-ref: a session that can receive messages
    And spill-bulky-cli-messages-to-ref: the spilled messages directory cannot be created
    When spill-bulky-cli-messages-to-ref: I try to send a message of 100000 bytes
    Then spill-bulky-cli-messages-to-ref: the send fails
    And spill-bulky-cli-messages-to-ref: listing all messages shows no 100000 byte message
