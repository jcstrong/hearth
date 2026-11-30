#!/usr/bin/env python3
"""Pull the JSON out of `chrome --dump-dom` output of probe.html.

usage: python3 -I extract.py <dump.html> <out.json>
"""
import html
import json
import re
import sys


def main(src, dst):
    with open(src, encoding="utf-8") as f:
        dom = f.read()
    m = re.search(r'<pre id="out">(.*?)</pre>', dom, re.S)
    if not m:
        sys.exit("probe output not found in " + src)
    text = html.unescape(m.group(1))
    if text.startswith("ERROR") or text == "pending":
        sys.exit("probe failed: " + text)
    data = json.loads(text)
    with open(dst, "w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False, indent=1)
        f.write("\n")
    print("wrote %s (%d cases)" % (dst, len(data["cases"])))


if __name__ == "__main__":
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    main(sys.argv[1], sys.argv[2])
