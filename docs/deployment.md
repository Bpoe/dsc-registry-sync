# Deployment and operations

## Release scope and prerequisites

Packages target Linux amd64/arm64 and Windows x64. Linux DEB/RPM packages declare
a required dependency on `dscd` (DSC Reconciler) version 0.0.7 or newer.
On Windows, install a compatible
independent `dscd` and DSC separately. Both daemons must use the same `config.d` and
`results.d` roots and compatible identities: packaged defaults are root on
Linux and LocalSystem on Windows. No service dependency forces `dscd` to start
first: synchronization, offline reconciliation and watcher recovery are
independent. Only one `fleetsyncd` may own a managed subtree.

The installer owns the executable, service registration, license and (Linux)
an example under `/usr/share/doc/fleetsyncd`. It never owns or overwrites a live
JSON config, machine key, managed inputs, revisions, ETag or results.
Uninstall, including Debian purge, **retains all provisioned data** and does not
undo DSC changes or revoke the Fleet Config key. Revoke keys separately when retiring
a machine. Remove retained data only after stopping both daemons and deciding
whether offline reconciliation should continue.

The package scripts do not rewrite existing data-directory permissions. New
Linux service roots use 0700; `register` creates missing credential parents
privately and verifies existing directories without rewriting their permissions.
The daemon still creates new
managed entries privately, but cannot make an insecure administrator-owned
ancestor safe. Roots/ancestors must not be writable by untrusted users or
redirected through untrusted symlinks/reparse points.

## Linux

Install the `.deb` with `apt install ./fleetsyncd_VERSION_amd64.deb`, or the
`.rpm` with `dnf install ./fleetsyncd-VERSION-1.x86_64.rpm`.
For ARM64, use `fleetsyncd_VERSION_arm64.deb` or
`fleetsyncd-VERSION-1.aarch64.rpm` instead.
Ensure `dscd` and its dependencies are available from your configured package
repositories, or install compatible local packages first. `apt` and `dnf`
resolve the required `dscd` dependency; direct `dpkg`/`rpm` installation requires
it to be installed already.
Packages enable `fleetsyncd.service`. On an unprovisioned host systemd skips
startup because `/etc/dsc/fleetsyncd.json` is absent.

For initial provisioning, obtain a time-limited registration token from a Fleet Config
administrator (the server must include Fleet Config PR 15). Run as root:

```sh
sudo fleetsyncd register foobar --server https://fleetcfg.example.internal
# Registration token: (no echo)
```

This one-shot command creates `/etc/dsc/fleetsyncd.json` using the existing
defaults and `/etc/dsc/fleetsyncd.key` containing only the returned machine key.
Both are root-owned mode 0600; newly created parents use 0700. Existing parents
must be root-owned and not group/world writable. Root-owned sticky ancestors
such as `/tmp` are allowed, but the credential parent itself must not be
group/world writable. Symlinks, unsafe redirections and existing config/key
destinations are rejected. Fix unsafe directories deliberately; registration does
not change shared DSC directories' ownership or permissions.

For automation, use a protected secret file in a root shell:

```sh
fleetsyncd register foobar --server https://fleetcfg.example.internal --token-stdin < /run/secrets/fleetcfg-registration-token
```

`--token-stdin` reads one line without prompting, accepting LF, CRLF or EOF.
Empty tokens are rejected. Never put the token itself on the command line.
Registration does not install or start any service; start the existing package's
service after successful provisioning:

```sh
sudo systemctl start fleetsyncd
sudo systemctl status fleetsyncd --no-pager
sudo journalctl -u fleetsyncd --no-pager
/usr/bin/fleetsyncd -version
```

The unit uses umask 0077, `NoNewPrivileges`, a read-only system filesystem,
private temporary storage and protected home directories. Its only writable
system paths are `/etc/dsc/config.d` and `/var/lib/dsc/results.d`.
For custom roots, provision them privately and add a systemd drop-in with the
appropriate `ReadWritePaths`; `ProtectHome` must also be considered for
home-backed paths. Changing the service JSON path requires an `ExecStart`
override and an updated `ConditionPathExists`. Do not remove hardening globally
just to hide permission failures.

Upgrades try-restart an active daemon without starting an administrator-stopped
one. Removal stops/disables only this service. The 40-second systemd stop timeout
exceeds the daemon's 30-second cleanup deadline.

## Windows

Run the MSI elevated, for example:

```powershell
$process = Start-Process msiexec.exe -ArgumentList '/i "C:\packages\fleetsyncd-1.0.0-windows-amd64.msi" /qn /norestart' -Wait -PassThru
if ($process.ExitCode -notin @(0, 3010)) { throw 'MSI installation failed' }
```

