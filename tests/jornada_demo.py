"""Jornada por ciclo e projeção compartilhada com o Painel."""
import concurrent.futures
import unittest
from datetime import datetime, timedelta, timezone

import coleta_demo
from apuracao_demo import TECH
from coleta_demo import ADMIN, ALFA, BETA, RH, http


class Jornada(unittest.TestCase):
    expect = coleta_demo.ColetaDemo.expect

    def test_progresso_reabertura_e_isolamento(self):
        now = datetime.now(timezone.utc)
        body = {"name": "Jornada de aceite", "purpose": "Cenário fictício", "eligible": 10,
                "matrixSize": 4, "deadline": (now + timedelta(days=2)).isoformat()}
        cycle = self.expect(201, ALFA, ADMIN, "POST", body)["id"]
        path = f"{ALFA}/{cycle}/journey"
        test = self.expect(200, f"{ALFA}/{cycle}/test", ADMIN, "POST")["id"]
        self.expect(404, f"{ALFA}/{test}/journey/start", ADMIN, "POST")
        for auth in [RH, BETA, TECH]:
            self.expect(404, path, auth)
            self.expect(404, path + "/start", auth, "POST")
        initial = self.expect(200, path, ADMIN)
        self.assertIsNone(initial["startedAt"])
        self.assertEqual((len(initial["stages"]), initial["total"], initial["done"]), (8, 40, 0))
        self.expect(204, path + "/start", ADMIN, "POST")
        self.expect(204, path + "/start", ADMIN, "POST")
        first = initial["next"]["id"]
        update = {"activity": first, "revision": 0, "responsible": "Alfa", "due": "2026-12-12",
                  "started": "2026-12-01", "finished": "2026-12-02", "status": "completed", "note": "Ata fictícia"}
        save = path + "/activities"
        self.expect(400, save, ADMIN, "POST", {**update, "finished": "2026-11-30"})
        self.expect(404, save, ADMIN, "POST", {**update, "activity": "99.999"})
        self.expect(204, save, ADMIN, "POST", update)
        self.expect(204, save, ADMIN, "POST", update)
        def compare():
            view = self.expect(200, path, ADMIN)
            rows = self.expect(200, ALFA, ADMIN)
            dashboard = next(c["journey"] for c in rows if c["id"] == cycle)
            self.assertEqual(dashboard, {k: view[k] for k in ("next", "total", "done")})
            return view
        view = compare()
        self.assertEqual(view["done"], 1)
        self.assertNotEqual(view["next"]["id"], first)
        self.assertEqual(len(view["history"]), 1)
        reopen = {**update, "revision": 1, "status": "underway", "finished": "", "note": ""}
        self.expect(409, save, ADMIN, "POST", reopen)
        self.expect(204, save, ADMIN, "POST", {**reopen, "note": "Nova avaliação"})
        self.assertEqual(compare()["next"]["id"], first)
        self.expect(400, save, ADMIN, "POST", {**reopen, "revision": 2, "status": "inapplicable"})
        variants = [{**reopen, "revision": 2, "note": note} for note in ("Primeiro ajuste", "Outro ajuste")]
        with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
            codes = list(pool.map(lambda v: http(save, ADMIN, "POST", v)[0], variants))
        self.assertCountEqual(codes, [204,409])
        self.assertEqual(len(compare()["history"]), 3)
        events = self.expect(200, f"{ALFA}/{cycle}/history", ADMIN)
        self.assertEqual(sum(e["action"] == "journey.started" for e in events), 1)
        self.assertEqual(sum(e["action"] == "journey.reopened" for e in events), 1)


if __name__ == "__main__":
    unittest.main(verbosity=2)
