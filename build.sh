#!/bin/sh
# Builds the plugin's .deb in containers; the same commit gives the same bytes.
#   ./build.sh
# BUILD_HOST=user@host builds there over SSH; BUILD_WRAP goes before docker.
# KERNEL_DL=DIR (on the build host) may hold the MOS kernel trees, to save the download.
# Writes dist/synology-hardware-VERSION-1+mos-plugin_amd64.deb and its .md5.
set -eu
cd "$(dirname "$0")"
node=node:22-bookworm-slim@sha256:c88745c2d38bc82ba20d2bdfdb18423b1d2b8968dbcfc6dbae140044ed14b31e
golang=golang:1.27-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e
debian=debian:trixie@sha256:db311a288aef4e4e0a3c2c1de9a948150774c7a16ac449fc117c899faff8902c
limits="--memory=1500m --memory-swap=1500m"
# MOS reinstalls a plugin at boot only from a folder named by three numbers, and that
# name is the release tag: tag the release exactly as the version here.
version=$(sed -n "s/^ *version: '\([0-9]*\.[0-9]*\.[0-9]*\)',$/\1/p" page/plugin.config.js)
[ -n "$version" ] || { echo "page/plugin.config.js needs a version N.N.N" >&2; exit 1; }
epoch=${SOURCE_DATE_EPOCH:-$(git log -1 --format=%ct)}
mkdir -p dist
tmp=$(mktemp -d dist/build.XXXXXX)
trap 'rm -rf "$tmp"' EXIT

on() { # a command, here or on the build host
	if [ -n "${BUILD_HOST:-}" ]; then ssh "$BUILD_HOST" "${BUILD_WRAP:-} $1"; else sh -c "${BUILD_WRAP:-} $1"; fi
}

tar -c page/package.json page/package-lock.json page/plugin.config.js page/vite.config.js page/index.html page/src --transform='s,^images/synology-hardware\.png$,page/public/icon.png,' images/synology-hardware.png |
	on "docker run --rm -i $limits $node sh -euc 'mkdir /w; cd /w; tar x; cd page; npm ci --no-audit --no-fund >&2; npm run build >&2; tar c dist'" >"$tmp/page.tar"

# The driver, one build per kernel listed in driver/kernels.
mount=${KERNEL_DL:+-v $KERNEL_DL:/dl:ro}
grep -v '^#' driver/kernels >"$tmp/kernels"
while read -r kernel sha; do
	mkdir -p "$tmp/modules/$kernel"
	tar -c driver |
		on "docker run --rm -i $limits --cpus=2 $mount -e SOURCE_DATE_EPOCH=$epoch $debian sh -euc 'mkdir /w; cd /w; tar x; sh driver/build.sh $kernel $sha'" \
			>"$tmp/modules/$kernel/synology_dx.ko"
done <"$tmp/kernels"

deb=synology-hardware-$version-1+mos-plugin_amd64.deb
tar -c LICENSE go.mod main.go internal udev.rules -C "$tmp" page.tar modules |
	on "docker run --rm -i $limits -e V=$version -e E=$epoch -e D=$deb $golang sh -euc 'mkdir /w; cd /w; tar x
		mkdir -p root/DEBIAN root/usr/bin/plugins root/usr/lib/mos-synology-hardware root/usr/share/doc/mos-synology-hardware root/var/www/mos-plugins root/lib/udev/rules.d
		cp udev.rules root/lib/udev/rules.d/90-mos-synology-hardware.rules
		CGO_ENABLED=0 GOARCH=amd64 go build -p 2 -trimpath -buildvcs=false -ldflags=\"-s -w -buildid=\" -o root/usr/bin/plugins/mos-synology-hardware . >&2
		tar -xf page.tar; cp -R dist/synology-hardware root/var/www/mos-plugins/
		cp -R modules root/usr/lib/mos-synology-hardware/
		cp LICENSE root/usr/share/doc/mos-synology-hardware/copyright
		printf \"%s\\n\" \"Package: mos-synology-hardware\" \"Version: \$V-1+mos-plugin\" \"Architecture: amd64\" \"Maintainer: luuvasara <dev@localhost>\" \"Description: Synology DS2415+ and DX1215 bays, lights and readings\" >root/DEBIAN/control
		find root -type d -exec chmod 755 {} +
		find root -type f -exec chmod 644 {} +
		chmod 755 root/usr/bin/plugins/mos-synology-hardware
		find root -exec touch -h -d @\$E {} +
		SOURCE_DATE_EPOCH=\$E DPKG_DEB_THREADS_MAX=1 dpkg-deb --root-owner-group -Zxz --build root \$D >&2
		cat \$D'" >"dist/$deb"
(cd dist && md5sum "$deb" | awk '{print $1}' >"$deb.md5" && sha256sum "$deb")
