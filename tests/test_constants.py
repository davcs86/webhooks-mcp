import ast
import re
from pathlib import Path

SRC = Path(__file__).resolve().parents[1] / "src" / "webhooks_mcp"


def test_every_constant_has_a_consumer():
    tree = ast.parse((SRC / "constants.py").read_text())
    names = [
        t.id
        for node in tree.body
        if isinstance(node, ast.Assign)
        for t in node.targets
        if isinstance(t, ast.Name) and t.id.isupper()
    ]
    sources = "\n".join(p.read_text() for p in SRC.glob("*.py") if p.name != "constants.py")
    unused = [n for n in names if not re.search(rf"\b{n}\b", sources)]
    assert unused == []
    assert len(names) == 29
