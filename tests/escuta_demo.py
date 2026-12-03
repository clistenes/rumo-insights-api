"""Aceite HTTP da escuta protegida com textos exclusivamente fictícios."""
import unittest
import uuid

import apuracao_demo as ap
from coleta_demo import ADMIN, ALFA, BETA, RH


class Escuta(unittest.TestCase):
    expect = ap.Apuracao.expect
    cycle = ap.Apuracao.cycle
    close = ap.Apuracao.close

    def write(self, count, first="", second="", sector=None, excluded=False):
        questions = self.instrument["abertas"]
        opens = {q["id"]: v for q, v in zip(questions, (first, second))}
        for _ in range(count):
            self.expect(204, "/survey/submissions", self.token, "POST", {
                "key": str(uuid.uuid4()), "consent": True, "open": opens,
                "answers": {k: 0 for k in self.normal} if excluded else self.normal,
                "sectorId": sector,
            })

    def test_revisao_liberacao_retirada(self):
        self.cycle("Escuta com revisão")
        path = self.assessment + "/listening"
        self.expect(404, path, ap.TECH)
        self.write(4, "Não falta autonomia. Comunicação adequada.", "Autonomia para decidir. FICCAO-412")
        self.write(1, "Comunicação e autonomia.", excluded=True)
        self.write(5)
        before = self.close()
        rows = self.expect(200, path, ap.TECH)
        self.assertEqual({r["theme"] for r in rows}, {"Autonomia", "Comunicação e mudanças"})
        for r in rows:
            self.assertEqual((r["people"], r["writers"], r["completed"]), (5, 5, 10))
        self.assertNotIn("FICCAO", str(rows))
        self.assertEqual(self.expect(200, path, ADMIN), [])
        cmd = {"action": "release", "revision": 0, "sector": "", "theme": "Autonomia"}
        self.expect(409, path, ap.TECH, "POST", cmd)
        for profile in (BETA, RH, "Bearer rumo-demo-parceira"):
            self.expect(404, path, profile)
        review = {**cmd, "action": "review", "synthesis": "A equipe descreveu espaço para decidir.",
                  "sources": ["Entrevista", "Respostas abertas"]}
        self.expect(404, path, ADMIN, "POST", review)
        self.expect(204, path, ap.TECH, "POST", review)
        self.expect(409, path, ap.TECH, "POST", review)
        self.assertEqual(self.expect(200, path, ADMIN), [])
        cmd["revision"] = 1
        self.expect(204, path, ap.TECH, "POST", cmd)
        released, = self.expect(200, path, ADMIN)
        self.assertEqual(released["synthesis"], review["synthesis"])
        self.assertEqual(released["sources"], ["Respostas abertas", "Entrevista"])
        self.expect(204, path, ap.TECH, "POST", {**cmd, "action": "withhold"})
        self.assertEqual(self.expect(200, path, ADMIN), [])
        self.expect(204, path, ap.TECH, "POST", cmd)
        self.expect(204, path, ap.TECH, "POST", {**review, "revision": 1})
        self.assertEqual(self.expect(200, path, ADMIN), [])
        self.assertEqual(self.expect(200, self.assessment, ap.TECH), before)

    def test_complementos_e_temas_raros(self):
        a, b = [s["id"] for s in self.expect(200, ALFA.replace("/cycles", "/sectors"), ADMIN)[:2]]
        for writers in (3, 5):
            self.cycle("Escuta setorial protegida", (a, b))
            self.write(5, "Comunicação e autonomia", sector=a)
            self.write(writers, "Comunicação", sector=b)
            if writers == 3:
                self.write(2, sector=b)
            self.close()
            path = self.assessment + "/listening"
            rows = self.expect(200, path, ap.TECH)
            if writers == 3:
                self.assertEqual(rows, [])
            else:
                self.assertEqual({r["sector"] for r in rows if r["theme"] == "Comunicação e mudanças"}, {"", a, b})
            self.expect(404, path, ap.TECH, "POST", {"action": "review", "sector": b,
                        "theme": "Autonomia", "revision": 0, "synthesis": "Texto fictício"})


if __name__ == "__main__":
    unittest.main(verbosity=2)
