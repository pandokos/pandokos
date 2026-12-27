# Threat model review, December 2026, the changes after the security assessment

- Date: 2026-12-27
- Reviewed commit: `3483e1f3306c4336413144edf1d8e07e4f338645`
- Closing commit: the commit that merges sprint 10.3 into `main`
- Continues: [the security assessment before release v1.0.0](threat-model-review-2026-12e.md)
- Reviewed by: an automated reviewer that wrote none of the code. It is of the same kind as those of the earlier records and can share their blind spots. No person and no firm outside the project has read this range.
- Risk: medium. The release workflow decides what people run, and two of its jobs are new. Their scripts were run with stand-ins and against a local registry; the workflow itself was not run, and only a release candidate can show the rest.

This is a short record. It covers what changed after the assessment was closed and has rows for the four identifiers that were read again. **The
[assessment](threat-model-review-2026-12e.md) stays the record of release v1.0.0**: its limitation, what it did not assess, its
findings and its rows for every other identifier hold as they are written there.

## Outcome

- The release publishes a third artifact, the Helm chart, under the rule of the two images: signed and attested on its digest, then read back by
  digest by a job that cannot write, before the release page is created.
- **F-69 of the assessment is corrected.** Each job that pushes an image or the chart, and the one that creates the release, reads the list of
  releases itself and stops when the version is already published. `X.Y` goes to the highest patch of a minor version only. The row of the
  assessment keeps its date and its words.
- No new identifier is needed. The chart is in the same position as the images: whoever may push to the repository is trusted with
  its tags (F-57, accepted on 2026-12-26), and the digest is the proof. TM-60 now says so.
- No finding is new.

## Method

**The range** is `1d502ff..3483e1f`: the commits of sprint 10.3 after the one that merged sprint 10.2. The branch is merged as one commit, so the
reviewed commit is not in the history of `main`; it is the head of the parts that change the workflow, the chart, the command line and the guides.

**What was read in full:** `release.yml`, the change of `ci.yml` and `dependabot.yml`, the five scripts of `.github/scripts`, the change of
the chart, `test/chart/registry.sh` with its Compose file, the change of `cmd/pandokos/usage.go` and `internal/cli/cli.go`, the tests of the
release, and the changes of the container guide, the Kubernetes guide, `CONTRIBUTING.md`, `SECURITY.md`, the upgrade guide and the page on stability.

**No behaviour of the product changes in the range.** In the Go code, the help names commands that existed and were not in
it, and a function returns the names of the commands to the tests. In the chart, two version
numbers and comments change. The nine values files of `ci/` were rendered with the chart of `1d502ff` and with this one: they differ in the version, in the label
of the chart and in the tag of the images only.

**Controls were removed one at a time in a scratch copy**, and the tests of the row were run. The table says which.

