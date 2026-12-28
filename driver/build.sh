#!/bin/sh
# Inside a debian:trixie container: the driver for one MOS kernel.
#   build.sh KERNEL SHA256    from the folder that holds driver/; writes the module to stdout
# SOURCE_DATE_EPOCH must be set. /dl may hold the kernel tree, to save the download.
set -eu
kernel=$1 sha=$2
: "${SOURCE_DATE_EPOCH:?}"
src=$PWD/driver/src
snapshot=20261218T000000Z
{
	sed -i -e "s|^URIs: http://deb.debian.org/debian-security|URIs: http://snapshot.debian.org/archive/debian-security/$snapshot|" \
		-e "s|^URIs: http://deb.debian.org/debian$|URIs: http://snapshot.debian.org/archive/debian/$snapshot|" \
		/etc/apt/sources.list.d/debian.sources
	apt-get -o Acquire::Check-Valid-Until=false -o Acquire::Retries=5 update -qq
	apt-get install -qq -y --no-install-recommends gcc-14 gcc make libc6-dev bc flex bison libelf-dev libssl-dev kmod xz-utils curl ca-certificates
	tree=/dl/${kernel}_amd64.tar.xz
	if [ ! -f "$tree" ]; then
		tree=/tmp/kernel.tar.xz
		curl -fsSL --retry 3 -o "$tree" "https://github.com/mos-nas/mos-kernel/releases/download/$kernel/${kernel}_amd64.tar.xz"
	fi
	echo "$sha  $tree" | sha256sum -c -
	# Only what building a module needs. One decoder thread: threaded xz takes gigabytes for this archive.
	mkdir /kernel
	tar -I 'xz -T1 --memlimit-decompress=1GiB' -xf "$tree" -C /kernel \
		--exclude='*.o' --exclude='*.ko' --exclude='*.ko.xz' --exclude='*.a' \
		--exclude='./vmlinux' --exclude='./vmlinux.unstripped' --exclude='./Documentation/*' \
		--exclude='./lib/firmware' --exclude='./arch/x86/boot/compressed/vmlinux*'
	[ "$(cat /kernel/include/config/kernel.release)" = "$kernel" ]
	cp -R "$src" /tmp/module
	KBUILD_BUILD_TIMESTAMP=@$SOURCE_DATE_EPOCH KBUILD_BUILD_USER=mos KBUILD_BUILD_HOST=mos \
		make -C /kernel M=/tmp/module CC=gcc-14 -j2 modules
	# The module names no device, so nothing loads it by itself.
	[ -z "$(modinfo -F alias /tmp/module/synology_dx.ko)" ]
	case "$(modinfo -F vermagic /tmp/module/synology_dx.ko)" in "$kernel "*) ;; *) echo "wrong vermagic" >&2; exit 1 ;; esac
	gcc-14 --version | head -1
} >&2
cat /tmp/module/synology_dx.ko
