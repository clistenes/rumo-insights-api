"""Verifica a procedência das regras declarativas usadas na apuração V8.1.12."""
import hashlib
import json
import re
import unittest
from instrumento_coleta import API_ROOT, REFERENCE


def records(html, label):
    block = html.split(f"const {label}=[", 1)[1].split("];", 1)[0]
    return re.findall(r"\{([^{}]+)\}", block)


def text_field(row, name):
    return re.search(r"(?:^|,)" + name + r":'([^']+)'", row)[1]


def list_field(row, name):
    return re.findall(r"'([^']+)'", re.search(r"(?:^|,)" + name + r":\[([^\]]+)\]", row)[1])


class MetodoApuracao(unittest.TestCase):
    def test_metodo_versionado(self):
        rules = json.loads((API_ROOT / "cmd/api/method_v8112.json").read_text())
        source = REFERENCE.read_bytes()
        self.assertEqual(hashlib.sha256(source).hexdigest(), rules["sourceSHA256"])
        html = source.decode()
        package, _ = json.JSONDecoder().raw_decode(html.split("const P = ", 1)[1])
        sub = [{"id": d["id"], "name": d["nome"], "items": d["itens"], "direction": d["dir"]}
               for d in package["inst"]["dims"]]
        self.assertEqual(sub, rules["subdimensions"])
        dims = [dict(id=text_field(row, "id"), name=text_field(row, "nome"),
                     direction=text_field(row, "dir"), domain=text_field(row, "dom"),
                     items=list_field(row, "itens")) for row in records(html, "VAL")]
        self.assertEqual(rules["dimensions"], dims)
        hazards = [dict(name=text_field(row, "h"), dimensions=list_field(row, "d"),
                       s4=int(re.search(r"s4:(\d+)", row)[1]), s5=int(re.search(r"s5:(\d+)", row)[1]))
                   for row in records(html, "HAZ")]
        self.assertEqual(rules["hazards"], hazards)
        choices = html.split("const OBRIG_ALT=[", 1)[1].split("];", 1)[0]
        self.assertEqual(rules["alternatives"], re.findall(r"'([^']+)'", choices))


if __name__ == "__main__":
    unittest.main(verbosity=2)
