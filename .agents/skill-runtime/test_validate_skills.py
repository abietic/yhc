"""Exercise installed and distributed skills without depending on local extensions."""

import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

import validate_skills


class BundleTest(unittest.TestCase):
    def setUp(self) -> None:
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.skills = self.root / ".agents" / "skills"
        source = Path(__file__).resolve().parents[1]
        for name in validate_skills.ANALYZED_SKILLS:
            shutil.copytree(source / "skills" / name, self.skills / name)
        self.git("init", "--quiet")
        self.git("add", ".agents/skills")

    def git(self, *args: str) -> None:
        subprocess.run(["git", "-C", str(self.root), *args], check=True)

    def local(self) -> Path:
        (self.root / ".gitignore").write_text("/.agents/skills/extra/\n")
        folder = self.skills / "extra"
        (folder / "agents").mkdir(parents=True)
        (folder / "SKILL.md").write_text(
            "---\nname: extra\ndescription: Run by name.\ndisable-model-invocation: true\n---\n"
        )
        return folder / "agents" / "openai.yaml"

    def test_ignored_extension_is_checked_only_when_requested(self) -> None:
        manifest = self.local()
        self.assertEqual(validate_skills.validate_repository(self.root), [])
        self.assertTrue(validate_skills.validate_repository(self.root, include_local=True))
        manifest.write_text(
            "interface:\n  display_name: Demo\n  short_description: A demo\n"
            "policy:\n  allow_implicit_invocation: false\n"
        )
        self.assertEqual(validate_skills.validate_repository(self.root, include_local=True), [])

    def test_user_invocation_must_agree_across_clients(self) -> None:
        manifest = self.local()
        manifest.write_text("interface:\n  display_name: Demo\n  short_description: Example\n")
        errors = validate_skills.validate_repository(self.root, include_local=True)
        self.assertTrue(any("allow_implicit_invocation" in x for x in errors), errors)

    def test_project_metadata_stays_strict_even_if_name_was_once_ignored(self) -> None:
        folder = self.skills / "ask-matt"
        folder.mkdir()
        (folder / "SKILL.md").write_text(
            "---\nname: ask-matt\ndescription: Test\ndisable-model-invocation: true\n---\n"
        )
        errors = validate_skills.validate_repository(self.root)
        self.assertTrue(any("frontmatter" in x and "ask-matt" in x for x in errors), errors)
        self.assertTrue(any("openai.yaml" in x for x in errors), errors)

    def test_missing_tracked_entrypoint_is_detected(self) -> None:
        (self.skills / "write-docs" / "SKILL.md").unlink()
        errors = validate_skills.validate_repository(self.root)
        self.assertTrue(any("write-docs/SKILL.md" in x for x in errors), errors)

    def test_removing_a_required_skill_from_the_index_does_not_hide_it(self) -> None:
        shutil.rmtree(self.skills / "defect-investigation")
        self.git("add", "-u")
        errors = validate_skills.validate_repository(self.root)
        self.assertTrue(any("defect-investigation/SKILL.md" in x for x in errors), errors)

    def test_archive_and_worktree_use_the_same_required_bundle(self) -> None:
        (self.root / ".git").rename(self.root / "saved-git")
        self.assertEqual(validate_skills.validate_repository(self.root), [])
        shutil.rmtree(self.skills / "tui-runtime-change")
        self.assertTrue(validate_skills.validate_repository(self.root))

    def test_git_file_in_checkout_discovers_new_skills(self) -> None:
        checkout = self.root / "checkout"
        self.git(
            "init", "--quiet", "--separate-git-dir", str(self.root / "gitdir"), str(checkout)
        )
        self.assertTrue((checkout / ".git").is_file())
        folder = checkout / ".agents" / "skills" / "new"
        folder.mkdir(parents=True)
        (folder / "SKILL.md").write_text("---\nname: new\ndescription: New\n---\n")
        self.assertIn("new", validate_skills.project_names(checkout))

    def test_project_invocation_policy_is_explicit(self) -> None:
        for name in ("write-docs", "human-agent-docs"):
            manifest = self.skills / name / "agents" / "openai.yaml"
            before = manifest.read_text()
            changed = before.split("policy:")[0]
            if name == "write-docs":
                changed += "policy:\n  allow_implicit_invocation: false\n"
            manifest.write_text(changed)
            errors = validate_skills.validate_repository(self.root)
            self.assertTrue(any(f"{name}/agents/openai.yaml" in x for x in errors), errors)
            manifest.write_text(before)

    def test_damaged_project_manifest_is_a_diagnostic(self) -> None:
        manifest = self.skills / "iteration-workflow" / "agents" / "openai.yaml"
        manifest.write_text("interface: []\npolicy: broken\n")
        errors = validate_skills.validate_repository(self.root)
        self.assertTrue(any("interface" in x for x in errors), errors)


if __name__ == "__main__":
    unittest.main()
