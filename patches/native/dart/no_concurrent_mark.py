# Make the old-generation GC mark with the mutator stopped (still in parallel
# marker tasks) instead of concurrently with it.
#
# Dart 2.1.1 to 2.6 (at least) built for linux arm64 lose live objects when
# concurrent marking is on: the front end crashes at random with errors such as
#   type 'int' is not a subtype of type 'Builder' of 'member'
# raised from _LinkedHashMapMixin.forEach, i.e. a map whose backing store was
# freed while still in use and reused. A dart2js self-compile reproduces it in
# 50-75% of runs on 2.6.0-dev.3.0; with --no-concurrent_mark, 0 of 16 runs
# crash. These SDKs only serve as bootstrap compilers for the next version, so
# the longer GC pauses do not matter. These versions do not read
# DART_VM_OPTIONS, so the default is changed here.
#
# Run from the sdk root. Works with python2 and python3.
import re
import sys

PATH = "runtime/vm/flag_list.h"
text = open(PATH).read()
pattern = re.compile(r"P\(concurrent_mark, bool, (USING_MULTICORE|true),")
if "P(concurrent_mark, bool, false," in text:
    print("%s: already off" % PATH)
    sys.exit(0)
if not pattern.search(text):
    if "concurrent_mark" in text:
        sys.exit("%s: unexpected concurrent_mark definition" % PATH)
    print("%s: no concurrent marking, nothing to do" % PATH)
    sys.exit(0)
text = pattern.sub("P(concurrent_mark, bool, false,", text, count=1)
open(PATH, "w").write(text)
print("%s: concurrent marking off by default" % PATH)
