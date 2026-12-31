#!/bin/sh
# Runs in a 32-bit Alpine container: puts a kernel and a small system with hov-guard in /out.
set -e
apk update >/dev/null
root=/image
mkdir -p $root/etc/apk
cp -r /etc/apk/keys /etc/apk/repositories $root/etc/apk/
apk add --root $root --initdb --no-scripts -q busybox bash git make su-exec doas
# Each package's recipe, version and the commit of Alpine's tree it was built from, for sources.sh.
awk -F: '$1 == "o" {o = $2} $1 == "V" {v = $2} $1 == "c" {c = $2} $0 == "" {print o, v, c}' \
  $(find $root -path '*apk/db/installed') >/tmp/packages
for applet in $(busybox --list-full); do
  [ -e $root/$applet ] || { mkdir -p $root/${applet%/*}; ln -s /bin/busybox $root/$applet; }
done
# Git without its network programs, and nothing that only an installer or a reader needs.
rm -rf $root/lib/apk $root/usr/lib/apk $root/var/cache/apk $root/etc/apk $root/usr/share $root/usr/libexec/git-core/git-http-* \
  $root/usr/libexec/git-core/git-remote-* $root/usr/libexec/git-core/git-imap-send $root/usr/libexec/git-core/git-daemon \
  $root/usr/lib/engines-3 $root/usr/lib/ossl-modules $root/usr/lib/bash $root/sbin/apk $root/etc/ssl
needed() { find $root -type f -perm -100 -size +4k -exec sh -c 'ldd "$1" 2>/dev/null' _ {} \; ; }
used=$(for f in $root/bin/bash $root/usr/bin/git $root/usr/bin/make $root/bin/busybox $root/usr/bin/doas $root/sbin/su-exec; do
  [ ! -e "$f" ] || LD_LIBRARY_PATH=$root/lib:$root/usr/lib ldd "$f"; done | sed -n 's/^[[:space:]]*\([^ ]*\) =>.*/\1/p' | sort -u)
for lib in $root/usr/lib/*.so* $root/lib/*.so*; do
  name=${lib##*/}
  case $name in ld-musl*) continue ;; esac
  echo "$used" | grep -qxF "$name" && continue
  keep=
  for u in $used; do [ "$(readlink -f "$root/usr/lib/$u" 2>/dev/null)" != "$lib" ] && [ "$(readlink -f "$root/lib/$u" 2>/dev/null)" != "$lib" ] || keep=1; done
  [ -n "$keep" ] || rm -f "$lib"
done
cp -r /machine/root/. $root/
mkdir -p $root/usr/local/bin
chmod 755 $root/init
cp /hov-guard $root/usr/local/bin/hov-guard
for tool in hcloud terraform psql; do cp $root/usr/local/lib/cloud $root/usr/local/bin/$tool; done
printf '#!/bin/sh\nexec doas "$@"\n' >$root/usr/local/bin/sudo
chmod 755 $root/usr/local/bin/*
mkdir -p $root/proc $root/sys $root/dev $root/run $root/tmp $root/var/tmp $root/home/you $root/srv/git $root/srv/cloud $root/root $root/etc
printf 'permit nopass you\n' >$root/etc/doas.conf
chmod 600 $root/etc/doas.conf
printf 'root:x:0:0:root:/root:/bin/sh\nyou:x:1000:1000:You:/home/you:/bin/bash\n' >$root/etc/passwd
printf 'root:x:0:\nyou:x:1000:\n' >$root/etc/group
touch $root/srv/cloud/web-1 $root/srv/cloud/orders
chmod 1777 $root/tmp $root/var/tmp
chown -R 1000:1000 $root/home/you $root/srv
chmod 4755 $root/usr/bin/doas
mkdir /kernel
cd /kernel
apk fetch -q linux-virt
tar xzOf linux-virt*.apk .PKGINFO 2>/dev/null | awk '$1 == "origin" {o = $3} $1 == "pkgver" {v = $3} $1 == "commit" {c = $3}
  END {print o, v, c}' >>/tmp/packages
sort -u /tmp/packages >/out/packages.txt
tar xzf linux-virt*.apk boot/vmlinuz-virt 2>/dev/null
cp boot/vmlinuz-virt /out/vmlinuz
cd $root
du -a . | sort -n | tail -n 9
find . | cpio -o -H newc 2>/dev/null | gzip -9 >/out/initrd.gz
chown -R "$OWNER" /out
