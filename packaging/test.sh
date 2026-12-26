#!/bin/sh
# Install the packages in clean containers, all at once or only those named:
#   test.sh dist/quack-linux-amd64 [ubuntu-24.04 fedora ...]
set -eu
base=$(realpath "$1.deb"); base=${base%.deb}
shift
only=" $* "
logs=$(mktemp -d)
trap 'rm -rf "$logs"' EXIT

check() { # image, package, install command
    docker run --rm --mount "type=bind,src=$base.$2,dst=/tmp/quack.$2,ro" "$1" sh -ec "
        # A distribution's mirrors can fail for a moment.
        try=1
        until $3; do
            [ \$try -lt 3 ] || exit 1
            echo \"Install attempt \$try failed\"
            try=\$((try+1))
            sleep 20
        done
        cd /
        quack -version
        test -x /usr/lib/quack/quack-lsp
        cd /tmp
        for step in new test; do /usr/lib/quack/quack-ext \$step hello; done
        for f in /usr/lib/quack/quack /usr/lib/quack/quack-libs/libSDL3.so.0; do
            libs=\$(ldd \$f)
            case \$libs in *'not found'*) echo \"\$libs\"; exit 1;; esac
        done
        ldd /usr/lib/quack/quack | grep -q /usr/lib/quack/quack-libs/libSDL3.so.0
        for tool in rg gio fc-match xdg-open; do command -v \$tool; done
        fc-match monospace"
}

apt='apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends /tmp/quack.deb'
jobs=
run() {
    case $only in '  ' | *" $1 "*) ;; *) return 0;; esac
    check "$2" "$3" "$4" >"$logs/$1" 2>&1 &
    set -- "$1" $!
    jobs="$jobs $1:$2"
}
run ubuntu-24.04 ubuntu:24.04 deb "$apt"
run ubuntu-26.04 ubuntu:26.04 deb "$apt"
run debian-13 debian:13 deb "$apt"
run fedora fedora:latest rpm 'dnf install -y -q --setopt=install_weak_deps=False /tmp/quack.rpm'
run opensuse opensuse/tumbleweed rpm 'zypper -nq --no-gpg-checks install --no-recommends --allow-unsigned-rpm /tmp/quack.rpm'
failed=0
[ -n "$jobs" ] || { echo "No such distribution:$only" >&2; exit 1; }
for job in $jobs; do
    name=${job%:*}
    if wait "${job#*:}"; then echo "== $name: ok"; tail -n 7 "$logs/$name"
    else echo "== $name: FAILED"; tail -n 40 "$logs/$name"; failed=1; fi
done
exit $failed
