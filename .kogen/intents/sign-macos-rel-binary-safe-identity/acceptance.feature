Feature: Sign macOS rel binaries safely
  This feature signs installed and released macOS rel binaries only with an eligible identity.

  Scenario: Installing signs with Developer ID Application only
    Given sign-macos-rel-binary-safe-identity: the keychain holds "Apple Development and Developer ID Application"
    And sign-macos-rel-binary-safe-identity: an earlier rel is installed
    When sign-macos-rel-binary-safe-identity: I install rel with the README Quickstart commands
    Then sign-macos-rel-binary-safe-identity: the install replaces rel with a new working file
    And sign-macos-rel-binary-safe-identity: the file moved into place was signed as dev.kogen.relajo with the Developer ID Application certificate
    Given sign-macos-rel-binary-safe-identity: the keychain holds "only Apple Development"
    When sign-macos-rel-binary-safe-identity: I install rel with the README Quickstart commands
    Then sign-macos-rel-binary-safe-identity: the install replaces rel with a new working file
    And sign-macos-rel-binary-safe-identity: nothing was signed
    Given sign-macos-rel-binary-safe-identity: the keychain holds "no certificate"
    When sign-macos-rel-binary-safe-identity: I install rel with the README Quickstart commands
    Then sign-macos-rel-binary-safe-identity: the install replaces rel with a new working file
    And sign-macos-rel-binary-safe-identity: nothing was signed

  Scenario: An explicit identity is used
    Given sign-macos-rel-binary-safe-identity: the keychain holds "Apple Development and Developer ID Application"
    And sign-macos-rel-binary-safe-identity: RELAJO_CODESIGN_IDENTITY is "Example Explicit Signer"
    And sign-macos-rel-binary-safe-identity: an earlier rel is installed
    When sign-macos-rel-binary-safe-identity: I install rel with the README Quickstart commands
    Then sign-macos-rel-binary-safe-identity: the install replaces rel with a new working file
    And sign-macos-rel-binary-safe-identity: the file moved into place was signed as dev.kogen.relajo with "Example Explicit Signer"

  Scenario: A failed signature leaves the installed rel alone
    Given sign-macos-rel-binary-safe-identity: the keychain holds "Apple Development and Developer ID Application"
    And sign-macos-rel-binary-safe-identity: codesign fails
    And sign-macos-rel-binary-safe-identity: an earlier rel is installed
    When sign-macos-rel-binary-safe-identity: I install rel with the README Quickstart commands
    Then sign-macos-rel-binary-safe-identity: the install fails and the earlier rel stays installed

  Scenario: The installed binary carries the identifier in its real signature
    Given sign-macos-rel-binary-safe-identity: RELAJO_CODESIGN_IDENTITY is "-"
    And sign-macos-rel-binary-safe-identity: an earlier rel is installed
    When sign-macos-rel-binary-safe-identity: I install rel with the README Quickstart commands
    Then sign-macos-rel-binary-safe-identity: the install replaces rel with a new working file
    And sign-macos-rel-binary-safe-identity: the installed rel has the code signing identifier "dev.kogen.relajo"

  Scenario: Release builds sign only macOS binaries with an eligible identity
    Given sign-macos-rel-binary-safe-identity: the keychain holds "Apple Development and Developer ID Application"
    When sign-macos-rel-binary-safe-identity: I build the "darwin" release binary with goreleaser
    Then sign-macos-rel-binary-safe-identity: the release binary was signed as dev.kogen.relajo with the Developer ID Application certificate
    When sign-macos-rel-binary-safe-identity: I build the "linux" release binary with goreleaser
    Then sign-macos-rel-binary-safe-identity: the release build succeeds without signing
    Given sign-macos-rel-binary-safe-identity: the keychain holds "only Apple Development"
    When sign-macos-rel-binary-safe-identity: I build the "darwin" release binary with goreleaser
    Then sign-macos-rel-binary-safe-identity: the release build succeeds without signing
