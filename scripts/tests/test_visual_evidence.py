"""Exercise the real capture entry points in disposable checkouts only."""

import os
import shutil
import subprocess
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[2]
VISUAL = Path("apps/web/tests/visual")
EVIDENCE = Path(".codex/evidence/frontend-v2")
MATRICES = {
    "home": "responsive-continuity",
    "refinement": "chat-home-visual-refinement/refinement",
    "agent-lifecycle": "agent-lifecycle",
    "wait-cot": "wait-progress-cot/harness",
    "upload": "unified-attachments",
    "ui-remediation": "ui-remediation",
    "research": "research-contract",
}
SPECIAL_RUNNERS = {
    "ui-remediation": "ui-remediation/capture-matrix.sh",
    "research": "research/capture-contract.sh",
}


def git(repo, *args):
    subprocess.run(["git", *args], cwd=repo, check=True, capture_output=True)


@pytest.fixture
def repo(tmp_path, monkeypatch):
    for key in list(os.environ):
        if key.startswith(("GIT_", "PHYTOMNI_VISUAL_")):
            monkeypatch.delenv(key)
    monkeypatch.setenv("GIT_CONFIG_GLOBAL", os.devnull)
    monkeypatch.setenv("PATH", f"{tmp_path}{os.pathsep}{os.environ['PATH']}")
    browser = tmp_path / "agent-browser"
    browser.write_text(
        '#!/bin/sh\n[ "$3" = close ] && exit 0\necho "$2" >> sessions\nexit 42\n'
    )
    browser.chmod(0o700)
    for pattern in ("*/*.sh", "chat/*.js", "ui-remediation/assert-contracts.js", "*.sh"):
        for source in (ROOT / VISUAL).glob(pattern):
            target = tmp_path / source.relative_to(ROOT)
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(source, target)
    for name in (
        "tests/unit/views/chat/chat-visual-fixtures.spec.ts",
        "src/views/chat/components/ChatComposer.vue",
        "tests/visual/chat/fixture-registry.ts",
    ):
        target = tmp_path / "apps/web" / name
        target.parent.mkdir(parents=True, exist_ok=True)
        target.touch()
    git(tmp_path, "init", "-q")
    git(tmp_path, "add", "apps/web")
    git(
        tmp_path,
        "-c", "user.name=Fixture",
        "-c", "user.email=fixture@example.org",
        "commit", "-qm", "Fixture",
    )
    return tmp_path


def capture(repo, name):
    runner = SPECIAL_RUNNERS.get(name, f"chat/capture-{name}-matrix.sh")
    return subprocess.run(
        ["bash", VISUAL / runner],
        cwd=repo, text=True, capture_output=True, timeout=30,
    )


@pytest.mark.parametrize("name", MATRICES)
def test_failed_reruns_keep_existing_evidence_and_separate_sessions(repo, name):
    matrix = repo / EVIDENCE / MATRICES[name]
    old = matrix
    if name == "wait-cot":
        old = repo / ".codex/evidence/wait-progress-cot/harness"
    old.mkdir(parents=True)
    ledger = old / "visual-review-ledger.md"
    ledger.write_text("Reviewed")
    for attempt in (1, 2):
        result = capture(repo, name)
        assert result.returncode == 42, result.stderr
        assert ledger.read_text() == "Reviewed"
        runs = list(matrix.glob("run-*"))
        assert len(runs) == attempt
        if attempt == 1:
            screenshot = runs[0] / "existing.png"
            screenshot.write_bytes(b"original")
    assert screenshot.read_bytes() == b"original"
    assert len(set((repo / "sessions").read_text().splitlines())) == 2


@pytest.fixture
def successful_browser(repo):
    # Only simulate browser I/O: the real matrix must count and pair its own files.
    (repo / "agent-browser").write_text(
        """#!/bin/sh
case "$3" in
    eval) echo '{"pass":true}' ;;
    screenshot) echo synthetic > "$4" ;;
    close) echo "$2" >> closed ;;
esac
"""
    )


