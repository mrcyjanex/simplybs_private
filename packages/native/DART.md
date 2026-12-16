# Adding the next Dart SDK

Each `native/dart@…` package is one Dart SDK, built by the previous SDK.
Add one package per change. Do not start `create_sdk` until that package
has been reviewed.

## Which version is next

Dart records its bootstrap compiler in `DEPS` as `sdk_tag`
(`git_revision:<commit>`). That commit is the `native/dart@…` package this
one depends on. A stable release is often built by a dev SDK, and a dev SDK
is often built by another dev SDK, so the next package is not “3.9.4 plus
one”.

Walk `sdk_tag` backwards from the release you want until the commit is one
this tree already builds. That first missing tag is the next package.

Position after `native/dart@3.13.7`:

| package | `sdk_tag` resolves to | depends on |
| --- | --- | --- |
| `native/dart@3.10.0-164.0.dev` | `4bb26ad346b166d759773e01ffc8247893b9681e` | `native/dart@3.9.0-27.0.dev` |
| `native/dart@3.10.0-244.0.dev` | `0bf5d0bb49d7872a1a01e55dbea63ad7455d754e` | `native/dart@3.10.0-164.0.dev` |
| `native/dart@3.10.0` | `782552bdddc112c62db28ec7e9b2763f4457a3ea` | `native/dart@3.10.0-244.0.dev` |
| `native/dart@3.11.0-296.4.beta` | same commit, `Version 3.10.0-244.0.dev` | `native/dart@3.10.0-244.0.dev` |
| `native/dart@3.12.0-210.1.beta` | `bc20d999d68a261ae12c56bab7ba304bd0de5346` | `native/dart@3.11.0-296.4.beta` |
| `native/dart@3.12.2` | `9ac06cdd18015c83a25921e26912c96e3fbe22c2` | `native/dart@3.12.0-210.1.beta` |
| `native/dart@3.12.0-327.3.beta` | same commit, `Version 3.12.0-210.1.beta` | `native/dart@3.12.0-210.1.beta` |
| `native/dart@3.13.0-89.0.dev` | `963eac24852a989a1244586fea61b173e98677dd` | `native/dart@3.12.0-327.3.beta` |
| `native/dart@3.13.0-103.1.beta` | `9aa7097f2e3e80647d539b5575273257e1883633` | `native/dart@3.13.0-89.0.dev` |
| `native/dart@3.13.7` | tag `3.13.0-103.1.beta` | `native/dart@3.13.0-103.1.beta` |

`3.10.0` and `3.11.0-296.4.beta` are siblings. `3.12.2` and
`3.12.0-327.3.beta` are siblings. `3.12.2` is not on the way to `3.13.7`;
it is packaged anyway. From `3.13.0-103.1.beta` upward, `sdk_tag` may be
`version:<tag>` instead of `git_revision:<commit>`. Resolve that tag with
`git rev-parse <tag>^{}`. Resolve a commit with the tag message
(`Version …`) or `git log -1 --format=%s <commit>` on an sdk checkout.
The download `sha256` for the sdk itself is the peeled tag commit
(`git rev-parse <tag>^{}`), not the annotated tag object.

## Download list

Two ways. They must name the same commits.

Official checkout, which is what the existing packages came from when the
files were JSON:

```bash
fetch dart          # or an existing gclient checkout
cd sdk              # the directory that contains DEPS
git checkout <tag>
gclient sync
go run <simplybs>/cmd/gengitdeps
```

`gengitdeps` prints the `download` list as YAML, in the same shape as a
package file. The `sha256` field is the git commit, not a content hash.
Paste those entries under `download`. The sdk checkout has no `path`.
Drop cipd entries (`clang`, sysroots, `d8`, devtools, `gsutil`).
`tests/co19/src` is cipd in `DEPS` and a git checkout here:
`https://dart.googlesource.com/co19` at `co19_rev`.

Without a full sync, copy the previous package’s `download` list and
replace commits from that tag’s `DEPS` `vars`. Keep the path and URL.
`Var("dart_git")` is `https://dart.googlesource.com/`. Skip anything under
`condition:` other than the unconditional git deps, and skip cipd.

`devtools_shared` is the exception `gengitdeps` does not emit.
`build_devtools_from_sources` stays false, and the devtools cipd package
is not used. Read `packages/devtools_shared/pubspec.yaml` at `devtools_rev`
in `https://github.com/flutter/devtools`. If `version:` is unchanged, keep
the previous `pub.dev` tarball and its sha256. If it changed, download
`https://pub.dev/api/archives/devtools_shared-<version>.tar.gz` once,
sha256 the file, and put that hash on a `kind: tar.gz` entry at
`third_party/devtools/devtools_shared`. The build steps must not fetch it.
If that version was never published, pin the devtools git repo instead and
copy `packages/devtools_shared` to `third_party/devtools/devtools_shared`
before `tools/generate_package_config.py`. That script runs `dart pub get`,
which rejects a missing path dependency. A tarball download is already in
place before the first build step, so it does not need the copy.

