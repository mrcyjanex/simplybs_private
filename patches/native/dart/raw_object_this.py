# Before Dart 2.10, VM objects are referenced through tagged RawObject*
# pointers (heap objects have bit 0 set, Smis are the value shifted left), and
# RawObject methods recover the tag from `this`. Modern clang assumes `this` has
# the natural alignment of its class and folds those tests to constants:
# IsHeapObject() becomes `return false`, and the VM cannot even load dart:core.
#
# Clang 2017-2019 did not do this. Building with -fmax-type-align=1 also stops
# it, but makes clang lower atomics on unannotated pointers (the GC's header
# mark bits) to lock-based libatomic calls that are not atomic against the
# JIT's lock-free header updates, so the concurrent marker loses mark bits and
# live objects get freed. Instead, hide the address of `this` from the
# optimizer at the few places that read the tag.
#
# Run from the sdk root. Works with python2 and python3.
import sys

PATH = "runtime/vm/raw_object.h"
CAST = "reinterpret_cast<uword>(this)"
HELPER = """
// Bootstrap patch: RawObject pointers are tagged, so `this` is not aligned.
// Hide the address from the optimizer, which otherwise assumes the natural
// alignment of the class and folds tag tests to constants.
static inline uword BootstrapThisAddr(const void* p) {
  uword v = reinterpret_cast<uword>(p);
  asm("" : "+r"(v));
  return v;
}
"""

text = open(PATH).read()
if "BootstrapThisAddr" in text:
    print("%s: already patched" % PATH)
    sys.exit(0)
n = text.count(CAST)
if n == 0:
    print("%s: no casts of this, nothing to do" % PATH)
    sys.exit(0)
anchor = "namespace dart {\n"
if anchor not in text:
    sys.exit("%s: namespace dart not found" % PATH)
i = text.index(anchor) + len(anchor)
text = text[:i] + HELPER + text[i:].replace(CAST, "BootstrapThisAddr(this)")
open(PATH, "w").write(text)
print("%s: patched %d casts" % (PATH, n))