**What comes after the reviewed commit, in the same pull request:** the tests of the restore drill and of the upgrade, the documents of the
release, the version numbers of the release (the default images of the Compose files, the version that the recognizer reports), and the
pins of the section [Supply chain](#supply-chain). The tests change no code of the product, and the recognizer changes in that number only. The pins were moved by the reviewer,
after the reading, and nobody else had read them when this record was written.

## Findings

Findings: none

What was looked for and not found: a way to start the release from a branch or a fork; a job that pushes without asking for the list of
releases; an answer of that list that is an error and is read as empty; a tag name that becomes part of a command; a digest of the chart
that does not come from the push of the same run; a check of the chart that names its tag; a write permission in a job that verifies; a secret
in the job of `ci.yml` that a fork can run; a file in the package that is not meant for it.

## Status of the identifiers read again

| ID | Status | Proof checked | Note |
|---|---|---|---|
| TM-51 | proved | run without the control | Noticed: an action pinned by tag (`repo.TestActionsPinned`), the new registry image without a digest (`repo.TestEverythingPinned`), its directory not under automated update (`repo.TestDependabotCoverage`) |
| TM-60 | proved; residual accepted | run without the control | The words now cover the chart. Noticed: a published version not refused, a list of releases that cannot be read taken as empty, the job of the chart that does not ask (`repo.TestPublishedReleaseIsNotPushedAgain`); `X.Y` that always moves (`repo.TestLatestNamesTheHighestVersion`); the chart pushed before the images are verified, a page that does not wait for the check of the chart, a run that cancels another, a verifying job that can write, an image or the chart not signed, a signature checked by tag (`repo.TestReleaseJobsAndTheirPermissions`); a version that differs from the tree, a push that does not say a digest (`repo.TestChartIsReleasedAsTheTreeSays`); a chart taken by tag, its images not compared (`repo.TestPublishedChartIsCheckedByWhatItHolds`); a digest of the image that the chart ignores (`chart.TestImageByDigest`) |
| TM-69 | proved | read | The chart is now public as a package. It was made and listed: templates, values, schema and README, no values file of `ci/`. Its render did not change (Method). `chart.TestRenderedObjects` and the rest of the suite pass with both Helm versions |
| TM-118 | proved | run without the control | Noticed: the job of the recognizer's image that does not ask for the list of releases (`repo.TestPublishedReleaseIsNotPushedAgain`), its image not signed, its base image without a digest (`repo.TestRecognizerPipeline`, `repo.TestRecognizerIsPinned`). The rest of the row is not in the range |

## Residual exposures

Those of the [assessment](threat-model-review-2026-12e.md#residual-exposures) stay, with their dates. For this range:

- **The write role of the repository is a trusted position** (F-57, accepted on 2026-12-26). It now covers the package of the chart. The registry accepts a
  second push over a version of the chart, so what protects a published version is the list of releases, which the same role can change.
- **The refusal of a second run is in the workflow of the tagged commit.** It holds for the tags from v1.0.0 on.
- **The images and the chart are public before the last checks.** A version without a release page did not pass them or is still being checked. The
  container guide says so. After a run that failed, a second one gives the same version other digests; the page states those of the last run.
- **The digest of the chart does not fix the images.** The chart names them by tag unless `image.digest` and `recognizer.image.digest` are set. The
  [Kubernetes guide](../operations/kubernetes.md) and the [recognizer guide](../operations/recognizer.md) say to run by digest.

## Supply chain

### Known vulnerabilities, on 2026-12-27

| What | How | Result |
|---|---|---|
| The Go code and what it reaches, the tests included | `make vuln` (govulncheck v1.9.0, go1.27.5), root module and `test/sdk` | No vulnerabilities found |
| The binary of Pandokos, built on the host | grype 0.124.0, database of 2026-12-26 | none |
| The base image of Pandokos, by its pinned digest | the same | none |
| The base image of the recognizer, by its pinned digest | the same | none with a fix; **34 of severity high or critical without one in Debian 13**, one of them critical |
| The locked Python packages of the recognizer and of the build of its model | the same, and the OSV database for each package | none |
| The packages of the TypeScript tests | the same | none |

**The two images themselves were not built or scanned here**: the build has no network in this environment. The jobs `image` and `recognizer`
of the CI build and scan them, and the release scans what it pushed.

**The vulnerabilities without a fix do not stop the CI or a release**, which count those with a fix. The pinned digest is
the newest of that base image. The critical one, CVE-2026-19445, is in the TLS server of Python and needs a program that sets `sni_callback`;
the recognizer does not set it. The others are in the libraries for XML, SQLite, Kerberos, terminals and mount tools, in the C and C++ libraries, in
OpenSSL and in other modules of Python. The code of the recognizer imports none of the modules for XML, HTML, SQLite and archives. The others were not
examined one by one.

### The pins against the newest patch

"Patch" is the newest one of the pinned minor version. Digests were compared with the registry for every image that a Dockerfile, a workflow or a Compose file
names, and all are those that the registry has for the tag today.

| Pin | Pinned | Newest patch | Taken |
|---|---|---|---|
| Go of the release | 1.27.5 | 1.27.5 | |
| Go of the lint job and of the oldest leg of the tests | 1.26.11 | 1.26.12 | **yes**: it corrects five vulnerabilities of the standard library. Nothing that is released is built with it |
| PostgreSQL | 16.16, 17.12, 18.7, 19.0 | the same | |
| Valkey | 8.1.13, 9.2.2 | the same | |
| Helm 4, Helm 3 | 4.3.2, 3.22.1 | 4.3.3, 3.22.2 | **yes** |
| kubectl | 1.37.3 | 1.37.4 | no: only the cluster suite uses it, and that was not run here |
| Images of the Kubernetes nodes | 1.35.8, 1.37.0 | the same, of those that kind publishes | |
| kind, kubeconform | 0.33.0, 0.8.0 | the same | |
| cosign, in the release | 3.1.4 | 3.1.7 | no: only a release shows that signing works. The OSV database has no vulnerability for 3.1.4 |
| Base images: distroless static and python3, Python 3.13, Go | by digest | the same digests | |
| BuildKit, registry, HAProxy, Traefik, PgBouncer, OpenBao, Vault, Hydra, Keycloak, authentik, OpenTelemetry collector, Prometheus, Grafana | 0.35.2, 3.1.5, 3.5.1, 3.8.3, 1.26.2, 2.7.4, 2.2.3, 26.2.0, 26.8.4-2, 2026.11.1, 0.167.0, 3.17.0, 13.4.1 | the same | |
| The twelve actions | by commit | the newest release of each | |
| Python packages of the recognizer | numpy 2.5.5, onnxruntime 1.32.0, tokenizers 0.23.3 | the same | tokenizers 1.0 is a new major version, for after v1.0 |
| Go modules | `go.mod` | none; pgx has a new minor version, one day old | |

The commands: `https://go.dev/dl/?mode=json`; the tags of Docker Hub and of quay.io through their API; `docker buildx imagetools inspect <image>` for the
digests; `git ls-remote --tags` for what is released on GitHub, the actions included; `https://get.helm.sh/helm-<version>-linux-<arch>.tar.gz.sha256sum` for the
checksums of Helm, compared with those of the four files downloaded; `https://pypi.org/pypi/<package>/json`; `go list -m -u all`.

With the new Helm versions the suite of the chart passed on both, and `test/chart/registry.sh` published the chart to a local registry, pulled it by digest
and found it equal to the directory. The installation in a cluster with Helm 4.3.3 is for the job `kind` of the CI.

## Not reviewed

- **The workflow was not run.** That the token of the repository may create the package of the chart, that Helm reads the login of the action, and that
  `gh attestation verify` takes a chart: a release candidate shows it.
- **The settings on GitHub**: the rules on tags and branches, the visibility of the packages, who has the write role.
- **A cluster**: the chart was rendered and not installed. The upgrade that does not roll was not tried with the published chart.
- **The guides as procedures**: they were read for what they say on security, not followed. The restore drill and the upgrade suite are run on the final tree by
  another reviewer.
- **The tests of the reference and of the stable names** were not read for this record. They hold documents and names, not a control of the model.
- **When a second minor version is supported**, from v1.1.0 on, the nightly run scans the image that `latest` names and the code of `main`, and not the minor version
  before. It has no effect while 1.0 is the only supported one.
- Everything that the [assessment](threat-model-review-2026-12e.md#not-assessed) lists as not assessed, identity and sessions first.
