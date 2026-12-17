# Dart 1.24 .. 2.3.x: the arm64 deoptimization stub pushes every CPU register
# with "str xN, [x15, #-8]!". For x15 itself that stores the base register of
# a writeback address, which ARMv8 leaves CONSTRAINED UNPREDICTABLE and Apple
# cores reject with SIGILL. Dart 2.5 copies R15 to IP0 first; do the same.
#
# Run from the sdk root. Works with python2 and python3.
import os
import re
import sys

CANDIDATES = [
    "runtime/vm/stub_code_arm64.cc",
    "runtime/vm/compiler/stub_code_compiler_arm64.cc",
]

PATTERN = re.compile(
    r"(\n(\s*)\} else \{\n\s*__ str\(r, Address\(SP, -1 \* ((?:target::)?kWordSize), Address::PreIndex\)\);)")

for path in CANDIDATES:
    if not os.path.exists(path):
        continue
    text = open(path).read()
    if "r == R15" in text:
        print("%s: already fixed" % path)
        sys.exit(0)
    m = PATTERN.search(text)
    if not m:
        sys.exit("%s: register push loop not found" % path)
    indent, word = m.group(2), m.group(3)
    fix = ("\n%s} else if (r == R15) {\n"
           "%s  // Bootstrap patch: avoid str x15, [x15, #-8]! (SIGILL on Apple cores).\n"
           "%s  __ mov(IP0, R15);\n"
           "%s  __ str(IP0, Address(SP, -1 * %s, Address::PreIndex));"
           % (indent, indent, indent, indent, word))
    text = text[:m.start()] + fix + m.group(1) + text[m.end():]
    open(path, "w").write(text)
    print("%s: patched" % path)
    sys.exit(0)
sys.exit("no arm64 stub file found")
