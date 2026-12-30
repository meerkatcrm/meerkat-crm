#!/usr/bin/env python3
"""Print the CHANGELOG.md section of one release as GitHub release notes.

Usage: release_notes.py VERSION [CHANGELOG]    (VERSION with or without the "v")

A pre-release such as 2.1.0-rc.1 without a section of its own gets the entries
below "Unreleased". Exits with status 1 if the changelog has no entries for the
version.
"""

import re
import sys
from pathlib import Path

HEADING = re.compile(r"^## \[?([^\]\s]+)\]?")
LINK_DEFINITION = re.compile(r"^\[[^\]]+\]:\s")
# A line that starts a block of its own instead of continuing the one before.
BLOCK_START = re.compile(r"^\s*([-*+] |\d+\. |#|>|\||```)")


def section(changelog, version):
    """Return the entries below the version's heading, "" if there are none."""
    lines, found, in_code = [], False, False
    for line in changelog.splitlines():
        in_code ^= line.lstrip().startswith("```")
        # In a code block, "## " is a comment and not a release, and "[x]: " is content.
        heading = not in_code and HEADING.match(line)
        if heading:
            if found:
                break
            found = heading.group(1) == version
        elif found and (in_code or not LINK_DEFINITION.match(line)):
            lines.append(line)
    # Headings alone are not entries.
    if all(not line.strip() or line.startswith("#") for line in lines):
        return ""
    return "\n".join(lines).strip()


def unwrap(text):
    """Join wrapped lines: GitHub shows a newline in release notes as a line break."""
    out, in_code = [], False
    for line in text.splitlines():
        fence = line.lstrip().startswith("```")
        previous = out[-1] if out else ""
        quoted = line.startswith("> ") and previous.startswith("> ")
        continues = quoted or not BLOCK_START.match(line)
        if in_code or fence or not line.strip() or not previous.strip() or not continues \
                or previous.startswith("#") or previous.lstrip().startswith("```"):
            out.append(line)
        else:
            out[-1] = f"{previous.rstrip()} {(line[2:] if quoted else line).strip()}"
        in_code ^= fence
    return "\n".join(out)


def main(argv):
    if len(argv) not in (2, 3):
        sys.exit(__doc__)
    version = argv[1].removeprefix("v")
    path = Path(argv[2] if len(argv) == 3 else "CHANGELOG.md")
    changelog = path.read_text(encoding="utf-8")
    notes = section(changelog, version)
    if not notes and "-" in version:
        # A pre-release is cut from what is not released yet.
        notes = section(changelog, "Unreleased")
    notes = unwrap(notes)
    if not notes:
        sys.exit(f"{path} has no entries for {version}")
    print(notes)


if __name__ == "__main__":
    main(sys.argv)
