import lzma
import subprocess
import sys
import tarfile
from io import BytesIO
from pathlib import Path

import pytest

from enjambre import al_registro as ar


def test_ida_y_vuelta(tmp_path):
    (tmp_path / "a" / "b").mkdir(parents=True)
    (tmp_path / "a" / "b" / "x.jsonl").write_text("".join(f'{{"id": {i}, "texto": "ñandú {i * 7919 % 1000}"}}\n' for i in range(4000)), encoding="utf-8")
    r = tmp_path / "registro.txt"
    p = subprocess.run([sys.executable, "-m", "enjambre.al_registro", "q4", str(tmp_path / "a"), "b", "no-esta"], cwd=Path(__file__).resolve().parents[2], env={"REGISTRO": str(r), "PATH": "/usr/bin:/bin"},
                       capture_output=True, text=True, check=True)
    assert "faltan no-esta" in p.stdout
    t = r.read_text()
    assert max(map(len, t.splitlines())) < 490 and ar.juntar(t.replace("PUESTO", "x"), "q4") is None and ar.juntar(t.replace("POR q4 3 ", "POR q4 x "), "q4") is None
    z = ar.juntar("ruido\nGRANDE: | " + t, "q4")
    with tarfile.open(fileobj=BytesIO(lzma.decompress(z))) as f:
        assert f.extractfile("b/x.jsonl").read() == (tmp_path / "a" / "b" / "x.jsonl").read_bytes()
    i = t.index("POR q4 2 ") + 20
    with pytest.raises(ValueError):
        ar.juntar(t[:i] + ("A" if t[i] != "A" else "B") + t[i + 1:], "q4")
