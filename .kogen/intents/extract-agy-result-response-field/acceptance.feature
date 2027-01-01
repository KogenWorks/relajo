# model: none — parsing one worker output stream has no state, order or concurrency
Feature: Extract result.response in stream-json

  Scenario Outline: A finished agy job displays the nested result.response answer
    Given an agy worker whose stream-json lists <tools> tools and ends with the result response "CLEAN_OK\n"
    When the agy job runs and I wait for it with rel job wait
    Then rel job wait displays "CLEAN_OK" without the init tools preamble

    Examples:
      | tools |
      | 4     |
      | 600   |
