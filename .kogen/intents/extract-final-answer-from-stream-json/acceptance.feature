# model: none — stateless extraction of final answer text from stream-json output
Feature: Extract final answer from stream-json

  Scenario: Running a headless job that returns OK1 shows OK1 cleanly without init preamble
    Given a relajo workspace with a fake agy worker that emits stream-json with final answer "OK1"
    When I run a headless job and wait for it with rel job wait
    Then the wait output contains "OK1" and omits the init preamble

  Scenario: The full raw stream remains accessible on disk at result_path
    Given a relajo workspace with a fake agy worker that emits stream-json with final answer "OK1"
    When I run a headless job and wait for it with rel job wait
    Then the file at result_path contains the full raw stream-json including the init event
