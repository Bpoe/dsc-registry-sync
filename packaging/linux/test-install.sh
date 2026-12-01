#!/usr/bin/env bash
set -euo pipefail
[[ "${FLEETSYNC_DISPOSABLE:-}" == 1 && "$EUID" == 0 ]] || {
    echo "Requires root and FLEETSYNC_DISPOSABLE=1 on a disposable host" >&2
    exit 1
}
package="$(realpath "$1")"
upgrade="${2:-}"
if command -v fleetsyncd >/dev/null || [[ -e /etc/dsc/fleetsyncd.json || -e /etc/dsc/fleetsyncd.key ||
    -e /etc/dsc/config.d/fleetsync || -e /var/lib/dsc/results.d/fleetsync ]]; then
    echo "Refusing to touch an existing installation" >&2
    exit 1
fi
install -d -m 0700 /etc/dsc/config.d/fleetsync /var/lib/dsc/results.d/fleetsync
umask 077
printf '%s' '{"serverUrl":"https://127.0.0.1:9","requestTimeoutSeconds":1}' > /etc/dsc/fleetsyncd.json
printf 'dscm_%s.%s' "$(cat /proc/sys/kernel/random/uuid)" "$(cat /proc/sys/kernel/random/uuid)" > /etc/dsc/fleetsyncd.key
printf '{}' > /etc/dsc/config.d/fleetsync/smoke.json
printf '{}' > /etc/dsc/config.d/fleetsync/smoke.parameters.json
printf '%s' 11111111-1111-4111-8111-111111111111 > /etc/dsc/config.d/fleetsync/.smoke.revision
printf '"preserved"' > /etc/dsc/config.d/fleetsync/machine.etag
printf '{}' > /var/lib/dsc/results.d/fleetsync/smoke.json.result.json
manifest="$(mktemp)"
files=(/etc/dsc/fleetsyncd.json /etc/dsc/fleetsyncd.key
    /etc/dsc/config.d/fleetsync/smoke.json /etc/dsc/config.d/fleetsync/smoke.parameters.json
    /etc/dsc/config.d/fleetsync/.smoke.revision /etc/dsc/config.d/fleetsync/machine.etag
    /var/lib/dsc/results.d/fleetsync/smoke.json.result.json)
sha256sum "${files[@]}" > "$manifest"
installed=0
remove_package() {
    if [[ "$package" == *.deb ]]; then dpkg --purge fleetsyncd; else rpm -e fleetsyncd; fi
}
cleanup() {
    status=$?
    if [[ "$status" != 0 && -d /run/systemd/system ]]; then
        systemctl show fleetsyncd --property=ActiveState,SubState,Result,NRestarts
        journalctl -u fleetsyncd --no-pager -n 80
    fi
    if [[ "$installed" == 1 ]]; then remove_package; fi
    rm -f "$manifest" "${files[@]}"
    rmdir /etc/dsc/config.d/fleetsync /var/lib/dsc/results.d/fleetsync
}
trap cleanup EXIT
install_package() {
    if [[ "$1" == *.deb ]]; then dpkg --install "$1"; else rpm -U --replacepkgs "$1"; fi
}
check() {
    if [[ "$package" == *.deb ]]; then
        version="$(dpkg-query -W -f='${Version}' fleetsyncd)"
    else
        version="$(rpm -q --qf '%{VERSION}' fleetsyncd)"
    fi
    [[ "$(fleetsyncd -version 2>&1)" == "fleetsyncd v$version" ]]
    sha256sum --check --status "$manifest"
    for file in "${files[@]}"; do
        [[ "$(stat -c '%a:%U:%G' "$file")" == 600:root:root ]]
    done
    if [[ -d /run/systemd/system ]]; then
        systemctl is-enabled --quiet fleetsyncd
        systemctl start fleetsyncd
        systemctl is-active --quiet fleetsyncd
        systemctl restart fleetsyncd
        systemctl is-active --quiet fleetsyncd
        systemctl stop fleetsyncd
        ! systemctl is-active --quiet fleetsyncd
        [[ "$(systemctl show fleetsyncd --property=Result --value)" == success ]]
        [[ "$(systemctl show fleetsyncd --property=NRestarts --value)" == 0 ]]
        # Separate clean lifecycle scenarios must not share systemd's start counter.
        systemctl reset-failed fleetsyncd
    fi
    sha256sum --check --status "$manifest"
}
install_package "$package"
installed=1
check
install_package "$package"
if [[ -d /run/systemd/system ]]; then
    ! systemctl is-active --quiet fleetsyncd
fi
check
if [[ -n "$upgrade" ]]; then
    if [[ -d /run/systemd/system ]]; then systemctl start fleetsyncd; fi
    install_package "$(realpath "$upgrade")"
    if [[ -d /run/systemd/system ]]; then systemctl is-active --quiet fleetsyncd; fi
    check
fi
remove_package
installed=0
sha256sum --check --status "$manifest"
[[ ! -e /usr/bin/fleetsyncd && ! -e /usr/lib/systemd/system/fleetsyncd.service ]]
