# Migrate the synchronization daemon to Fleet Config

The sync repository is `Bpoe/fleetsync` and the executable and service are
`fleetsyncd`. It can talk to the existing DSC Registry server and to
`fleetcfgd` at the same API origin with the same machine key. The
[server migration guide][server] covers the server and administration CLI.

## Paths to migrate

| Purpose | Legacy | Fleet Config |
| --- | --- | --- |
| Service settings | `dscregsyncd.json` | `fleetsyncd.json` |
| Default machine-key file | `dscregsyncd.key` | `fleetsyncd.key` |
| Owned subtree of `configDir` | `dscregsync/` | `fleetsync/` |
| Mirrored subtree of `resultsDir` | `dscregsync/` | `fleetsync/` |

On Linux the default settings and key are in `/etc/dsc`, `configDir` is
`/etc/dsc/config.d`, and `resultsDir` is `/var/lib/dsc/results.d`. On Windows
the parent is `%ProgramData%\dsc`, with `config.d` and `results.d` under it.
Use the configured roots if they differ. Keep the shared roots and settings
used by `dscd` and any unrelated configurations.

1. Record the paths, any service overrides and current service states. Stop
   the old sync daemon and disable its automatic startup. Stop `dscd`
   temporarily and wait for both processes to exit before touching either
   managed tree. Back up the settings, machine key, managed inputs and results
   in a protected location **outside** `configDir` and `resultsDir`. The
   reconciler discovers configuration files recursively.
2. On Linux, use `sudo systemctl disable --now dscregsyncd.service`, then
   `sudo apt remove dscregsyncd` or `sudo rpm -e dscregsyncd`. For a manual
   install, remove the old unit and reload systemd. Remove any legacy
   scheduled jobs or restart automation. The new DEB/RPM conflicts with the
   old package, and the systemd units conflict with each other.
   On Windows, disable and stop `dscregsyncd` and install a Fleet Config Sync
   MSI with a higher MSI product version. It uninstalls the old MSI and
   removes the old service. Stop and delete a manually registered legacy
   service before installing. Check that the old service registration is
   gone. Keep both daemons stopped until the paths below are ready. If the
   Windows upgrade is interrupted, complete the migration before rebooting or
   starting the new service.
3. Check that neither new managed subtree exists. If both names already
   exist, leave both daemons stopped, move both candidates outside the
   reconciler roots, and recover the authoritative set from a consistent
   backup. Do not merge trees. Rename the old subtree in each parent
   directory to `fleetsync` as a single same-filesystem move. Move the entire
   subtree, including hidden `.NAME.revision` files, `machine.etag`,
   parameter sidecars and result JSON files. If resuming a partial migration,
   verify the contents at each destination before doing the remaining moves.
   Preserve names within each subtree, contents, ownership, and ACLs.
4. Rename the machine key and configuration files. If `apiKeyFile` is
   explicitly set, make it point to the renamed key, or keep the original
   custom key path. The new daemon reads either `serverUrl` or the legacy
   `registryUrl` in that JSON. Use one of the two fields. Keep the legacy
   spelling if the same settings file needs to work after rollback. Keep the
   logs and credentials private, and reuse the existing key and machine
   identity. The `register` command creates a new machine.
5. Install the new DEB/RPM after moving the state, or finish the MSI upgrade.
   Reapply required overrides to `fleetsyncd`. Verify that only the new
   managed subtree is present in each root and that the old service is absent
   or disabled. Start `fleetsyncd` and resume `dscd` in its previous
   configuration. Check the new service log for a successful poll and
   confirm only one copy of each managed configuration is visible to
   `dscd`. An unchanged server collection can return 304 on the first poll
   because the moved `machine.etag` is reused. The moved reports keep their
   original envelope bytes and upload IDs, including the paths written by
   the old reconciler runs. Later runs write the new relative paths.

If a legacy subtree is still present, `fleetsyncd` refuses to start or apply
a collection. Stop both daemons and finish the offline move before retrying.

## Rollback

Stop and disable the new sync daemon and stop `dscd`. Remove the new package
or MSI before reinstalling the legacy one. Reverse the moves using the current
managed trees and validation files as a unit, so cache progress made since
cutover survives. Restore the old service settings and key paths and use
`registryUrl` in the configuration consumed by the old binary. Verify the new
managed trees are absent before starting the old daemon and resuming `dscd`.

[server]: https://github.com/Bpoe/fleetcfg/blob/main/docs/migration.md
