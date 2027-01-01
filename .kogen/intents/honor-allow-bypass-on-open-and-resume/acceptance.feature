Feature: Honor allow_bypass on open and resume

  Scenario Outline: Claude Code follows allow_bypass
    Given honor-allow-bypass-on-open-and-resume: a machine with stand-in claude, codex and agy sessions
    And honor-allow-bypass-on-open-and-resume: the configuration sets allow_bypass to true
    When honor-allow-bypass-on-open-and-resume: I "<action>" a claude session
    Then honor-allow-bypass-on-open-and-resume: claude gets bypass permissions and the bypass environment flag
    Given honor-allow-bypass-on-open-and-resume: the configuration sets allow_bypass to false
    When honor-allow-bypass-on-open-and-resume: I "<action>" a claude session
    Then honor-allow-bypass-on-open-and-resume: claude gets no bypass permissions and no bypass environment flag

    Examples:
      | action                 |
      | open                   |
      | resume                 |
      | resume on another host |
      | send a message to      |
      | start                  |

  Scenario Outline: Codex follows allow_bypass
    Given honor-allow-bypass-on-open-and-resume: a machine with stand-in claude, codex and agy sessions
    And honor-allow-bypass-on-open-and-resume: the configuration sets allow_bypass to true
    When honor-allow-bypass-on-open-and-resume: I "<action>" a codex session
    Then honor-allow-bypass-on-open-and-resume: codex gets its bypass flag
    Given honor-allow-bypass-on-open-and-resume: the configuration sets allow_bypass to false
    When honor-allow-bypass-on-open-and-resume: I "<action>" a codex session
    Then honor-allow-bypass-on-open-and-resume: codex gets no bypass flag

    Examples:
      | action            |
      | open              |
      | resume            |
      | send a message to |

  Scenario: Antigravity keeps interactive sessions without the headless bypass flag
    Given honor-allow-bypass-on-open-and-resume: a machine with stand-in claude, codex and agy sessions
    And honor-allow-bypass-on-open-and-resume: the configuration sets allow_bypass to true
    When honor-allow-bypass-on-open-and-resume: I "open" a agy session
    Then honor-allow-bypass-on-open-and-resume: agy gets neither the headless bypass flag nor Auto mode
    When honor-allow-bypass-on-open-and-resume: I "resume" a agy session
    Then honor-allow-bypass-on-open-and-resume: agy gets neither the headless bypass flag nor Auto mode
    When honor-allow-bypass-on-open-and-resume: I "send a message to" a agy session
    Then honor-allow-bypass-on-open-and-resume: agy gets the headless bypass flag