It installs `%ProgramFiles%\fleetsyncd\fleetsyncd.exe`, registers the automatic
LocalSystem service and Application Event Log source `fleetsyncd`, and configures
five-second failure recovery. The executable directory is writable only by
SYSTEM/Administrators. **Install, repair and upgrade leave the service stopped**:
provision/verify data, then explicitly start it. Automatic startup applies on
subsequent boots. Recovery on handled nonzero SCM exits is configured, but Windows
may require the next system boot to activate that failure-policy flag.

From an elevated Administrator terminal, register and then start the existing
service:

```powershell
& "$env:ProgramFiles\fleetsyncd\fleetsyncd.exe" register foobar --server https://fleetcfg.example.internal
# Registration token: (no echo)
Start-Service fleetsyncd
```

For automation, load the token from a restricted file rather than an argument:

```powershell
Get-Content -LiteralPath 'C:\secure\fleetcfg-registration-token' |
    & "$env:ProgramFiles\fleetsyncd\fleetsyncd.exe" register foobar --server https://fleetcfg.example.internal --token-stdin
```

Registration creates `%ProgramData%\dsc\fleetsyncd.json` and
`%ProgramData%\dsc\fleetsyncd.key`, with protected ACLs allowing only SYSTEM
and Administrators. Missing parents are created with the same ACL and
Administrators ownership at creation, before secrets are written. Existing
credential parents must already have trusted ownership and SYSTEM/Administrators-only
access; ancestors must not allow untrusted deletion or permission changes.
Reparse points and network volumes are refused. The command requires elevation,
never changes existing ACLs, and never overwrites existing files.

For **manual** provisioning instead, PowerShell 7 can create a new directory
with the ACL already restricted:

```powershell
$data = Join-Path $env:ProgramData 'dsc'
if (Test-Path -LiteralPath $data) { throw 'Inspect the existing shared DSC directory before provisioning' }
$acl = [Security.AccessControl.DirectorySecurity]::new()
$acl.SetSecurityDescriptorSddlForm('O:BAG:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)')
[IO.FileSystemAclExtensions]::Create([IO.DirectoryInfo]::new($data), $acl)
```

The owner is Administrators, which an elevated administrator can assign without
enabling restore privileges to impersonate SYSTEM ownership. Access remains
restricted to SYSTEM and Administrators.

If `dscd` already created the directory, inspect its owner, ACL and ancestors;
use that protected directory instead of rerunning the creation example. Restrict
access to SYSTEM/Administrators (or deliberately configured compatible service
identities), not Users/Everyone. Verify inherited and explicit permissions on
existing children too. The MSI deliberately does not change this shared tree.

Create `fleetsyncd.json` there with at least
`{"serverUrl":"https://fleetcfg.example.internal"}`. Other Windows paths default
under this directory. Copy the separately provisioned machine key from a secure
file to `fleetsyncd.key`, inheriting the restricted parent ACL. Do not overwrite
existing credentials during provisioning; do not grant ordinary users access.

```powershell
Start-Service fleetsyncd
Get-Service fleetsyncd
Get-WinEvent -FilterHashtable @{ LogName='Application'; ProviderName='fleetsyncd' } -MaxEvents 20
& "$env:ProgramFiles\fleetsyncd\fleetsyncd.exe" -version
```

SCM stop/shutdown cancels polling, upload and watcher waits. Event ID 1 contains
structured JSON including its own `level`; the Event Log entry itself uses the
information category. An incomplete shutdown returns a nonzero service exit
code for recovery instead of falsely reporting clean cleanup.
MSI uninstall stops/removes this service and its event source, not `dscd` or
`%ProgramData%\dsc`. Repair/upgrade require an explicit `Start-Service` afterward.
Packages are currently unsigned; follow organizational artifact verification and
signing policy rather than treating checksums as publisher authentication.

## Key rotation, transport and diagnosis

Ctrl+C (and SIGTERM on Linux) cancels the one-shot `register` command, including
blocked terminal or `--token-stdin` input. It restores terminal settings and
runs provisioning cleanup before exiting nonzero. Cancellation during HTTP
can leave the remote registration outcome uncertain; it does not undo a
registration already accepted by Fleet Config. If local publication has completed,
the installed configuration/key remain intact; otherwise cleanup removes only
this attempt's staging files and incomplete publications. Forced termination
(for example SIGKILL or Windows process termination) cannot run this cleanup.
Daemon and Windows service shutdown behavior is unchanged.

`register --config <absolute-path>` changes the destination JSON path and places
`fleetsyncd.key` in that same directory. Other config defaults remain unchanged;
configure the service's JSON path as described above before starting it.
No machine-ID file is written: the API key scopes all daemon API requests.

