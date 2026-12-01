# Fleet Config Sync (`fleetsyncd`)

Upgrading from DSC Registry? Follow the [migration guide](docs/migration.md).

`fleetsyncd` is a small, independent Go service that synchronizes Fleet Config desired-state configurations to an existing local `dscd` reconciler and uploads `dscd` results to Fleet Config.

**Status:** Stage 4 adds native Windows service support, systemd/DEB/RPM/MSI
packaging, disposable-host installation checks and real cross-service integration
coverage. Native Linux/Windows checks, real `dscd` protection roundtrips and
package lifecycle jobs pass in CI. Actual reboot and target-deployment acceptance
remain required; this is **not yet a v1 production-readiness declaration**.

## Responsibilities

- Register a new machine with a time-limited Fleet Config registration token and securely provision the local service configuration and machine API key.
- Authenticate to [`fleetcfgd`](https://github.com/Bpoe/fleetcfg) with the **machine API key** over HTTP or HTTPS.
- Poll `GET /v1/agent/configurations` conditionally with the machine ETag and respect `Cache-Control`.
- Publish `.json` DSC templates and optional `.parameters.json` sidecars into the dedicated `config.d/fleetsync/` directory.
- Observe `dscd`'s atomic result-file publications using a filesystem watcher and upload the latest available result through the Fleet Config machine API.
- Persist minimal revision/ETag state; allow `dscd` to continue offline.

**Not responsible for:** executing DSC, creating registration tokens, re-registering machines, rotating credentials, interpreting resource compliance, managing local non-Fleet Config configurations, or guaranteeing delivery of every historical execution report.

## Components

```text
Fleet Config (`fleetcfgd`)
       ^ HTTP(S) machine API
       |
  `fleetsyncd`
       | file publication / result observation
       v
`dscd` (independent, preexisting local reconciler)
```

## Linux default paths

```text
/etc/dsc/fleetsyncd.json                       # service configuration
/etc/dsc/fleetsyncd.key                        # machine API key (root-owned, 0600)
/etc/dsc/config.d/fleetsync/
    machine.etag                                # exact committed HTTP ETag including quotes
    docker.json                                 # managed DSC template
    docker.parameters.json                      # optional direct parameter mapping
    .docker.revision                            # Fleet Config content revision UUID
/var/lib/dsc/results.d/fleetsync/
    docker.json.result.json                     # produced by dscd
```

Windows counterparts live under `%ProgramData%\dsc\` (including `config.d\fleetsync\` and `results.d\fleetsync\`). The config/API key file uses restricted ACLs. The service account must have permissions appropriate for managing the directory and result snapshots.

`machine.etag` is an HTTP cache validator, **not** the integer machine configuration revision. Per-unit `.NAME.revision` contains the opaque per-configuration content revision; neither is a `dscd` execution hash.

## Build and run the synchronizer

Use Go 1.27 or newer. External Go modules are `golang.org/x/sys` for Windows
handle-relative creation/private ACLs and terminal modes, `golang.org/x/term` for
registration terminal detection, and `github.com/fsnotify/fsnotify` for
native filesystem notifications (inotify on Linux, ReadDirectoryChangesW on Windows).

```sh
go build -o fleetsyncd ./cmd/fleetsyncd
./fleetsyncd -config /etc/dsc/fleetsyncd.json
```

On Windows, from PowerShell:

```powershell
go build -o fleetsyncd.exe .\cmd\fleetsyncd
.\fleetsyncd.exe -config "$env:ProgramData\dsc\fleetsyncd.json"
```

Register interactively as root (Linux) or from an elevated Administrator
terminal (Windows), using a registration token supplied by a Fleet Config administrator:

```sh
sudo fleetsyncd register foobar --server https://fleetcfg.example.internal
# Registration token: (input is not echoed)
sudo systemctl start fleetsyncd
```

```powershell
& "$env:ProgramFiles\fleetsyncd\fleetsyncd.exe" register foobar --server https://fleetcfg.example.internal
Start-Service fleetsyncd
```

For noninteractive automation, read one token line from a protected secret file;
never pass a token as an argument:

```sh
# In a root shell with access to the protected secret file:
fleetsyncd register foobar --server https://fleetcfg.example.internal --token-stdin < /run/secrets/fleetcfg-registration-token
```

```powershell
# In an elevated terminal:
Get-Content -LiteralPath 'C:\secure\fleetcfg-registration-token' |
    & "$env:ProgramFiles\fleetsyncd\fleetsyncd.exe" register foobar --server https://fleetcfg.example.internal --token-stdin
```

Registration creates the platform-default `fleetsyncd.json` and
`fleetsyncd.key` shown above. `--config <absolute-path>` changes the JSON
destination and places `fleetsyncd.key` beside it; all other paths retain
platform defaults. Files are root-owned mode 0600 on Linux, or protected by
SYSTEM/Administrators-only ACLs on Windows. Unsafe ancestors and existing
destinations are refused before contacting Fleet Config. The command never
installs/starts a service, installs DSC/`dscd`, or saves a machine ID file.
Registration needs Fleet Config PR 15 (merged) or a later compatible release.
If the response is lost or local persistence fails after remote registration,
ask an administrator to recover the machine key; do not blindly register again.
See [deployment.md](docs/deployment.md) for permissions and recovery.

Manual configuration with a separately issued machine key is still supported.
Never put a key in JSON, command-line arguments or source control. The daemon reads
the key at startup; restart after administrator-managed key rotation.
`-config` defaults to the platform service-config path above. `-help` prints
usage; `-version` identifies the build. Ctrl+C, and SIGTERM on Linux, cancel requests and waits. Logs are JSON on
stderr; startup/validation failures exit nonzero, while HTTP failures back off.
Windows SCM stop/shutdown cancels both loops; installed-service JSON logs go to
the Application Event Log (`fleetsyncd`, event ID 1). Foreground and service
shutdown allow 30 seconds for cleanup before exiting nonzero.

See [deployment.md](docs/deployment.md) for package builds, installation,
protected credential provisioning, upgrade/uninstall behavior and acceptance
checks. Linux DEB/RPM packages require the `dscd` (DSC Reconciler) package version 0.0.7 or newer;
Windows MSI requires DSC and `dscd` to be installed separately. Packages do not
automatically register a machine or ship a key or active configuration file.

`serverUrl` is required and must be an HTTP or HTTPS origin, with no credentials,
non-root path, query or fragment. Other fields default as shown in the
[example](examples/fleetsyncd.json), with platform-specific paths. All paths
must be absolute; input/result directories may be absent. HTTP is fully supported
for any valid hostname or IP address, with no opt-in flag or setting. For example,
`{"serverUrl":"http://fleetcfg.internal:8080"}` is a valid minimal configuration,
and `fleetsyncd register foobar --server http://fleetcfg.internal:8080` registers
over HTTP without extra flags.

**HTTPS is recommended** because it protects registration tokens and machine API
keys in transit. HTTP is unencrypted; registration prints one warning to stderr
before reading the token, without confirmation or blocking. HTTPS registration
prints no transport warning, and normal daemon polling/report uploads do not
repeat it. TLS certificate/hostname verification stays enabled for HTTPS, and
redirects are never followed for either transport.

`requestTimeoutSeconds` is 1-300 (default 30); `pollFallbackSeconds` is 5-3600
(default 300). Unknown properties in the local `fleetsyncd.json` settings file
are ignored for forward and backward compatibility, including objects, arrays
and nulls. Omitted recognized settings retain their defaults; recognized settings
with nulls, incorrect types or invalid values are rejected. Malformed JSON and
duplicate properties are rejected, including within unknown values.
Config files are limited to 64 KiB and key files to 8 KiB.
This compatibility behavior does not change Fleet Config API payload or DSC document
validation.
Cache/retry policy and response limits are documented in [protocol.md](docs/protocol.md).

The first poll uses `config.d/fleetsync/machine.etag` if present. Missing cache
means an unconditional GET; malformed/unreadable cache is a startup error.
A fully validated 200 publishes additions/updates and removes absent managed
units. Only after the whole collection succeeds does `machine.etag` advance,
on disk and in memory. A partial failure leaves the previous validator and
retries without rollback. A valid empty 200 removes all managed units; a 304,
invalid response or HTTP failure never deletes cached desired state.

Only `fleetsyncd` may write `configDir/fleetsync`. The configured roots and
their ancestors are trusted administrator-provisioned paths. Managed entries
must be regular files/directories, not symlinks or reparse-point redirects.
Unexpected input entries fail application rather than being deleted.
Abandoned agent staging files are cleaned on the next 200. Sibling input and
result subtrees are untouched.

New managed directories use Linux mode 0700; templates, parameters, revisions
and ETags use 0600. On Windows, newly created managed directories and files have
protected ACLs allowing only the service identity, SYSTEM and Administrators.
Existing directory ACLs/modes and configured roots are not rewritten.
Run `dscd` with the same identity (or appropriate privileged access) and protect
the configured roots from other writers.

Updates stage and flush private files, remove the protected old template,
remove its parameters/result, then publish parameters and revision before the
new template. Linux uses cooperative exclusive flock with opened-file identity
verification; Windows respects `dscd`'s denied write/delete sharing. Contention
uses cancellable 25-250 ms backoff. Other filesystem failures use the poll
loop's failure backoff. This is retryable ordered publication, not multi-file
crash atomicity or a sudden-power-loss guarantee. After local out-of-band file
loss, a 304 alone cannot repair the collection: invalidate the cache while the
daemon is stopped or wait for a desired-state change.

Results use an independent notification-driven loop. Startup and watcher-recovery
scans cover files published before subscriptions were established. Missing result
directories are observed through ancestor watches until they appear; no results
directory or file is created by the watcher, and there is no periodic results
polling loop. Duplicate create/write/rename notifications coalesce for 100 ms;
only complete, confined `NAME.json.result.json` destinations are read.

Snapshot reads share the publisher's per-unit gate, capturing exact result bytes
with `.NAME.revision`. Upload HTTP never holds that gate. An already captured old
report may finish after an update or removal, with its original revision.
`inputHash`, optional/null fields, embedded paths and resource results are never
rewritten or used to infer revision/compliance.

The report API receives an immutable JSON wrapper containing the unmodified
result. A documented [UUIDv5 derivation](docs/protocol.md#upload-identity-and-exact-bytes)
keeps retries and process restarts idempotent. `201` and duplicate `200` both
succeed. Invalid/conflicting reports (`400`/`409`) stop retrying unchanged content
until restart; authentication, transport, rate-limit and server failures back off
with `Retry-After`. A newer local result supersedes failed work at the next
attempt. Only notification names, latest IDs and retry deadlines live in memory:
there is no outbox, upload ledger or report-history queue. While offline, `dscd`
continues locally, and intermediate executions may be lost. See the protocol for
size limits, retry bounds and other HTTP statuses.

```sh
go test ./...
go vet ./...
go test -race ./...
```

Run `gofmt` on changed Go sources. Race tests require a supported C toolchain
and cgo enabled. CI checks formatting, tests, vet, race tests and native builds
on Linux and Windows, plus a Windows cross-build from Linux. Deployment CI also
builds pinned real Fleet Config/reconciler peers and runs native roundtrips with DSC
3.3.0, then exercises package install/repair/upgrade/uninstall on disposable
hosts. Tagged releases require all these jobs before publishing packages.
Linux DEB/RPM packages target amd64 and arm64; Windows MSI remains x64.
The package matrix runs lifecycle checks on native amd64 and ARM64 Linux
runners. RPM lifecycle checks run in Fedora without systemd; Debian checks
exercise real systemd. Both architectures are included in release packages and
checksums. A green cross-build alone is never native runtime evidence.

Publisher tests include separate-process OS protection, abrupt process exits
at publication boundaries, restart/retry, incomplete collections, private
permissions, path confinement, stale-inode rejection on Linux and Fleet Config
200/304/error-to-filesystem coverage. Windows symlink tests require the OS
privilege to create symlinks. Tests using default paths can require an isolated
`ProgramData` environment value if the real installation is inaccessible.
Result tests cover real envelope shapes, null/absent fields, exact-byte uploads,
stable UUIDs, restart deduplication, native notifications, coalescing, directory
creation/replacement, watcher overflow/closure recovery, offline latest-only
behavior, HTTP response policy, cancellation, concurrent atomic snapshots, and
polling/publication while an old report upload is blocked. Fixtures under
`testdata/results` follow the upstream schema; the null-optionals fixture also
exercises Fleet Config-permitted optional fields and an additive field.

## Design and implementation

- [Architecture, state, lifecycle and failure rules](docs/design.md)
- [HTTP and filesystem integration contracts](docs/protocol.md)
- [Small, reviewable Copilot PR sequence](docs/implementation-plan.md)
- [First Copilot prompt](COPILOT_KICKOFF.md)
- [Coding agent instructions](AGENTS.md)
- [Example configuration](examples/fleetsyncd.json)
- [Deployment, operations and integration acceptance](docs/deployment.md)

## Cross-repository prerequisites

1. `dsc-reconciler`: current upstream source implements per-configuration protection through result publication (Linux cooperative exclusive `flock`, Windows denial of write/delete sharing). PR 2 tests reproduce that OS handshake in separate processes. Stage 4's opt-in test also holds a real DSC resource request inside real `dscd` while publication waits. Linux and Windows CI pass; compatible deployed versions and reboot acceptance remain required before v1 readiness.
2. `fleetcfg`: the former hardcoded `managed/{name}.json` report validation is removed in upstream `main` (rechecked at `5a4ddb5` and exercised with real relative-path reports on Windows). Verify the deployed Fleet Config includes the report API and path fix; never falsify an envelope to work around older servers.
3. Treat current `fleetcfg/docs/api.md` and actual server behavior as the authority for machine GET and the newer `POST /v1/agent/reports` API, including report retention and deduplication.
4. Fleet Config's current name validator accepts Windows device stems such as `con` and `nul.txt`. This client rejects them on **both** platforms, in addition to the documented Fleet Config stem grammar, rather than accepting a collection that cannot safely be published on Windows. Such a response fails validation in its entirety; upstream name alignment remains separate work.
