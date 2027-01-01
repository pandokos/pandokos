# Security Policy

Pandokos is designed to hold provider credentials and to separate the data of different tenants. Security reports are therefore taken seriously.

## Reporting a vulnerability

**Please do not open a public issue for a security problem.**

Use GitHub's private vulnerability reporting instead:

1. Go to the [Security tab](https://github.com/pandokos/pandokos/security) of this repository.
2. Choose **Report a vulnerability**.
3. Describe the problem, the affected version or commit, and the steps to reproduce it.

You will receive an acknowledgement as described in the [response process](#response-process). Please give us reasonable time to fix the problem before disclosing it publicly.

A crash that the project's own fuzzing finds, on a pull request or in the nightly run, and that a caller, an identity provider, a provider or the key service can cause, is handled as a report under this process: it is fixed with a test that holds the input, and an advisory is published when its severity calls for one. The job prints Go's own report (the function and its stack) and never the input. If you see such a failure before it is fixed, report it privately as above instead of opening an issue.

A weakness that the project's own assessment finds in a released version is handled as a report under this process, and is described only with its advisory. The records of the assessment and of the later reviews, with what they did not cover, are listed in the [security model](docs/architecture/security-model.md#reviews); the newest is that of [January 2027](docs/architecture/threat-model-review-2027-01.md).

## Response process

What happens after a report:

- A report is acknowledged within 3 working days.
- Triage (confirmed or not, severity, affected versions) is done within 10 working days.
- The fix is prepared in a private fork attached to a GitHub security advisory, with a test that
  reproduces the problem.
- The fix is released as a new version from `main` and, for each supported minor version, from its
  maintenance branch (see [CONTRIBUTING.md](CONTRIBUTING.md)). Tags are never moved.
- The advisory is published with the release, and a CVE is requested through GitHub when the
  problem affects released versions. The reporter is credited unless they prefer otherwise.
- If a fix needs longer than 90 days, the reporter is told why and when to expect it.

## Scope

Particularly relevant to this project:

- access across tenant boundaries (reading, modifying or deleting another tenant's data);
- exposure of provider credentials or other secrets, including through logs, traces, metrics or error messages;
- authentication or authorization bypass;
- server-side request forgery or forwarding of requests to unauthorized destinations;
- bypass of quotas, rate limits or budgets.

Keys issued by Pandokos have a recognizable format; a leaked key matches the pattern in
[docs/operations/keys.md](docs/operations/keys.md) and should be revoked at once.

## Supported versions

What each version gets, and for how long, is on [the page on stability](docs/reference/stability.md#supported-versions). Today:

| Version | Newest release | Maintained on |
|---|---|---|
| `1.0` | `v1.0.0` | the branch `release/1.0`, created from the tag |

`0.7` (`v0.7.0`) and earlier are not supported from the release of `v1.0.0` on. Upgrade from any patch of `0.7` with [the checklist](docs/operations/upgrade.md#the-upgrade-to-v100-step-by-step) of the upgrade guide; from an older minor version go through each minor version in turn, as the [upgrade guide](docs/operations/upgrade.md) states.

The `main` branch holds the development of the next version. A fix for a supported version is merged into `main` first and released as a new patch version from its maintenance branch.