Registration preflights protected directories, creates private temporary files
and checks atomic no-overwrite publication before its single HTTP request.
The complete configuration is published last, after the key, and neither file
can replace an existing destination. Failures clean up only this attempt's
files; unrelated/concurrent files are preserved. This is not a two-file
power-loss transaction: interruption can leave protected staging files or a key
without a JSON config. Inspect such remnants as an administrator, never blindly
delete existing state or repeat registration.

A successful server response discloses the machine key only once. A network
failure, malformed success response or local persistence failure may mean the
name is already registered. The command never retries, rotates a key or deletes
a remote machine. Have a Fleet Config administrator inspect the record and issue a
replacement machine key if required, then provision manually using the existing
secure procedures. A duplicate-name (`409`) error does not change that machine.
Expired/invalid tokens (`401`) require a valid token; token creation remains a
Fleet Config administrator responsibility. Tokens and returned keys are never
printed in command output or errors.

Issue the replacement machine key through Fleet Config administration. While the old
key remains valid, prepare the replacement in a private file in the protected
key directory, stop this service, atomically replace the key file and restart.
Verify successful polling/upload through safe status logs and retained reports,
then revoke the old key. The key is read only at startup; changing it on disk
without restarting has no effect. Never place either key in a command argument,
routine logs, issue report or source control.

HTTP and HTTPS are fully supported for registration, synchronization and report
uploads, using any valid hostname or IP address. No opt-in flag or setting is
required. For example, a manual config can use
`{"serverUrl":"http://fleetcfg.internal:8080"}`, or register directly:

```text
fleetsyncd register foobar --server http://fleetcfg.internal:8080

WARNING: HTTP connections are not encrypted. Registration tokens
and machine API keys may be exposed in transit.

Registration token:
```

The HTTP warning is printed once to stderr before reading the token (also with
`--token-stdin`, which does not prompt). It requires no confirmation and does not
block registration. HTTPS registration prints no transport warning; normal daemon
polling and report uploads never repeat it. Tokens and keys are never printed.

HTTPS is recommended because it protects credentials in transit. It uses OS trust
roots and normal hostname/certificate validation. Provision the internal CA into
the service's OS trust store if necessary; there is no certificate-verification
bypass. Redirects are refused for both transports, and registration requests use
the default 30-second timeout.

Use status codes, retry delays and lifecycle events to diagnose failures.
401/403 indicate credential/role problems; 429/5xx back off without deleting
cached inputs. A 409 report identity conflict or permanent invalid report needs
investigation, not a fabricated revision/new upload ID. Filesystem failures
usually indicate unsafe entries, permissions or an incompatible reconciler.
Never attach full keys, templates, parameters, result files or resource stderr
to routine diagnostics: they can contain secrets.

Watcher recovery is notification-driven with a one-time scan after startup or
reattachment. A missing result directory is normal before first execution.
After confirmed out-of-band input loss, stop `fleetsyncd` and invalidate only
its `machine.etag` before restarting to request a complete collection; a 304
cannot repair arbitrary local deletion. Do not delete revisions or alter other
`config.d` subtrees as a troubleshooting shortcut.

## Builds, CI and acceptance evidence

Registration tests use mock Fleet Config HTTP servers and temporary directories,
not a live Fleet Config or the installed service. Native credential provisioning
coverage requires root on Linux or an elevated Administrator on Windows.
CI runs the Linux provisioning/CLI cases with `sudo` and creates a private
SYSTEM/Administrators-only Windows temporary root before the native suite.
For equivalent local Windows checks, create a protected temporary directory
using the ACL-at-creation pattern above and set `TMP`/`TEMP` to it for the test
process; a normal user-writable ancestor is intentionally rejected. Nonprivileged
test runs cover input/API behavior and privilege rejection but skip successful
credential installation. Windows race tests additionally require a C compiler.

From the repository root, with Go 1.27:

```sh
# nFPM v2.47.0 must be on PATH.
VERSION=v1.0.0 bash packaging/linux/build.sh dist
# ARM64 packages (DEB arm64, RPM aarch64):
GOARCH=arm64 VERSION=v1.0.0 bash packaging/linux/build.sh dist
```

The Linux builder defaults to amd64 and accepts only `GOARCH=amd64` or
`GOARCH=arm64`. Cross-building packages does not validate native installation.

On Windows with PowerShell 7 and the .NET SDK, the project restores WiX 7.0.0:

```powershell
.\packaging\windows\build.ps1 -Version v1.0.0 -OutputDirectory dist
```

