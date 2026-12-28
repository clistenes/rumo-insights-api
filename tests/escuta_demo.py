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

    def test_fontes_de_campo_e_base_distinta(self):
        self.cycle("Caderno de campo")
        self.write(5, "Autonomia")
        self.close()
        path = self.assessment + "/listening/fieldwork"
        p, q = str(uuid.uuid4()), str(uuid.uuid4())
        note = {"id": str(uuid.uuid4()), "source": "Entrevista", "theme": "Turnos",
                "note": "Nota coletiva fictícia", "participants": [p], "sector": ""}
        for auth in (ADMIN, BETA, RH):
            self.expect(404, path, auth)
            self.expect(404, path, auth, "POST", note)
        self.expect(204, path, ap.TECH, "POST", note)
        self.expect(204, path, ap.TECH, "POST", note)
        self.expect(409, path, ap.TECH, "POST", {**note, "note": "Outra nota fictícia"})
        self.expect(400, path, ap.TECH, "POST", {**note, "participants": ["Nome"]})
        self.expect(404, path, ap.TECH, "POST", {**note, "sector": str(uuid.uuid4())})
        for source, participants in [("Observação", [p]), ("Grupo de discussão", [p,q,q]), ("Análise documental", [])]:
            self.expect(204, path, ap.TECH, "POST", {**note, "id": str(uuid.uuid4()),
                                                     "source": source, "participants": participants})
        self.expect(400, path, ap.TECH, "POST", {**note, "source": "Análise documental"})
        field = self.expect(200, path, ap.TECH)
        self.assertEqual((field["participants"], len(field["notes"])), (2,4))
        theme, = field["themes"]
        self.assertEqual((theme["theme"], theme["people"], len(theme["sources"])), ("Turnos", 2, 4))
        auto, = self.expect(200, self.assessment + "/listening", ap.TECH)
        self.assertEqual((auto["theme"], auto["people"]), ("Autonomia", 5))
        self.assertEqual(self.expect(200, self.assessment + "/listening", ADMIN), [])

    def test_sintese_de_campo_e_nova_fonte(self):
        self.cycle("Síntese de campo")
        self.write(5)
        self.close()
        path = self.assessment + "/listening"
        note = {"theme": "Tema emergente", "sector": "", "source": "Grupo de discussão",
                "note": "Contexto fictício", "participants": [str(uuid.uuid4()) for _ in range(5)]}
        self.expect(204, path + "/fieldwork", ap.TECH, "POST", {**note, "id": str(uuid.uuid4())})
        row, = self.expect(200, path, ap.TECH)
        self.assertEqual((row["basis"], row["people"], row["fieldParticipants"]), ("fieldwork", 5, 5))
        review = {"theme": row["theme"], "basis": "fieldwork", "sector": "", "action": "review",
                  "synthesis": "A equipe propôs um ajuste coletivo.", "revision": 0, "fieldVersion": row["fieldVersion"]}
        self.expect(204, path, ap.TECH, "POST", review)
        release = {**review, "action": "release", "revision": 1}
        self.expect(204, path, ap.TECH, "POST", release)
        published, = self.expect(200, path, ADMIN)
        self.assertEqual(published["synthesis"], review["synthesis"])
        self.assertEqual(published["sources"], ["Grupo de discussão"])
        for restricted in ("people", "fieldVersion", "fieldParticipants", "Contexto fictício"):
            self.assertNotIn(restricted, str(published))
        self.expect(204, path + "/fieldwork", ap.TECH, "POST", {**note, "source": "Análise documental",
                                                "participants": [], "id": str(uuid.uuid4())})
        self.assertEqual(self.expect(200, path, ADMIN), [])
        current, = self.expect(200, path, ap.TECH)
        self.assertTrue(current["needsReview"])
        self.expect(409, path, ap.TECH, "POST", release)
        self.expect(409, path, ap.TECH, "POST", {**release, "fieldVersion": current["fieldVersion"]})
        self.expect(204, path, ap.TECH, "POST", {**review, "revision": 1, "fieldVersion": current["fieldVersion"]})
        self.expect(204, path, ap.TECH, "POST", {**release, "revision": 2, "fieldVersion": current["fieldVersion"]})
        again, = self.expect(200, path, ADMIN)
        self.assertCountEqual(again["sources"], ["Grupo de discussão", "Análise documental"])

    def test_grafia_do_tema_preserva_a_revisao_de_campo(self):
        for first, second in [("turnos", "TURNOS"), ("TURNOS", "turnos")]:
            with self.subTest(first=first):
                self.cycle("Grafia de um tema de campo")
                self.write(5)
                self.close()
                path = self.assessment + "/listening"
                self.expect(204, path + "/fieldwork", ap.TECH, "POST", {
                    "id": str(uuid.uuid4()), "theme": first, "source": "Grupo de discussão",
                    "note": "Contexto fictício dos turnos.", "participants": [str(uuid.uuid4()) for _ in range(5)],
                })
                row, = self.expect(200, path, ap.TECH)
                review = {"basis": "fieldwork", "theme": row["theme"], "fieldVersion": row["fieldVersion"],
                          "revision": 0, "action": "review", "synthesis": "Síntese anterior dos turnos."}
                self.expect(204, path, ap.TECH, "POST", review)
                release = {**review, "revision": 1, "action": "release"}
                self.expect(204, path, ap.TECH, "POST", release)
                self.expect(204, path + "/fieldwork", ap.TECH, "POST", {
                    "id": str(uuid.uuid4()), "theme": second, "source": "Análise documental",
                    "note": "Outro contexto para o mesmo tema.", "participants": [],
                })
                self.assertEqual(self.expect(200, path, ADMIN), [])
                updated, = self.expect(200, path, ap.TECH)
                self.assertEqual((updated["theme"], updated["revision"], updated.get("synthesis")),
                                 (first, 1, review["synthesis"]))
                self.assertTrue(updated["needsReview"])
                notebook = self.expect(200, path + "/fieldwork", ap.TECH)
                self.assertEqual([t["theme"] for t in notebook["themes"]], [first])
                self.assertCountEqual([n["theme"] for n in notebook["notes"]], [first, second])
                self.assertEqual({n["reviewTheme"] for n in notebook["notes"]}, {first})
                self.expect(409, path, ap.TECH, "POST", release)
                self.expect(204, path, ap.TECH, "POST", {**review, "revision": 1,
                            "fieldVersion": updated["fieldVersion"], "synthesis": "Síntese revista com as duas fontes."})
                self.expect(204, path, ap.TECH, "POST", {**release, "revision": 2, "fieldVersion": updated["fieldVersion"]})
                released, = self.expect(200, path, ADMIN)
                self.assertEqual((released["revision"], released["theme"]), (2, first))
                self.assertCountEqual(released["sources"], ["Grupo de discussão", "Análise documental"])


if __name__ == "__main__":
    unittest.main(verbosity=2)
