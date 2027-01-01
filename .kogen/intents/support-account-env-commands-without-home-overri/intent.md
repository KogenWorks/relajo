# Support account env commands without home override

Slug: support-account-env-commands-without-home-overri
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Support account env commands without home override

### Problem
Account configuration currently ties credential injection to overriding the harness config directory (`home`). When an account authenticates via an environment variable or token command rather than a separate config directory, forcing a `home` override causes jobs to fail looking for missing config files in a non-existent directory.

### Need
Allow configured accounts to specify static environment variables (`env`) or a token/environment command (`env_command`) without requiring a `home` or config-directory override.

### Acceptance
1. An account configured with `env` or `env_command` and no `home` launches jobs with those environment variables injected, without setting or overriding the harness config directory.
2. If `home` is also configured alongside `env` or `env_command`, both are applied as before so existing multi-directory setups continue to work unchanged.
3. If `env_command` fails or exits non-zero, the job launch fails cleanly with a clear error rather than launching with missing credentials.
