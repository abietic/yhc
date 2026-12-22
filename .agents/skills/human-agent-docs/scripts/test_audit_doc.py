#!/usr/bin/env python3
"""Focused tests for human-agent-docs structural auditing."""

from __future__ import annotations

import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

import audit_doc


class AuditDocTest(unittest.TestCase):
    def test_markdown_detects_github_style_line_anchor(self) -> None:
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "guide.md"
            text = "# Guide\n\nOwner: `engine/query.go#L12-L18`.\n"

            audit = audit_doc.audit_markdown(path, text)

            self.assertEqual(audit.metrics["line_anchors"], 1)
            self.assertEqual(audit.metrics["hash_line_anchors"], 1)
            self.assertIn(
                "VOLATILE_LINE_ANCHORS",
                {issue.code for issue in audit.issues},
            )

    def test_html_detects_github_style_line_anchor(self) -> None:
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "guide.html"
            text = (
                "<!doctype html><html lang=\"zh-CN\"><head>"
                "<meta name=\"viewport\" content=\"width=device-width\">"
                "<title>Guide</title></head><body><main><h1>Guide</h1>"
                "<p>Owner: engine/query.go#L12.</p></main></body></html>"
            )

            audit = audit_doc.audit_html(path, text)

            self.assertEqual(audit.metrics["line_anchors"], 1)
            self.assertEqual(audit.metrics["hash_line_anchors"], 1)

    def test_markdown_detects_qualified_colon_line_anchor(self) -> None:
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "guide.md"
            audit = audit_doc.audit_markdown(
                path,
                "# Guide\n\nOwner: `engine/query.go:12-18`.\n",
            )

            self.assertEqual(audit.metrics["line_anchors"], 1)
            self.assertEqual(audit.metrics["qualified_line_anchors"], 1)

    def test_markdown_ignores_chinese_numeric_values(self) -> None:
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "guide.md"
            audit = audit_doc.audit_markdown(
                path,
                "# Guide\n\n端口:8080，错误码:404，时间 12:30。\n",
            )

            self.assertEqual(audit.metrics["line_anchors"], 0)
            self.assertNotIn(
                "VOLATILE_LINE_ANCHORS",
                {issue.code for issue in audit.issues},
            )

    def check_guide(self, text: str) -> audit_doc.Audit:
        return audit_doc.audit_markdown(Path("guide.md"), text)

    def test_duplicate_headings_are_scoped_to_their_parent(self) -> None:
        result = self.check_guide(
            "# 使用说明\n## 终端\n### 结果\n## 脚本\n### 结果\n### 结果\n## 脚本\n"
        )
        duplicates = [x.line for x in result.issues if x.code == "DUPLICATE_HEADING"]
        self.assertEqual(duplicates, [6, 7])

    def test_example_fence_does_not_create_a_heading_link_or_chart(self) -> None:
        result = self.check_guide(
            "# Example\n````md\n```mermaid\nflowchart LR\n```\n"
            "# Sample\n[example](non-existent-file.md)\n````\n"
        )
        self.assertEqual(result.metrics["h1"], 1)
        self.assertEqual(result.metrics["mermaid"], 0)
        self.assertEqual(result.issues, [])

    def test_only_a_long_enough_bare_delimiter_closes_a_fence(self) -> None:
        for invalid in ("~~~", "~~~~sh", "~~~~ text", "````", "    ~~~~"):
            with self.subTest(invalid=invalid):
                result = self.check_guide("# Example\n~~~~md\n" + invalid + "\n")
                self.assertIn("UNCLOSED_FENCE", {x.code for x in result.issues})

    def test_real_diagram_counts_both_fence_styles_and_requires_content(self) -> None:
        result = self.check_guide(
            "# Example\n~~~mermaid\nflowchart LR\n%% accTitle: Comment\n"
            "accDescr:   \nA-->B\n~~~~\n"
            "```mermaid\nflowchart LR\naccTitle: Route\naccDescr {\nA to B\n}\nA-->B\n```\n"
        )
        self.assertEqual(result.metrics["mermaid"], 2)
        self.assertEqual(
            [(x.code, x.line) for x in result.issues],
            [("MERMAID_ACC_TITLE", 2), ("MERMAID_ACC_DESCRIPTION", 2)],
        )

    def test_inline_example_is_not_a_link_but_symbol_link_still_counts(self) -> None:
        result = self.check_guide(
            "# Example\n`[demo](not-a-path.md)`\n[`Read`](missing.go)\n"
            "``[link](example.md) and `code` here``\n"
        )
        self.assertEqual(
            [x.line for x in result.issues if x.code == "BROKEN_LOCAL_LINK"], [3]
        )

    def test_link_title_and_balanced_parentheses(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            (Path(tmp) / "tools(v1).md").touch()
            (Path(tmp) / "guide note.md").touch()
            result = audit_doc.audit_markdown(
                Path(tmp) / "doc.md",
                '# Guide\n[tools](tools(v1).md "tools")\n[notes](<guide note.md>)\n',
            )
            self.assertEqual(result.issues, [])

    def test_html_skip_target_and_figure_caption_belong_to_the_right_element(self) -> None:
        result = audit_doc.audit_html(
            Path("demo.html"),
            '<!doctype html><html lang="zh"><head><title>YHC</title>'
            '<meta name="viewport" content="width=device-width"></head><body>'
            '<a class="skip" href="#main">正文</a><nav></nav><main id="content">'
            '<h1>YHC</h1><figure><img src="missing.png"></figure>'
            '<figcaption>Outside</figcaption></main></body></html>',
        )
        self.assertTrue(
            {"SKIP_LINK", "FIGURE_CAPTION", "MISSING_ALT", "BROKEN_LOCAL_LINK"}
            <= {x.code for x in result.issues}
        )

    def test_html_allows_alternative_main_id_and_decorative_image(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            (Path(tmp) / "art.png").touch()
            result = audit_doc.audit_html(
                Path(tmp) / "doc.html",
                '<!doctype html><html lang="zh"><head><title>YHC</title>'
                '<meta name="viewport" content="width=device-width"></head><body>'
                '<a href="#content">跳至正文</a><nav></nav><main id="content">'
                '<h1>YHC</h1><figure><img src="art.png" alt=""><figcaption>'
                '示例</figcaption></figure></main></body></html>',
            )
            self.assertEqual(result.issues, [])

    def test_html_empty_title_and_missing_fragment_are_reported(self) -> None:
        result = audit_doc.audit_html(
            Path("doc.html"),
            '<html><head><title> </title></head><body><a href="#unknown">go</a>'
            '<main id="content"><h1>test</h1></main></body></html>',
        )
        self.assertTrue({"TITLE", "BROKEN_FRAGMENT"} <= {x.code for x in result.issues})

    def test_cli_distinguishes_warnings_errors_and_unreadable_input(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "example.md"
            command = [sys.executable, audit_doc.__file__, "--format", "json", str(path)]
            path.write_text("# Example\n[missing](missing.md)\n")
            warning = subprocess.run(command, text=True, capture_output=True)
            self.assertEqual(warning.returncode, 0)
            self.assertEqual(
                json.loads(warning.stdout)[0]["issues"][0]["code"], "BROKEN_LOCAL_LINK"
            )
            strict = subprocess.run([*command, "--strict"], capture_output=True)
            self.assertEqual(strict.returncode, 1)
            path.write_text("## Incomplete\n")
            self.assertEqual(subprocess.run(command, capture_output=True).returncode, 1)
            path.unlink()
            self.assertEqual(subprocess.run(command, capture_output=True).returncode, 2)

    def test_mermaid_comments_do_not_label_a_diagram(self) -> None:
        result = self.check_guide(
            "# Example\n~~~mermaid\nflowchart LR\naccTitle: %% pending\n"
            "accDescr {\n%% pending\n}\nA-->B\n~~~\n"
        )
        self.assertEqual(
            {x.code for x in result.issues}, {"MERMAID_ACC_TITLE", "MERMAID_ACC_DESCRIPTION"}
        )


if __name__ == "__main__":
    unittest.main()
