#!/bin/sh
set -eu
cd "$(dirname "$0")"
builddir="$(mktemp -d "${TMPDIR:-/tmp}/remarkable-native.XXXXXX")"
trap 'rm -rf "$builddir"' EXIT HUP INT TERM
cc -std=c11 -Wall -Wextra -Werror -fsanitize=address,undefined pixels_test.c -o "$builddir/pixels-test"
"$builddir/pixels-test"

# Matching public Qt headers and copied device libraries; no Qt runtime is
# bundled. See docs/darkmode-build.md for the SDK layout and provenance.
sdk="${REMARKABLE_QT_SDK:-/tmp/remarkable-darkmode-qt6103}"
qt_inc="$sdk/headers/include"
cpp_inc="$sdk/gcc12/usr/aarch64-linux-gnu/include/c++/12"
libs="$sdk/device-libs"
for required in "$qt_inc/QtCore/qobject.h" "$cpp_inc/vector" \
    "$libs/libQt6Core.so.6" "$libs/libQt6Gui.so.6" "$libs/libQt6Qml.so.6" \
    "$libs/libstdc++.so.6" "$libs/libgcc_s.so.1"; do
    if ! test -f "$required"; then
        echo "Missing native SDK file: $required. Set REMARKABLE_QT_SDK; see docs/darkmode-build.md." >&2
        exit 1
    fi
done

zig cc -target aarch64-linux-gnu.2.35 -std=c11 -O2 -Wall -Wextra -Werror \
    -fPIC -fno-omit-frame-pointer -mbranch-protection=standard \
    -c darkmode.c -o "$builddir/darkmode.o"
zig cc -target aarch64-linux-gnu.2.35 -x c++ -std=c++17 -O2 -Wall -Wextra -Werror \
    -DQT_NO_DEBUG -fPIC -fno-omit-frame-pointer -mbranch-protection=standard \
    -fvisibility=hidden -fvisibility-inlines-hidden -fno-exceptions -fno-rtti \
    -nostdinc++ -nostdlib++ \
    -I "$cpp_inc" -I "$cpp_inc/aarch64-linux-gnu" -I "$cpp_inc/backward" \
    -isystem "$qt_inc" -isystem "$qt_inc/QtCore" -isystem "$qt_inc/QtGui" \
    -isystem "$qt_inc/QtQml" -isystem "$qt_inc/QtQmlIntegration" \
    -c menu.cpp -o "$builddir/menu.o"
zig cc -target aarch64-linux-gnu.2.35 -shared -nostdlib++ \
    -Wl,-z,defs,-z,relro,-z,now -Wl,--build-id=sha1 -s \
    "$builddir/darkmode.o" "$builddir/menu.o" \
    "$libs/libQt6Qml.so.6" "$libs/libQt6Gui.so.6" "$libs/libQt6Core.so.6" \
    "$libs/libstdc++.so.6" "$libs/libgcc_s.so.1" \
    -o ../libdarkmode.so -ldl -lpthread
