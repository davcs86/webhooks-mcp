import ast
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SRC = ROOT / "src" / "webhooks_mcp"
FINDINGS = ROOT / "docs" / "context-constitution-findings.md"


def _constants() -> list[str]:
    names = []
    for node in ast.parse((SRC / "constants.py").read_text()).body:
        if isinstance(node, ast.Assign):
            targets = node.targets
        elif isinstance(node, ast.AnnAssign):
            targets = [node.target]
        else:
            continue
        names += [t.id for t in targets if isinstance(t, ast.Name) and t.id.isupper()]
    return names


def _loaded_names() -> set[str]:
    return {
        node.id
        for path in SRC.glob("*.py")
        if path.name != "constants.py"
        for node in ast.walk(ast.parse(path.read_text()))
        if isinstance(node, ast.Name) and isinstance(node.ctx, ast.Load)
    }


def test_every_constant_has_a_consumer():
    used = _loaded_names()
    assert [n for n in _constants() if n not in used] == []


def test_findings_log_states_the_constant_count():
    stated = re.findall(r"All (\d+) constants in `constants\.py`", FINDINGS.read_text())
    assert stated == [str(len(_constants()))], (
        "findings log must say: All N constants in `constants.py`"
    )
