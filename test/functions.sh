#!/bin/bash
# The functions file with a stand-in program and notify. Run it only in a
# throwaway container: it writes to the real paths.
set -u
[ -f /.dockerenv ] || { echo "run this in a container" >&2; exit 2; }
here=$(dirname "$(readlink -f "$0")")
mkdir -p /usr/bin/plugins /usr/local/bin
cat >/usr/bin/plugins/mos-synology-hardware <<'S'
#!/bin/sh
echo "bin $*" >>/tmp/calls
if [ -n "${FAKE_FAIL:-}" ]; then echo '{"error":"made-up failure"}' >&2; exit 1; fi
echo '{"message":"made up"}'
S
printf '#!/bin/sh\necho "notify $*" >>/tmp/calls\n' >/usr/local/bin/notify
chmod +x /usr/bin/plugins/mos-synology-hardware /usr/local/bin/notify
. "$here/../functions"
fail=0
check() { if eval "$2"; then echo "ok: $1"; else echo "FAIL: $1"; cat /tmp/calls; fail=1; fi; }
# shellcheck disable=SC2034 # rc is read by the eval in check
go() { : >/tmp/calls; "$@" >/dev/null 2>&1; rc=$?; }

for f in install mos_start apply; do
	go $f
	check "$f applies the driver" '[ $rc = 0 ] && grep -qx "bin driver apply" /tmp/calls && ! grep -q "^notify" /tmp/calls'
done
go plugin_update
check "an update unloads the old driver before loading the new one" '[ $rc = 0 ] && [ "$(cat /tmp/calls)" = "bin driver unload
bin driver apply" ]'
export FAKE_FAIL=1
go mos_start
check "a failed load at boot is told, with the reason only" '[ $rc = 0 ] && grep -q "^notify .*-m made-up failure -p warning" /tmp/calls'
go install
check "a missing driver does not fail the installation" '[ $rc = 0 ]'
go apply
check "apply reports the failure" '[ $rc != 0 ]'
go mos_osupdate 9.9.9-mos
check "no driver for the new kernel is told" 'grep -qx "bin driver has 9.9.9-mos" /tmp/calls && grep -q "^notify .*new kernel 9.9.9-mos" /tmp/calls'
unset FAKE_FAIL
go mos_osupdate 6.18.66-mos
check "a driver for the new kernel: silent" '! grep -q "^notify" /tmp/calls'
go uninstall
check "removal unloads through the program, then takes the bay file away" '[ "$(cat /tmp/calls)" = "bin driver unload
bin bays remove" ]'
exit $fail
