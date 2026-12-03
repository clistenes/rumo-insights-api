"""Aceite do inventário e da matriz no mesmo ciclo oficial fictício."""
import unittest
import uuid

import apuracao_demo as ap
from coleta_demo import ADMIN, RH, BETA


class Inventario(unittest.TestCase):
    expect = ap.Apuracao.expect
    cycle = ap.Apuracao.cycle
    submit = ap.Apuracao.submit
    close = ap.Apuracao.close

    def test_caracterizacao_revisoes_e_extrato(self):
        self.cycle("Inventário de demonstração")
        for _ in range(5):
            self.submit()
        before = self.close()
        scope = before["scopes"][0]
        risk = scope["risks"][0]
        path = self.assessment + "/inventory"
        fields = {k: "Fictício " + k for k in ("source", "circumstances", "activities", "groups", "harm", "controls", "evidence")}
        body = {"sector": "", "hazard": risk["name"], "revision": 0, "fields": fields}
        for profile in (ADMIN, RH, BETA):
            self.expect(404, path, profile, "POST", body)
        self.expect(404, path, ap.TECH, "POST", {**body, "sector": str(uuid.uuid4())})
        self.expect(400, path, ap.TECH, "POST", {**body, "fields": {**fields, "harm": ""}})
        self.expect(204, path, ap.TECH, "POST", body)
        self.expect(409, path, ap.TECH, "POST", body)
        self.assertNotIn("inventory", self.expect(200, self.assessment, ADMIN))
        release = {"kind": "risk_matrix", "release": True}
        self.expect(204, self.assessment + "/release", ap.TECH, "POST", release)
        client = self.expect(200, self.assessment, ADMIN)
        item, = client["inventory"]
        self.assertEqual(item["fields"], fields)
        self.assertEqual(client["scopes"][0]["risks"][0], risk)
        url = self.assessment + "/export/tecnico"
        status, raw = ap.download(url, ADMIN)
        self.assertEqual(status, 200)
        self.assertIn(fields["evidence"], raw.decode())
        edit = {**fields, "evidence": "Referência revisada fictícia"}
        self.expect(204, path, ap.TECH, "POST", {**body, "revision": 1, "fields": edit})
        self.assertNotIn("inventory", self.expect(200, self.assessment, ADMIN))
        self.assertNotIn(fields["evidence"], ap.download(url, ADMIN)[1].decode())
        self.expect(204, self.assessment + "/release", ap.TECH, "POST", release)
        self.assertEqual([r["revision"] for r in self.expect(200, self.assessment, ap.TECH)["inventory"]], [2, 1])
        client = self.expect(200, self.assessment, ADMIN)
        self.assertEqual([r["revision"] for r in client["inventory"]], [2])
        self.assertIn(edit["evidence"], ap.download(url, ADMIN)[1].decode())


if __name__ == "__main__":
    unittest.main(verbosity=2)
