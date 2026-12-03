"""Levantamento antes da coleta e ligação a um perigo do mesmo ciclo."""
import unittest
import uuid
from datetime import datetime, timedelta, timezone

from apuracao_demo import TECH
from coleta_demo import ADMIN, ALFA, BETA, RH
import coleta_demo


class Preliminar(unittest.TestCase):
    expect = coleta_demo.ColetaDemo.expect

    def test_levantamento_antes_da_coleta(self):
        cycle = self.expect(201, ALFA, ADMIN, "POST", {"name": "Levantamento fictício", "purpose": "Aceite",
                            "eligible": 5, "matrixSize": 4, "deadline": (datetime.now(timezone.utc) + timedelta(days=1)).isoformat()})["id"]
        root = ALFA + "/" + cycle
        url = root + "/preliminary"
        note = {"id": str(uuid.uuid4()), "location": "Expedição fictícia", "observation": "Filas no fechamento",
                "source": "Observação do turno", "response": "Redistribuir conferência"}
        self.assertEqual(self.expect(200, url, ADMIN), [])
        for auth in (BETA, RH, TECH):
            self.expect(404, url, auth)
            self.expect(404, url, auth, "POST", note)
        self.expect(400, url, ADMIN, "POST", {**note, "source": ""})
        self.expect(204, url, ADMIN, "POST", note)
        self.expect(204, url, ADMIN, "POST", note)
        self.expect(409, url, ADMIN, "POST", {**note, "source": "Outra fonte"})
        test = self.expect(200, root + "/test", ADMIN, "POST")
        self.expect(404, ALFA + "/" + test["id"] + "/preliminary", ADMIN)
        token = "Survey " + self.expect(200, root + "/open", ADMIN, "POST")["token"]
        inst = self.expect(200, "/survey", token)["instrument"]
        answers = {i["id"]: 1 for i in inst["itens"]}
        answers["1B"] = 2
        for _ in range(5):
            self.expect(204, "/survey/submissions", token, "POST", {"key": str(uuid.uuid4()), "answers": answers, "consent": True})
        self.expect(200, root + "/close", ADMIN, "POST")
        row, = self.expect(200, url, TECH)
        self.assertEqual(row["location"], note["location"])
        assessment = root + "/assessment"
        risk = self.expect(200, assessment, TECH)["scopes"][0]["risks"][0]
        body = {"sector": "", "hazard": risk["name"], "revision": 0,
                "fields": {k: "Fictício" for k in ("source","circumstances","activities","groups","harm","controls","evidence")}}
        self.expect(404, assessment + "/inventory", TECH, "POST", {**body, "preliminary": str(uuid.uuid4())})
        self.expect(204, assessment + "/inventory", TECH, "POST", {**body, "preliminary": row["id"]})
        entry, = self.expect(200, assessment, TECH)["inventory"]
        self.assertEqual((entry["preliminary"], entry["preliminaryLocation"]), (row["id"], note["location"]))


if __name__ == "__main__":
    unittest.main(verbosity=2)
