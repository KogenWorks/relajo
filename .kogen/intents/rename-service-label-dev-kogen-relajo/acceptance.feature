Feature: Rename the LaunchAgent label

  Scenario: Setup unloads the old service before starting the new one
    Given rename-service-label-dev-kogen-relajo: an account home with a loaded "com.kogenworks.relajo" LaunchAgent
    When rename-service-label-dev-kogen-relajo: the user runs "rel init"
    Then rename-service-label-dev-kogen-relajo: the "com.kogenworks.relajo" service is booted out before "dev.kogen.relajo.plist" is bootstrapped
    And rename-service-label-dev-kogen-relajo: the "com.kogenworks.relajo.plist" LaunchAgent file is gone
    And rename-service-label-dev-kogen-relajo: "dev.kogen.relajo.plist" is installed with the label "dev.kogen.relajo"

  Scenario: Setup replaces the old LaunchAgent file
    Given rename-service-label-dev-kogen-relajo: a setup home with an old "com.kogenworks.relajo" LaunchAgent file
    When rename-service-label-dev-kogen-relajo: the user runs "rel init"
    Then rename-service-label-dev-kogen-relajo: "dev.kogen.relajo.plist" is installed with the label "dev.kogen.relajo"
    And rename-service-label-dev-kogen-relajo: the "com.kogenworks.relajo.plist" LaunchAgent file is gone
    And rename-service-label-dev-kogen-relajo: launchctl was not called

  Scenario: Preview and setup without a service keep the old LaunchAgent file
    Given rename-service-label-dev-kogen-relajo: a setup home with an old "com.kogenworks.relajo" LaunchAgent file
    When rename-service-label-dev-kogen-relajo: the user runs "rel init --dry-run"
    Then rename-service-label-dev-kogen-relajo: the output names "com.kogenworks.relajo.plist" and "dev.kogen.relajo.plist"
    And rename-service-label-dev-kogen-relajo: the "com.kogenworks.relajo.plist" LaunchAgent file is unchanged
    And rename-service-label-dev-kogen-relajo: no "dev.kogen.relajo.plist" LaunchAgent file exists
    When rename-service-label-dev-kogen-relajo: the user runs "rel init --no-service"
    Then rename-service-label-dev-kogen-relajo: the "com.kogenworks.relajo.plist" LaunchAgent file is unchanged
    And rename-service-label-dev-kogen-relajo: no "dev.kogen.relajo.plist" LaunchAgent file exists
