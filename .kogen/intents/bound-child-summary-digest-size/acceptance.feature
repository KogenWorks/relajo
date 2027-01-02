Feature: Compact child summary digests

  Scenario: The digest carries only the final status and key pointers
    Given bound-child-summary-digest-size: a child with a long prompt from its parent, 12 intermediate turns and the final answer "FINALSTATUS all tests pass"
    When bound-child-summary-digest-size: the child is summarized
    Then bound-child-summary-digest-size: the parent receives one child_summary of at most 600 bytes
    And bound-child-summary-digest-size: the digest states an outcome, "FINALSTATUS all tests pass" and the pointer "commit:1a2b3c4d5e"
    And bound-child-summary-digest-size: the digest holds neither the prompts of the parent nor any intermediate turn

  Scenario: A long final answer and many pointers stay within the bound
    Given bound-child-summary-digest-size: a child whose final answer starts with "FINALSTATUS" and runs past 2000 bytes, with a commit and 20 file pointers
    When bound-child-summary-digest-size: the child is summarized
    Then bound-child-summary-digest-size: the parent receives one child_summary of at most 600 bytes
    And bound-child-summary-digest-size: the digest keeps "FINALSTATUS ééé" and the pointer "commit:1a2b3c4d5e", and cuts no file pointer