## Build steps

Copy the previous package’s `build` block.

- Point `dependencies` at `native/dart@<version named by sdk_tag>`.
- `echo <version> > sdk/version` must be this package’s version.
- Keep the clang and sysroot `.cipd_version` stubs, the `gn` / `ninja` /
  clang symlinks, and `build_devtools_from_sources = false`.
- The `clang++` symlink must drop simplybs `-stdlib=libstdc++` when the
  compile passes `-nostdinc++` or `-nostdlib++`. Clang turns that unused
  flag into an error.
- From `3.11.0-296.4.beta` on, the macOS link rule runs
  `buildtools/$BUILDTARGET/clang/bin/dsymutil`. Symlink the simplybs
  `dsymutil` (or `llvm-dsymutil`) there on Darwin. `3.10` does not call it.
- From `3.11.0-296.4.beta` on, `sdk/BUILD.gn` also copies asan, msan, and
  tsan `dartaotruntime` binaries. Drop those three names before
  `create_sdk`. Through `3.12.0-210.1.beta` they are `"asan",` entries.
  From `3.12.2` and `3.12.0-327.3.beta` msan is its own
  `sanitizers += [ "msan" ]` line, and `3.13.7` uses that form for all
  three. The simplybs clang has no `sanitizer/msan_interface.h`, and the
  bootstrap `dart` binary does not need the sanitized runtimes.
- Keep the `runtime/BUILD.gn` sed while that file still lists
  `-Wno-dangling-reference`.
- Keep the `build/mac/find_sdk.py` stand-in on Darwin. It prints the
  simplybs `MacOSX26.1.sdk` path and `26.1`.
- The bootstrap `dart` on `PATH` is the dependency. The symlink into
  `tools/sdks/dart-sdk/bin/dart` replaces the cipd SDK.
- On Darwin, `dart compile exe` re-signs Mach-O output when
  `dartaotruntime` has an `LC_CODE_SIGNATURE`. simplybs `PATH` has no
  `/usr/bin`, so symlink `/usr/bin/codesign` into `$NATIVEPREFIX/bin`
  before `create_sdk`. `3.13.7` needs this: its bootstrap SDK
  (`3.13.0-103.1.beta`) ships a signed runtime, and the build fails
  with `codesign: No such file or directory` while producing
  `bootstrap_compile_platform.exe`. Earlier hops did not call it.
- Add `python3 src/util/generate_build_files.py gn` under
  `third_party/boringssl` only when `third_party/boringssl/BUILD.gn`
  imports `src/gen/sources.gni` and the pinned boringssl commit does not
  already define the lists that file uses (`crypto_sources`,
  `crypto_sources_asm`, …). `3.10.0-164.0.dev` already has them, so it
  does not run that step. `3.9.0-27.0.dev` did, and also rewrote those
  list names and `-std=c++14`.

Then:

```bash
go run . -lint
go run . -host x86_64-linux-gnu -package native/dart@<version> -list
```

`create_sdk` is the review step, not part of writing the package. It
rebuilds the whole chain back to `native/dart-bin`.

## Later, downward

Walk one `sdk_tag` down from the package the current source tip is built
by. Build that package from the recipe above it, move the prebuilt to
its compiler, then rebuild the two newer packages so the new SDK still
bootstraps them. Stop on a hop that will not build.

