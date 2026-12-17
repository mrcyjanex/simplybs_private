#!/usr/bin/env python
# Teaches pre-2.14 Dart SDKs to build and run natively on arm64 macOS.
#
# These VMs already support Apple arm64 for iOS AOT: x18 is never allocated,
# the macOS signal handler reads arm64 thread state and HOST_OS_IOS builds the
# macOS code paths. JIT code was never run on an Apple arm64 host, though, and
# the build files only know x64 Macs. This script fills those gaps:
#
#   1. CPU::FlushICache: use sys_icache_invalidate on macOS, as upstream did in
#      fe93564d770 (2021). Before it, macOS arm64 hits UNREACHABLE or #error.
#   2. GN: pick the mac host toolchain by host_cpu and add clang_arm64,
#      modelled on clang_x64 (upstream e30e0cd4106 did the same for 2.12).
#
# Executable memory needs no change: with write_protect_code (the default)
# these VMs create code pages RW and mprotect them RX, which macOS allows for
# a non-hardened, ad hoc signed process. RWX mappings are refused without
# MAP_JIT, so write_protect_code must stay on.
#
# Run from the SDK root. Works with python 2 and 3. Idempotent.
import io
import os
import re
import sys


def read(path):
    with io.open(path, encoding="utf-8") as f:
        return f.read()


def write(path, text):
    with io.open(path, "w", encoding="utf-8") as f:
        f.write(text)


def fail(msg):
    sys.stderr.write("macos_arm64.py: " + msg + "\n")
    sys.exit(1)


def first_existing(*paths):
    for p in paths:
        if os.path.exists(p):
            return p
    fail("none of %s exists" % (paths,))


MARK = "macos_arm64.py"


def patch_icache():
    path = first_existing("runtime/vm/cpu_arm64.cc")
    s = read(path)
    if MARK in s:
        return
    if re.search(r"#if defined\((?:DART_)?HOST_OS_MACOS\)[^\n]*\n\s*sys_icache_invalidate", s):
        return  # upstream already flushes on macOS (2.12+)
    if "sys_icache_invalidate" in s:
        # Later layout: iOS branch already calls sys_icache_invalidate.
        # HOST_OS_MACOS is also defined on iOS.
        s, n = re.subn(r"#if (?:defined\(HOST_OS_IOS\)|HOST_OS_IOS)"
                       r"(?=\n(?:#include <libkern/OSCacheControl.h>|\s*sys_icache_invalidate))",
                       "#if defined(HOST_OS_MACOS)  // " + MARK, s)
        if n != 2:
            fail("unexpected sys_icache_invalidate layout in " + path)
    else:
        # 1.24 .. 2.x layout: iOS asserts no flushes, everything else uses
        # __clear_cache or hits #error.
        s, n = re.subn(r"(#else\s*\n#error FlushICache[^\n]*\n)",
                       "#elif defined(HOST_OS_MACOS)  // " + MARK + "\n"
                       "  sys_icache_invalidate(reinterpret_cast<void*>(start), size);\n"
                       r"\1", s)
        if n != 1:
            fail("no FlushICache #error branch in " + path)
        s, n = re.subn(r"(\nnamespace dart \{)",
                       "\n#if defined(HOST_OS_MACOS) && !HOST_OS_IOS\n"
                       "#include <libkern/OSCacheControl.h>  // " + MARK + "\n"
                       "#endif\n" r"\1", s, count=1)
        if n != 1:
            fail("no namespace in " + path)
    write(path, s)
    print("patched " + path)


def patch_buildconfig():
    path = "build/config/BUILDCONFIG.gn"
    s = read(path)
    if MARK in s:
        return
    old = 'host_toolchain = "//build/toolchain/mac:clang_x64"'
    if s.count(old) != 1:
        if 'host_toolchain = "//build/toolchain/mac:clang_$host_cpu"' in s:
            return
        fail("unexpected mac host_toolchain in " + path)
    s = s.replace(old, 'host_toolchain = "//build/toolchain/mac:clang_$host_cpu"  # ' + MARK)
    write(path, s)
    print("patched " + path)


def patch_mac_toolchain():
    path = "build/toolchain/mac/BUILD.gn"
    s = read(path)
    if 'mac_toolchain("clang_arm64")' in s:
        return
    m = re.search(r'\nmac_toolchain\("clang_x64"\) \{\n.*?\n\}\n', s, re.S)
    if not m:
        fail("no clang_x64 mac toolchain in " + path)
    block = m.group(0)
    arm = block.replace('mac_toolchain("clang_x64")', 'mac_toolchain("clang_arm64")', 1)
    arm, n = re.subn(r'toolchain_cpu = "x64"', 'toolchain_cpu = "arm64"', arm)
    if n != 1:
        fail("clang_x64 has no toolchain_cpu in " + path)
    s = s[:m.end()] + "\n# Native arm64 Mac host. Added by " + MARK + "." + arm + s[m.end():]
    write(path, s)
    print("patched " + path)


FILE_MAP_OLD = "  void* addr = mmap(NULL, length, prot, MAP_PRIVATE, handle_->fd(), position);\n"
FILE_MAP_NEW = """  // """ + MARK + """: macOS refuses executable mappings of unsigned file data,
  // and arm64 Macs have 16K pages while snapshot sections are only 4K aligned
  // in the file. Read such sections into anonymous memory instead, as
  // upstream 2023f09b561 does for executable ones.
  void* addr = NULL;
  if ((type == kReadExecute) || ((position % getpagesize()) != 0)) {
    addr = mmap(NULL, length, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANON,
                -1, 0);
    if (addr == MAP_FAILED) {
      return NULL;
    }
    if (!SetPosition(position) || !ReadFully(addr, length) ||
        (mprotect(addr, length, prot) != 0)) {
      munmap(addr, length);
      return NULL;
    }
  } else {
    addr = mmap(NULL, length, prot, MAP_PRIVATE, handle_->fd(), position);
  }
"""


