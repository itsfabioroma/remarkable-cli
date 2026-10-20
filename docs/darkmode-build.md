# Native dark-mode build

The Go binary embeds `pkg/darkmode/libdarkmode.so`. Normal `go build` does not
need a Qt SDK. Rebuilding the native library requires a host C compiler with
ASan/UBSan, Zig, public Qt 6.10.3 Linux ARM64 headers, AArch64 libstdc++ headers,
and libraries copied from the supported tablet.

Run:

```sh
REMARKABLE_QT_SDK=/path/to/sdk sh pkg/darkmode/native/build.sh
go build -o remarkable .
go test ./...
```

The SDK defaults to `/tmp/remarkable-darkmode-qt6103`. Its layout is:

```text
headers/include/QtCore, QtGui, QtQml, QtQmlIntegration, ...
gcc12/usr/aarch64-linux-gnu/include/c++/12/...
device-libs/libQt6Core.so.6
device-libs/libQt6Gui.so.6
device-libs/libQt6Qml.so.6
device-libs/libstdc++.so.6
device-libs/libgcc_s.so.1
```

Copy the Qt and libstdc++ libraries from `/usr/lib` on the tablet and
`libgcc_s.so.1` from `/lib`. These are link inputs only: their SONAMEs identify
the installed device libraries. No Qt or C++ runtime is bundled, and no local
RPATH is added.

The matching headers used during development came from the official
[Qt 6.10.3 Linux ARM64 packages](https://download.qt.io/online/qtsdkrepository/linux_arm64/desktop/qt6_6103/qt6_6103/qt.qt6.6103.linux_gcc_arm64/).
Extract the `include` directories from these two 7z archives into
`headers/include`:

| Archive suffix after `6.10.3-0-202603310406` | SHA-256 |
| --- | --- |
| `qtbase-Linux-Ubuntu_24_04-GCC-Linux-Ubuntu_24_04-AARCH64.7z` | `5a340420793c1a1c0d608080c67320ff2c335300d74c5fbc75e9fa6c5234c5ab` |
| `qtdeclarative-Linux-Ubuntu_24_04-GCC-Linux-Ubuntu_24_04-AARCH64.7z` | `646ec7276692c9b5b9bcd11f53cb4a7e612bdaf95ff9647ae31100878b088e98` |

The C++ headers came from Debian's
[`libstdc++-12-dev-arm64-cross_12.4.0-5cross1_all.deb`](https://deb.debian.org/debian/pool/main/g/gcc-12-cross/libstdc++-12-dev-arm64-cross_12.4.0-5cross1_all.deb),
SHA-256 `9d93c2fc03ab97eb6a3d91ccc2f366fccff7b94c35ee2c0bcfd6531ce7359322`.
Extract its data archive under `gcc12`.

The build selects those C++ headers explicitly with `-nostdinc++` and
`-nostdlib++`, avoiding Zig's libc++ runtime. It targets
`aarch64-linux-gnu.2.35`, uses only public Qt APIs in `menu.cpp`, and rejects
unresolved symbols. Qt's built-in `QAction` supplies the QML properties and
signals, so no custom moc-generated type is needed.

The native display offsets, resource digest, and load-site guard still apply
only to the exact xochitl build documented in `darkmode-evidence.md`.