This walk has reached the bottom: `native/dart@2.16.2` is now built by
`native/dart@2.15.1`, the compiler its `DEPS` names, and the chain under
it goes from source down to `native/dart@1.24.3` (see "From source,
1.24.3 to 2.15.1" below). `native/dart-bin@2.16.2` stays in the tree but
nothing depends on it. Clang 21 needs
`-Wno-missing-designated-field-initializers` for `2.16.2`.

This SDK's clang toolchains live in `buildtools/linux-x64` and
`buildtools/mac-x64`, including the arm64 ones. The recipe installs
the compiler wrapper there on arm64 Linux and arm64 macOS. On Darwin,
`tools/gn.py` runs `sysctl` to detect Rosetta, so `/usr/sbin/sysctl` is
linked onto `PATH`. `GuessArchitecture` checks `arm64` before the
`arm` prefix, which is what `2.17.0` does. Without that, an arm64 Mac
builds 32-bit `arm`. The macOS SDK defines `TARGET_OS_MAC`, so zlib treats the host as
Mac OS 9: it stubs `fdopen` and sets `OS_CODE` to 7, then the
`__APPLE__` block sets `OS_CODE` to 19. The recipe limits that block
to `MACOS` and drops both defines. Clang 21's `-Werror` files also
reject `-stdlib=libc++` on C, the macro redefinition, and K&R
prototypes, so the wrapper disables those three warnings.

`2.14.1` runs on an arm64 Mac. Its `create_sdk` scripts still treat that
Mac as a cross compile; they learned it is a native host in the
`2.15.0-268.1.beta` cherry-pick. If a 2.14 build assumes a cross compile,
that is a script stand-in of the same kind as `find_sdk.py`, not a VM port.
Linux hosts do not have that seam.

## From source, 1.24.3 to 2.15.1

`native/dart@1.24.3` is the root. It builds from C++ alone:
`dart_bootstrap` parses the core libraries from source, so no Dart
binary goes in. The patches in `patches/native/dart@1.24.3/` teach its
VM enough Dart 2 (parser, core library API) to run the `2.0.0` front
end, and fix its build files for clang 21. Each package after it is
built by the one before, at the `sdk_tag` its `DEPS` names. One of
them, `2.10.0-0.2-preview`, is an untagged preview SDK that
`f88ce7aef5f8` pins; it is rebuilt from its parent `a3815b65` with
`version-2.10.patch`, which raises the current language version to
2.10. The 37 recipes `1.24.3` to `2.15.1` are
generated from the SDK git history, so a new hop starts there, not by
hand.

Packages that only this chain needs:

- `native/python@2.7`: the build scripts before `2.14` are Python 2.
- `native/gn@bdb0fd02`, `native/gn@239533d2`, `native/gn@1e3fd10c`: the
  GN revisions the old build files parse (up to `2.8.0-dev.0.0`, up to
  `2.10.0-0.0.dev`, up to `2.13.1`). `2.14` on use `native/gn`.
- `native/libc++` from `2.6.0-dev.3.0` on Linux, and on macOS from
  `2.8.0-dev.18.0`, where `build/config/mac/BUILD.gn` links the bundled
  clang's static `libc++.a` by path (the dir it looks in is
  `mac-arm64` up to `2.15.0`, `mac-x64` from `2.15.1`, as
  `build/config/clang/clang.gni` says).

From `2.5.0` to `2.12.0-0.0.dev`, `sdk/BUILD.gn` copies cipd prebuilts
into x64 SDKs only: `libtensorflowlite_c` and, before `2.10.0-79`, the
trained completion model; `sdk_nnbd/BUILD.gn` repeats them from
`2.6.0-dev.3.0` to `2.9.0-16.0.dev`. On `linux_amd64` a `sed` turns the
`target_cpu == "x64"` blocks off in both files, so x64 SDKs match the
arm64 ones.
ML completion in the analysis server is opt-in and falls back without
them.

Scripts in `patches/native/dart/`, run from the sdk root, each a no-op
where the SDK does not need it:

- `raw_object_this.py` (before `2.10`): `RawObject` pointers are tagged,
  and clang 21 folds tag tests on `this` to constants.
- `arm64_deopt_r15.py` (`1.24` to `2.3`): the arm64 deoptimization stub
  stores x15 through a writeback address based on x15, which ARMv8
  leaves unpredictable and Apple cores reject with SIGILL. It copies R15
  to IP0 first, as `2.5` does.
- `no_concurrent_mark.py` (`2.1.1` to `2.15`): concurrent marking loses
  live objects on arm64 Linux and the front end crashes at random. These
  SDKs are only bootstrap compilers, so every host marks with the mutator
  stopped instead.
- `macos_arm64.py`: see below.

## Native arm64 macOS before 2.16

None of these SDKs knew arm64 Macs. `macos_arm64.py` adds the host and
fixes the VM where macOS on Apple silicon differs; it works out what an
SDK already has, so one script serves every version:

- Build files: a `mac:clang_arm64` toolchain and `host_toolchain` for
  it; no Cortex-A53 linker flag with `ld64.lld`; Chromium zlib without
  its ARM crc32 code (it only detects that on Linux and Android), and
  zlib's `TARGET_OS_MAC` guard limited to `MACOS` as zlib 1.2.12 does.
- Instruction cache: `FlushICache` calls `sys_icache_invalidate`
  (upstream has this from `2.12`).
- Snapshots: macOS refuses executable file mappings and the page size is
  16K, so `File::Map` reads executable or unaligned sections into
  anonymous memory and `mprotect`s them.
- `2.1.0-dev.6.0` and `2.2.0-dev.0.0` default `write_protect_code` to
  false, which asks for RWX heap pages; macOS refuses them without
  `MAP_JIT`, so it stays true there.

The recipes run it as a `darwin_arm64` step, so Linux recipes and
hashes are untouched.
