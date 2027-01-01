Feature: Compact default list output

  Scenario: Default fleet output is a summary of at most 4 KB
    Given bound-cli-and-mcp-response-bytes: a store with 60 running jobs and 30 indexed sessions
    When bound-cli-and-mcp-response-bytes: I run the fleet command in its text, JSONL and JSON forms
    Then bound-cli-and-mcp-response-bytes: every fleet form is at most 4096 bytes
    And bound-cli-and-mcp-response-bytes: the fleet summary keeps the local host, all 12 tier names and a running job, and points to --full
    And bound-cli-and-mcp-response-bytes: fleet with --full still lists all 60 jobs with whole tier descriptions

  Scenario: Default job list output is at most 4 KB
    Given bound-cli-and-mcp-response-bytes: a store with 60 running jobs and 30 indexed sessions
    When bound-cli-and-mcp-response-bytes: I run the job list command in its text, JSONL and JSON forms
    Then bound-cli-and-mcp-response-bytes: every job list form is at most 4096 bytes
    And bound-cli-and-mcp-response-bytes: every job list form shows the newest jobs and says how many of 60 it shows
    And bound-cli-and-mcp-response-bytes: job list with --limit 0 or --full still returns all 60 jobs

  Scenario: Default session search output is at most 4 KB
    Given bound-cli-and-mcp-response-bytes: a store with 60 running jobs and 30 indexed sessions
    When bound-cli-and-mcp-response-bytes: I search the sessions in text and JSONL forms
    Then bound-cli-and-mcp-response-bytes: both search forms are at most 4096 bytes
    And bound-cli-and-mcp-response-bytes: both search forms say how many of 30 sessions they show
    And bound-cli-and-mcp-response-bytes: search with --limit 20 or --full still returns that many or all 30 sessions

  Scenario: Default MCP list answers are at most 4 KB
    Given bound-cli-and-mcp-response-bytes: a store with 60 running jobs and 30 indexed sessions
    When bound-cli-and-mcp-response-bytes: an MCP client asks for the fleet, job status, recent sessions and a session search
    Then bound-cli-and-mcp-response-bytes: each default MCP list answer is at most 4096 bytes
    And bound-cli-and-mcp-response-bytes: each shortened MCP list says how many entries it shows
    And bound-cli-and-mcp-response-bytes: relajo_sessions with an explicit limit of 20 still returns 20 sessions