UPSTREAM_MAP_COND = "  if ((type == kReadExecute) && IsAtLeastOS10_14()) {\n"
UPSTREAM_MAP_ANON = re.compile(
    r"mmap\((NULL|nullptr|hint), length, \(PROT_READ \| PROT_WRITE\), map_flags, -1, 0\)")


def patch_file_map():
    path = "runtime/bin/file_macos.cc"
    s = read(path)
    if MARK in s:
        return
    if "ReadFully(addr, " in s:
        # Upstream 2023f09b561 is already in (2.5+): executable sections are
        # read into anonymous memory. Send sections at offsets that are not
        # 16K aligned the same way.
        if s.count(UPSTREAM_MAP_COND) != 1 or len(UPSTREAM_MAP_ANON.findall(s)) != 1:
            fail("unexpected File::Map in " + path)
        s = s.replace(UPSTREAM_MAP_COND,
                      "  // " + MARK + ": also offsets that are not page aligned.\n"
                      "  if (((type == kReadExecute) && IsAtLeastOS10_14()) ||\n"
                      "      ((position % getpagesize()) != 0)) {\n", 1)
        s = UPSTREAM_MAP_ANON.sub(
            r"mmap(\1, length, (PROT_READ | PROT_WRITE), map_flags | MAP_ANONYMOUS, -1, 0)", s)
        if "#include <unistd.h>" not in s:
            s = s.replace("#include <sys/mman.h>", "#include <sys/mman.h>\n#include <unistd.h>", 1)
        write(path, s)
        print("patched " + path)
        return
    if s.count(FILE_MAP_OLD) != 1:
        fail("unexpected File::Map in " + path)
    s = s.replace(FILE_MAP_OLD, FILE_MAP_NEW)
    if "#include <unistd.h>" not in s:
        s = s.replace("#include <sys/mman.h>", "#include <sys/mman.h>\n#include <unistd.h>", 1)
    write(path, s)
    print("patched " + path)


WPC_OLD = 'DEFINE_FLAG(bool, write_protect_code, false, "Write protect jitted code");\n'
WPC_NEW = """// """ + MARK + """: macOS refuses RWX mappings, so code pages stay W^X there,
// as in the SDKs before and after this one.
#if defined(HOST_OS_MACOS)
DEFINE_FLAG(bool, write_protect_code, true, "Write protect jitted code");
#else
""" + WPC_OLD + "#endif\n"


def patch_write_protect():
    """2.1.0-dev.6.0 and 2.2.0-dev.0.0 briefly defaulted write_protect_code
    to false, which maps executable heap pages RWX."""
    path = "runtime/vm/code_patcher.cc"
    s = read(path)
    if MARK in s or WPC_OLD not in s:
        return
    write(path, s.replace(WPC_OLD, WPC_NEW, 1))
    print("patched " + path)


ZLIB_COND = "!is_ios && !is_chromeos && !is_fuchsia"


def patch_zlib():
    """Chromium zlib of 2018-2019 detects ARM crc32 support only on Linux and
    Android and stops with an #error elsewhere. Leave the ARM SIMD crc32 out
    on macOS as Chromium does on iOS; zlib then uses its portable crc32."""
    path = "third_party/zlib/BUILD.gn"
    if not os.path.exists("third_party/zlib/arm_features.c"):
        return
    if "ARMV8_OS_MACOS" in read("third_party/zlib/arm_features.c"):
        return
    s = read(path)
    if MARK in s:
        return
    if ZLIB_COND not in s:
        fail("unexpected ARM crc32 conditions in " + path)
    s = s.replace(ZLIB_COND, "!is_ios && !is_mac && !is_chromeos && !is_fuchsia")
    write(path, "# " + MARK + ": no ARM crc32 SIMD on macOS (see patch_zlib).\n" + s)
    print("patched " + path)


ZUTIL_OLD = "#if defined(MACOS) || defined(TARGET_OS_MAC)\n"


def patch_zutil():
    """zlib 1.2.11 takes TARGET_OS_MAC, which current macOS SDKs define, for
    classic Mac OS and defines fdopen away; zlib 1.2.12 tests MACOS only."""
    path = "third_party/zlib/zutil.h"
    if not os.path.exists(path):
        return
    s = read(path)
    if ZUTIL_OLD not in s:
        return
    write(path, s.replace(ZUTIL_OLD, "#if defined(MACOS)  /* " + MARK + ": as zlib 1.2.12 */\n", 1))
    print("patched " + path)


A53_OLD = '''    if (current_cpu == "arm64" && is_clang) {
      ldflags += [ "-Wl,--fix-cortex-a53-843419" ]'''


def patch_a53():
    """The Cortex-A53 erratum flag is an ELF linker option; upstream later
    skips it on Macs with the same condition."""
    path = "build/config/compiler/BUILD.gn"
    s = read(path)
    if A53_OLD not in s:
        return
    write(path, s.replace(A53_OLD, A53_OLD.replace("is_clang) {", "is_clang && !is_mac) {  # " + MARK), 1))
    print("patched " + path)


def main():
    patch_icache()
    patch_file_map()
    patch_write_protect()
    patch_zlib()
    patch_zutil()
    patch_a53()
    patch_buildconfig()
    patch_mac_toolchain()


if __name__ == "__main__":
    main()
