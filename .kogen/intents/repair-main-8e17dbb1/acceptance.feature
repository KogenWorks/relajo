# "The resulting schema, its version number and the upgrade of older databases stay as they are."
# "Checks, their time limit and existing tests stay; no test is skipped or removed."
# Acceptance 3 ("Every declared check passes on `main`") has no scenario: the declared checks are run by Kogen itself, and the branch `main` only holds the change after the commit.
Feature: A database schema is committed once

  Scenario: Creating a new database commits its schema once
    Given repair-main-8e17dbb1: an empty database whose write-ahead log is kept
    When repair-main-8e17dbb1: rel opens the database
    Then repair-main-8e17dbb1: the log holds 1 commit
    And repair-main-8e17dbb1: the database is at schema version 6 with its tables and indexes

  Scenario: An older database is still upgraded, in one commit
    Given repair-main-8e17dbb1: an older database holding capability "legacy-gpu" whose write-ahead log is kept
    When repair-main-8e17dbb1: rel opens the database
    Then repair-main-8e17dbb1: the log holds 1 commit
    And repair-main-8e17dbb1: the database is at schema version 6 with its tables and indexes
    And repair-main-8e17dbb1: the database has the same columns as a newly created one
    And repair-main-8e17dbb1: capability "legacy-gpu" is still stored

  Scenario: A current database is left alone
    Given repair-main-8e17dbb1: an empty database whose write-ahead log is kept
    And repair-main-8e17dbb1: rel opens the database
    And repair-main-8e17dbb1: a table and an index are removed and the log is emptied
    When repair-main-8e17dbb1: rel opens the database
    Then repair-main-8e17dbb1: the log holds 0 commits
    And repair-main-8e17dbb1: the removed table and index are still missing