Only stable `vMAJOR.MINOR.PATCH` versions are accepted. MSI maps directly to
`MAJOR.MINOR.PATCH`, requiring major/minor <=255 and patch <=65535.
`-version` embeds the same tag (`dev` for ordinary developer builds).
DEB/RPM and MSI builds are unsigned. Tagged deployment workflows wait for
formatting, tests, vet, race/build checks, native peer roundtrips and package
lifecycle jobs, then publish packages and SHA-256 checksums.

`packaging/linux/test-install.sh` requires root and
`FLEETSYNC_DISPOSABLE=1`; `packaging/windows/test-install.ps1` requires
elevation and `-Disposable`. **Use only disposable hosts.** Both refuse existing
installations, seed credentials/managed data, check offline service restarts,
repair/reinstall, optional upgrade and retention after uninstall. The Windows
test also checks restricted ACLs, recovery registration and redacted lifecycle
events. Independent Linux scenarios reset systemd's start counter only after a
verified successful stop with no automatic restarts; production rate limiting
is unchanged. Linux CI checks DEB under real systemd and RPM under Fedora without
systemd; the RPM test is not evidence of native systemd service operation.
Package CI checks the generated DEB/RPM dependency metadata and installs an
empty test-only `dscd` package for these isolated synchronizer lifecycle checks.
The fixture contains no reconciler binary or service; real reconciler behavior
is covered by the separate cross-service roundtrip job.
The package matrix runs these same lifecycle checks natively for Linux amd64
on `ubuntu-latest` and arm64 on `ubuntu-24.04-arm`, using each runner's native
Fedora container architecture. Release artifacts include both DEB/RPM
architectures and the Windows x64 MSI, with a combined SHA-256 manifest.
ARM64 lifecycle success requires a green run of the expanded package matrix;
the earlier CI evidence below predates ARM64 coverage.

The opt-in Go test uses real binaries, a disposable SQLite Fleet Config and real DSC:

```powershell
$env:FLEETSYNC_INTEGRATION = '1'
$env:FLEETCFGD_BINARY = 'C:\test-tools\fleetcfgd.exe'
$env:DSCD_BINARY = 'C:\test-tools\dscd.exe'
$env:DSC_BINARY = 'C:\test-tools\dsc\dsc.exe'
go test ./cmd/fleetsyncd -run '^TestRealServiceRoundtrip$' -count=1 -timeout 5m -v
```

On Linux, export the same variables pointing to Linux executables. Production
code never executes DSC: the test launches `dscd`, which executes a harmless
test-only DSC echo resource. A barrier holds real `dscd` protection during an
update; a transparent HTTP proxy delays an original upload until its desired
configuration is deleted. The test checks initial 200/304, changed parameters,
protection ordering, result generation, removed-revision acceptance, exact bytes,
200 for an exact retained-report retry, committed-validator/startup-scan recovery and
distinct executions after reconciler restart. All processes are scoped to the
test (Windows Job Objects; Linux process groups); secrets/peer output are not
printed. This is foreground cross-service integration, **not an installed-service
or whole-machine reboot test**.

CI resolves the Fleet Config repository by its numeric GitHub ID and tests its
main branch, with a review-branch override available through
`FLEETCFG_CI_REF`. The workflow records the resolved server commit and pins
the reconciler at `d6010bf737dbbbfd56d69d98d1fc20132022c8dd` and DSC at 3.3.0
with verified archive SHA-256 checksums. Fleet Config's relative-path fix is
exercised by the real report roundtrip, not worked around by rewriting envelopes.
Its Windows device-stem naming discrepancy remains documented in the protocol.

Local evidence for this stage: Windows unit tests/vet, real Windows roundtrip
with both peers and DSC, MSI build/validation, Linux and Windows binary builds,
and DEB/RPM payload creation. Local race tests are blocked by the missing C
compiler; Linux runtime is unavailable on this shared workstation.

[Deployment CI run 39366297559](https://github.com/Bpoe/fleetsync/actions/runs/39366297559)
passed native Linux/Windows Go checks (including race tests), real-peer
roundtrips, DEB/systemd lifecycle, Fedora RPM lifecycle and Windows MSI
install/repair/upgrade/uninstall. This supplies native CI evidence beyond the
local workstation's limits, but does not establish whole-machine reboot or
compatibility with different deployed peer versions.

Before declaring v1 ready, require green native Linux/Windows CI, exercise the
packages against the intended deployed Fleet Config/reconciler releases and test a
real reboot on disposable Linux and Windows machines. After reboot verify both
services start automatically, cached inputs/key/ETag survive, the first poll
uses the committed validator, and new executions replace the retained report without duplicate
unchanged snapshots. Record OS/build versions and safe status evidence; do not
claim a cross-build or a process restart proves reboot compatibility.
