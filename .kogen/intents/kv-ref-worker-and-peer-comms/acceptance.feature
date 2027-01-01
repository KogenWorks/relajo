Feature: KV+Ref worker replies and file pointers for bulky messages

  This feature guides callers and workers to reply with flat key: value lines
  and keeps bulky peer messages out of the receiver's context.

  Scenario: MCP instructions state the reply contract for callers and workers
    Given kv-ref-worker-and-peer-comms: a machine with a stand-in claude harness
    When kv-ref-worker-and-peer-comms: a client initializes the Relajo MCP server
    Then kv-ref-worker-and-peer-comms: the instructions mention "key: value"
    And kv-ref-worker-and-peer-comms: the instructions mention "status"
    And kv-ref-worker-and-peer-comms: the instructions mention "summary"
    And kv-ref-worker-and-peer-comms: the instructions mention "artifact: /path"
    And kv-ref-worker-and-peer-comms: the instructions mention "unknown"
    And kv-ref-worker-and-peer-comms: the instructions mention "worker"
    And kv-ref-worker-and-peer-comms: the instructions mention "file"

  Scenario: A hook injects a bulky message as a preview and a file path
    Given kv-ref-worker-and-peer-comms: a machine with a stand-in claude harness
    And kv-ref-worker-and-peer-comms: an idle worker session
    When kv-ref-worker-and-peer-comms: relajo_message sends it a message of 1200 bytes
    And kv-ref-worker-and-peer-comms: relajo_message sends it a message of 4000 bytes
    And kv-ref-worker-and-peer-comms: the session submits its next prompt
    Then kv-ref-worker-and-peer-comms: the injected context names a file holding the whole 4000 byte message
    And kv-ref-worker-and-peer-comms: the injected context previews the 4000 byte message without its end
    And kv-ref-worker-and-peer-comms: the injected context holds the whole 1200 byte message
    And kv-ref-worker-and-peer-comms: the injected context is shorter than the 4000 byte message

  Scenario: A waking bulky message resumes the session with a preview and a file path
    Given kv-ref-worker-and-peer-comms: a machine with a stand-in claude harness
    And kv-ref-worker-and-peer-comms: an idle worker session
    When kv-ref-worker-and-peer-comms: relajo_message wakes it with a message of 4000 bytes
    Then kv-ref-worker-and-peer-comms: the resumed prompt names a file holding the whole 4000 byte message
    And kv-ref-worker-and-peer-comms: the resumed prompt previews the 4000 byte message without its end
