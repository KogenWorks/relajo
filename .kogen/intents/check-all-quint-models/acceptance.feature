# model: none — the spec check is a one-shot script with no state, ordering or concurrency of its own
Feature: Check all Quint models in the spec check

  # Acceptance 1: whether a model is stale is a judgement that cannot be run; the scenario proves no .qnt file is left unused by the gate
  Scenario: No Quint file in the repository is unused by the spec check
    Given check-all-quint-models: a disposable copy of the spec directory and every Quint file
    When check-all-quint-models: the spec check runs with the Quint calls recorded
    Then check-all-quint-models: every Quint file was passed to Quint

  # Acceptance 2
  Scenario: Every Quint model is tested and safety checked
    Given check-all-quint-models: a disposable copy of the spec directory and every Quint file
    When check-all-quint-models: the spec check runs with the Quint calls recorded
    Then check-all-quint-models: every Quint file passed a seeded "quint test"
    And check-all-quint-models: every Quint file passed a seeded "quint run" with an invariant

  # Acceptance 3
  Scenario: The spec check passes and fails when any model is violated
    Given check-all-quint-models: a disposable copy of the spec directory and every Quint file
    When check-all-quint-models: the spec check runs with the Quint calls recorded
    Then check-all-quint-models: the spec check exits with code 0
    When check-all-quint-models: a model with a violated invariant is added outside the spec directory
    Then check-all-quint-models: the spec check fails on that invariant