@pytest.mark.parametrize("name,count", [("ui-remediation", 16), ("research", 4)])
def test_successful_recapture_preserves_previous_files(repo, successful_browser, name, count):
    matrix = repo / EVIDENCE / MATRICES[name]
    previous = set()
    for _ in range(2):
        result = capture(repo, name)
        assert result.returncode == 0, result.stderr
        (fresh,) = set(matrix.glob("run-*")) - previous
        assert f"Evidence directory: {fresh}" in result.stderr
        assert fresh.stat().st_mode & 0o077 == 0
        images = list(fresh.glob("*.png"))
        assert len(images) == count
        for image in images:
            assert image.stat().st_size > 0
            assert image.with_suffix(".contract.json").stat().st_size > 0
            if name == "ui-remediation":
                assert image.with_suffix(".errors.txt").is_file()
                assert image.with_suffix(".console.txt").is_file()
        if not previous:
            reviewed = images[0]
            reviewed.write_bytes(b"reviewed")
        previous.add(fresh)
    assert reviewed.read_bytes() == b"reviewed"
    assert len(set((repo / "closed").read_text().splitlines())) == 2


def test_successful_lifecycle_recapture_preserves_manual_review(repo, successful_browser):
    matrix = repo / EVIDENCE / MATRICES["agent-lifecycle"]
    ledger = "visual-review-ledger.md"
    first = capture(repo, "agent-lifecycle")
    assert first.returncode == 0, first.stderr
    (reviewed,) = matrix.glob(f"run-*/{ledger}")
    reviewed.write_text("Human review")
    second = capture(repo, "agent-lifecycle")
    assert second.returncode == 0, second.stderr
    (fresh,) = set(matrix.glob(f"run-*/{ledger}")) - {reviewed}
    assert fresh.read_text().count("| Pending |") == 60
    assert reviewed.read_text() == "Human review"


@pytest.mark.parametrize("name", ["", "/tmp", "../other", "chat/../../elsewhere"])
def test_rejects_non_matrix_paths(repo, name):
    result = subprocess.run(
        ["bash", VISUAL / "new-evidence-run.sh", name], cwd=repo, capture_output=True
    )
    assert result.returncode == 1
    assert not (repo / EVIDENCE).exists()


@pytest.mark.parametrize("name", MATRICES)
@pytest.mark.parametrize("variable", ["PHYTOMNI_VISUAL_EVIDENCE_DIR", "PHYTOMNI_VISUAL_OUTPUT_DIR"])
def test_rejects_output_override_before_opening_browser(repo, monkeypatch, name, variable):
    other = repo / "other"
    other.mkdir()
    marker = other / "keep"
    marker.touch()
    monkeypatch.setenv(variable, str(other))
    result = capture(repo, name)
    assert marker.exists()
    assert result.returncode != 0 and variable in result.stderr
    assert not (repo / EVIDENCE).exists()
    assert not (repo / "sessions").exists()


@pytest.mark.parametrize("relative", [".codex", EVIDENCE, EVIDENCE / MATRICES["home"]])
def test_rejects_redirected_evidence_tree(repo, relative):
    target = repo / "elsewhere"
    target.mkdir()
    link = repo / relative
    link.parent.mkdir(parents=True, exist_ok=True)
    link.symlink_to(target, target_is_directory=True)
    assert capture(repo, "home").returncode != 0
    assert not list(target.iterdir())
    assert not (repo / "sessions").exists()


@pytest.mark.parametrize("change", ["staged", "unstaged", "untracked"])
def test_upload_requires_clean_web_inputs_before_capture(repo, change):
    path = repo / "apps/web" / {
        "staged": "tests/visual/chat/fixture-registry.ts",
        "unstaged": "src/views/chat/components/ChatComposer.vue",
        "untracked": "src/new.ts",
    }[change]
    path.write_text("// modified")
    if change == "staged":
        git(repo, "add", path)
    result = capture(repo, "upload")
    assert result.returncode != 0 and "clean" in result.stderr
    assert not (repo / EVIDENCE).exists()
    assert not (repo / "sessions").exists()
