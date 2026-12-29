"""Confere o instrumento do seed de desenvolvimento contra o pacote V8.1.12."""
import hashlib
import json
from pathlib import Path
import re
import unittest

API_ROOT = Path(__file__).resolve().parents[1]
REFERENCE = API_ROOT / "docs/Rumo_Insights_V8_1_12_Desenvolvedor-6/dist/index.html"
SEED = API_ROOT.parent / "bd/tests/fixtures/stage2_demo.sql"


class InstrumentoColeta(unittest.TestCase):
    def test_referencia_congelada(self):
        source = REFERENCE.read_bytes()
        self.assertEqual(hashlib.sha256(source).hexdigest(),
                         "2a2688bd4f00dc0e2c639ff6ddd9a4c7972d661a8e1b7868539624509e188ca3")
        html = source.decode("utf-8")
        package, _ = json.JSONDecoder().raw_decode(html.split("const P = ", 1)[1])
        expected = {key: package["inst"][key] for key in ("itens", "escalas", "abertas", "abertas_antes")}
        texts = html.split("const TXT_PADRAO={", 1)[1].split("const textos=", 1)[0]
        expected["textos"] = {key: value for key, _, value in re.findall(r"(\w+):([`'])(.*?)\2", texts, re.S)}
        stored = json.loads(SEED.read_text(encoding="utf-8").split("$instrumento$")[1])
        self.assertEqual(expected, stored)
        self.assertEqual(expected, json.loads((API_ROOT / "cmd/api/instrument_v8112.json").read_bytes()))
        self.assertEqual(len(stored["itens"]), 40)
        self.assertEqual(len(stored["escalas"]), 7)
        self.assertEqual([q["id"] for q in stored["abertas"]], ["OBS", "AB1"])


if __name__ == "__main__":
    unittest.main(verbosity=2)
