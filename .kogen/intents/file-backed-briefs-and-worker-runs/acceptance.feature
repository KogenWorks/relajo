# model: none — single-worker input, env, timeout, and output-file plumbing; job lifecycle states are already modeled in spec/quint/runner.qnt
Feature: Support file-backed briefs and long worker runs

  Scenario: Spawning with brief_file passes the file contents verbatim without shell escaping errors
    Given a relajo workspace with a fake claude worker that records prompt and environment
    When relajo_spawn is called with a brief_file containing quotes, dollar signs, backticks, newlines, and a leading dash
    And the spawned job finishes
    Then the worker received the exact brief_file contents

  Scenario: Passing custom env variables makes them available inside the spawned worker process
    Given a relajo workspace with a fake claude worker that records prompt and environment
    When relajo_spawn is called with custom env variables STUDIO_TOKEN and WORKER_MODE
    And the spawned job finishes
    Then the worker process saw STUDIO_TOKEN and WORKER_MODE with their configured values

  Scenario: A worker configured with a 60-minute timeout is not cancelled prematurely before 60 minutes
    Given a relajo workspace with a fake claude worker that records prompt and environment
    When relajo_spawn is called with timeout 60m
    And the spawned job runs and finishes
    Then the job finishes with status finished and exit code 0

  Scenario: Finishing returns a bounded summary with exact answer and error file paths and propagates non-zero exit codes
    Given a relajo workspace with a fake claude worker that emits long output, stderr, and exits 7
    When relajo_spawn is called with a task
    And the coordinator calls relajo_wait and relajo_status for the job
    Then both responses are at most 2500 characters, include exact answer_path and error_path files with full output, and report exit_code=7
