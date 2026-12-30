import io
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path

from release_notes import main, section, unwrap

CHANGELOG = """# Changelog

## [Unreleased]

### Added

- **Not yet**: released.

## [1.1.0] - 2026-02-01

> **Breaking change**: set
> `KEY` first.
>
> **Breaking change**: and
> back up.

### Added

- **Wrapped entry**: the text goes on
  in a second line.
- **Second entry**.

## [1.0.0] - 2026-01-01

### Fixed

- **Old**: entry.

[1.1.0]: https://example.org/1.1.0
[1.0.0]: https://example.org/1.0.0
"""


class ReleaseNotesTest(unittest.TestCase):
    def test_section_holds_only_the_requested_release(self):
        self.assertEqual(section(CHANGELOG, "1.0.0"), "### Fixed\n\n- **Old**: entry.")
        self.assertNotIn("Not yet", section(CHANGELOG, "1.1.0"))
        self.assertNotIn("Old", section(CHANGELOG, "1.1.0"))

    def test_unknown_version_is_empty(self):
        self.assertEqual(section(CHANGELOG, "1.1"), "")

    def test_headings_without_entries_are_empty(self):
        self.assertEqual(section("## [1.0.0]\n\n### Added\n\n### Fixed\n", "1.0.0"), "")

    def test_heading_in_a_code_block_does_not_end_the_section(self):
        text = "```\n## Stop it first\ndocker compose down\n```\n\nThen wait."
        self.assertEqual(section(f"## [1.0.0]\n\n{text}\n\n## [0.9.0]\n\nOld.", "1.0.0"), text)

    def test_link_definition_in_a_code_block_is_kept(self):
        text = "```\n[docs]: https://example.org\n```"
        self.assertEqual(section(f"## [1.0.0]\n\n{text}\n\n[1.0.0]: https://example.org/1.0.0", "1.0.0"), text)

    def test_main_prints_the_notes_or_fails_without_entries(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder, "CHANGELOG.md")
            path.write_text(CHANGELOG, encoding="utf-8")
            out = io.StringIO()
            with redirect_stdout(out):
                main(["release_notes.py", "v1.0.0", str(path)])
            self.assertEqual(out.getvalue(), "### Fixed\n\n- **Old**: entry.\n")
            with self.assertRaisesRegex(SystemExit, "no entries for 1.2.0"):
                main(["release_notes.py", "v1.2.0", str(path)])

    def run_main(self, version, changelog=CHANGELOG):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder, "CHANGELOG.md")
            path.write_text(changelog, encoding="utf-8")
            out = io.StringIO()
            with redirect_stdout(out):
                main(["release_notes.py", version, str(path)])
            return out.getvalue()

    def test_pre_release_without_a_section_gets_the_unreleased_entries(self):
        self.assertEqual(self.run_main("v1.2.0-rc.1"), "### Added\n\n- **Not yet**: released.\n")

    def test_pre_release_with_a_section_gets_its_own_entries(self):
        changelog = CHANGELOG.replace("## [1.1.0]", "## [1.2.0-rc.1]\n\n- **Candidate**.\n\n## [1.1.0]")
        self.assertEqual(self.run_main("v1.2.0-rc.1", changelog), "- **Candidate**.\n")

    def test_release_does_not_fall_back_to_unreleased(self):
        with self.assertRaisesRegex(SystemExit, "no entries for 1.2.0"):
            self.run_main("v1.2.0")

    def test_wrapped_lines_are_joined(self):
        self.assertEqual(
            unwrap(section(CHANGELOG, "1.1.0")),
            "> **Breaking change**: set `KEY` first.\n>\n"
            "> **Breaking change**: and back up.\n\n"
            "### Added\n\n"
            "- **Wrapped entry**: the text goes on in a second line.\n"
            "- **Second entry**.",
        )

    def test_code_blocks_keep_their_lines(self):
        text = "Run:\n\n```\na\nb\n```\n\nThen\nwait."
        self.assertEqual(unwrap(text), "Run:\n\n```\na\nb\n```\n\nThen wait.")


if __name__ == "__main__":
    unittest.main()
