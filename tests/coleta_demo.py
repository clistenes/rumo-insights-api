"""Aceite C1 contra a API local com os dois seeds fictícios aplicados."""
import concurrent.futures
import json
import time
import unittest
import uuid
from datetime import datetime, timedelta, timezone
from urllib.error import HTTPError
from urllib.request import Request, urlopen

API = "http://127.0.0.1:8080/v1"
ALFA = "/organizations/10000000-0000-4000-8000-000000000002/cycles"
ADMIN = "Bearer rumo-demo-alfa"
BETA = "Bearer rumo-demo-beta"
RH = "Bearer rumo-demo-rh-alfa"
MONITOR = {"accountId": "30000000-0000-4000-8000-000000000005"}


def http(path, auth, method="GET", body=None):
    raw = None if body is None else json.dumps(body).encode()
    req = Request(API + path, method=method, data=raw,
                  headers={"Authorization": auth, "Content-Type": "application/json"})
    try:
        with urlopen(req, timeout=10) as response:
            data = response.read()
            return response.status, json.loads(data) if data else None
    except HTTPError as error:
        with error:
            return error.code, error.read().decode().strip()


class ColetaDemo(unittest.TestCase):
    def expect(self, status, *args):
        actual, data = http(*args)
        self.assertEqual(actual, status, data if actual != status else "")
        return data

    def test_ciclo_e_retentativa(self):
        now = datetime.now(timezone.utc)
        body = {"name": "Conferência C1 · " + now.strftime("%Hh%M UTC"),
                "purpose": "Aceite com dados fictícios", "eligible": 10, "matrixSize": 4,
                "deadline": (now + timedelta(days=1)).isoformat()}
        self.expect(404, ALFA, BETA, "POST", body)
        self.expect(404, ALFA, RH, "POST", body)
        cycle = self.expect(201, ALFA, ADMIN, "POST", body)["id"]
        path = f"{ALFA}/{cycle}"
        index = ALFA + "?view=index&cycle=" + cycle
        detail = ALFA + "?cycle=" + cycle
        self.expect(400, ALFA + "?cycle=invalido", ADMIN)
        self.expect(400, ALFA + "?view=invalida", ADMIN)
        self.expect(404, index, BETA)
        for url in (index, detail):
            self.assertEqual(self.expect(200, url, RH), [])
        row, = self.expect(200, index, ADMIN)
        self.assertEqual((row["id"], row["status"]), (cycle, "draft"))
        self.assertFalse({"plan", "journey", "draftSettings", "monitors", "completed"} & row.keys())
        full, = self.expect(200, detail, ADMIN)
        self.assertEqual(full["id"], cycle)
        self.assertIn("draftSettings", full)
        self.assertNotIn(cycle, [c["id"] for c in self.expect(200, ALFA, RH)])
        self.expect(404, path + "/open", BETA, "POST")
        self.expect(404, path + "/open", RH, "POST")
        test = self.expect(200, path + "/test", ADMIN, "POST")
        test_auth = "Survey " + test["token"]
        instrument = self.expect(200, "/survey", test_auth)["instrument"]
        self.assertEqual(len(instrument["itens"]), 40)
        self.assertEqual(len(instrument["abertas"]), 2)
        answers = {item["id"]: 0 for item in instrument["itens"]}
        answers["1B"] = 1
        submission = {"key": str(uuid.uuid4()), "answers": answers, "consent": True,
                      "open": {"AB1": "Sugestão fictícia"}, "origins": {"20": ["Colegas", "Subordinados"]}}
        self.expect(204, "/survey/submissions", test_auth, "POST", submission)
        new_test = self.expect(200, path + "/test", ADMIN, "POST")
        self.expect(404, "/survey", test_auth)
        test_rows = {c["id"]: c for c in self.expect(200, ALFA, ADMIN)}
        self.assertEqual(test_rows[test["id"]]["completed"], 1)
        self.assertEqual(test_rows[new_test["id"]]["completed"], 0)
        official = self.expect(200, path + "/open", ADMIN, "POST")
        auth = "Survey " + official["token"]
        self.expect(404, "/survey", "Survey " + new_test["token"])
        self.expect(409, path + "/open", ADMIN, "POST")

        self.assertNotIn(cycle, [c["id"] for c in self.expect(200, ALFA, RH)])
        self.expect(404, path + "/monitor", RH, "POST", MONITOR)
        self.expect(204, path + "/monitor", ADMIN, "POST", MONITOR)
        limited, = self.expect(200, index, RH)
        self.assertEqual(limited["sectors"], [])
        self.assertEqual(limited["id"], cycle)
        self.expect(409, path + "/monitor", ADMIN, "POST", MONITOR)

        def progress():
            rows = self.expect(200, ALFA, RH)
            self.assertTrue(all(c["mode"] == "official" for c in rows))
            return next(c for c in rows if c["id"] == cycle)

        self.assertEqual(progress()["completed"], 0)
        self.expect(400, "/survey/submissions", auth, "POST", {**submission, "answers": {}})
        self.expect(400, "/survey/submissions", auth, "POST", {**submission, "consent": False})
        self.expect(400, "/survey/submissions", auth, "POST", {**submission, "answers": {**answers, "1B": 5}})
        self.expect(400, "/survey/submissions", auth, "POST", {**submission, "origins": {"20": ["Colegas", "Colegas"]}})
        self.expect(400, "/survey/submissions", auth, "POST", {**submission, "origins": {"1B": ["Colegas"]}})
        no_report = {**answers, "20": len(instrument["escalas"]["exposicao"]) - 1}
        self.expect(400, "/survey/submissions", auth, "POST", {**submission, "answers": no_report})
        self.expect(400, "/survey/submissions", auth, "POST", {**submission, "scoringEligible": True})
        with concurrent.futures.ThreadPoolExecutor(max_workers=6) as pool:
            futures = [pool.submit(http, "/survey/submissions", auth, "POST", submission) for _ in range(6)]
            self.assertEqual([f.result()[0] for f in futures], [204] * 6)
        self.expect(204, "/survey/submissions", auth, "POST", {**submission, "origins": {"20": ["Subordinados", "Colegas"]}})
        self.expect(409, "/survey/submissions", auth, "POST", {**submission, "open": {}})
        self.assertEqual(progress()["completed"], 1)
        self.expect(200, path + "/suspend", ADMIN, "POST")
        self.expect(404, "/survey/submissions", auth, "POST", submission)
        self.expect(200, path + "/resume", ADMIN, "POST")
        rotated = self.expect(200, path + "/rotate-invite", ADMIN, "POST")
        self.expect(404, "/survey", auth)
        auth = "Survey " + rotated["token"]
        self.expect(200, path + "/extend", ADMIN, "POST", {"deadline": (now + timedelta(days=2)).isoformat()})
        self.expect(204, "/survey/submissions", auth, "POST", {**submission, "key": str(uuid.uuid4())})
        self.assertEqual(progress()["completed"], 2)
        self.expect(200, path + "/close", ADMIN, "POST")
        self.expect(404, "/survey", auth)
        self.expect(404, "/survey/submissions", auth, "POST", {**submission, "key": str(uuid.uuid4())})
        self.expect(409, path + "/resume", ADMIN, "POST")
        self.assertEqual(progress()["status"], "closed")
        events = self.expect(200, path + "/history", ADMIN)
        self.assertEqual(events[-1]["action"], "close")
        extension = next(e for e in events if e["action"] == "extend")
        self.assertLess(extension["details"]["previousDeadline"], extension["details"]["deadline"])
        self.expect(404, path + "/history", RH)
        self.expect(404, path + "/history", BETA)
        self.expect(204, path + "/monitor", ADMIN, "POST", {**MONITOR, "revoke": True})
        self.assertNotIn(cycle, [c["id"] for c in self.expect(200, ALFA, RH)])

    def test_setores_e_prazo(self):
        now = datetime.now(timezone.utc)
        sectors = self.expect(200, ALFA.replace("/cycles", "/sectors"), ADMIN)
        a, b = [s["id"] for s in sectors[:2]]
        foreign = "60000000-0000-4000-8000-000000000003"
        body = {"name": "Conferência setorial", "purpose": "Teste de abrangência e vencimento",
                "eligible": 11, "matrixSize": 5, "deadline": (now + timedelta(seconds=5)).isoformat()}
        self.expect(404, ALFA, ADMIN, "POST", {**body, "sectors": [{"id": foreign, "eligible": 11}]})
        self.expect(400, ALFA, ADMIN, "POST", {**body, "sectors": [{"id": a, "eligible": 5}]})
        body["sectors"] = [{"id": a, "eligible": 5}, {"id": b, "eligible": 6}]
        path = ALFA + "/" + self.expect(201, ALFA, ADMIN, "POST", body)["id"]
        auth = "Survey " + self.expect(200, path + "/open", ADMIN, "POST")["token"]
        self.expect(204, path + "/monitor", ADMIN, "POST", MONITOR)
        info = self.expect(200, "/survey", auth)
        self.assertEqual({s["id"] for s in info["sectors"]}, {a, b})
        self.assertTrue(all(set(s) == {"id", "name"} for s in info["sectors"]))
        answers = {q["id"]: len(info["instrument"]["escalas"][q["escala"]]) - 1 for q in info["instrument"]["itens"]}
        submission = {"key": str(uuid.uuid4()), "answers": answers, "consent": True}
        self.expect(400, "/survey/submissions", auth, "POST", submission)
        self.expect(400, "/survey/submissions", auth, "POST", {**submission, "sectorId": foreign})
        self.expect(404, path + "/sector-invite", ADMIN, "POST", {"sectorId": foreign})
        preset = "Survey " + self.expect(200, path + "/sector-invite", ADMIN, "POST", {"sectorId": a})["token"]
        self.assertEqual([s["id"] for s in self.expect(200, "/survey", preset)["sectors"]], [a])
        self.expect(400, "/survey/submissions", preset, "POST", {**submission, "sectorId": b})
        self.expect(204, "/survey/submissions", preset, "POST", {**submission, "sectorId": a})
        self.expect(409, "/survey/submissions", auth, "POST", {**submission, "sectorId": b})
        time.sleep(max(0, (datetime.fromisoformat(body["deadline"]) - datetime.now(timezone.utc)).total_seconds()) + 0.1)
        self.expect(404, "/survey", preset)
        self.expect(404, "/survey/submissions", auth, "POST", {**submission, "key": str(uuid.uuid4()), "sectorId": a})
        row = next(c for c in self.expect(200, ALFA, RH) if c["id"] == path.split("/")[-1])
        self.assertEqual((row["status"], row["completed"]), ("expired", 1))
        self.expect(200, path + "/extend", ADMIN, "POST", {"deadline": (now + timedelta(days=1)).isoformat()})
        self.expect(200, "/survey", auth)
        self.expect(200, path + "/close", ADMIN, "POST")

    def test_agendamento_e_configuracao_congelada(self):
        now = datetime.now(timezone.utc)
        body = {"name": "Conferência de agendamento", "purpose": "Conferir teste e abertura automática",
                "eligible": 8, "matrixSize": 4, "deadline": (now + timedelta(days=1)).isoformat(),
                "closingMessage": "Mensagem de teste", "additionalQuestions": ["Pergunta do ensaio?"]}
        cycle = self.expect(201, ALFA, ADMIN, "POST", body)["id"]
        path = f"{ALFA}/{cycle}"
        test = "Survey " + self.expect(200, path + "/test", ADMIN, "POST")["token"]
        change = {"revision": 1, "closingMessage": "Obrigada pela participação.",
                  "additionalQuestions": ["Comentário complementar fictício?"]}
        self.expect(204, path + "/configure", ADMIN, "POST", change)
        self.expect(409, path + "/configure", ADMIN, "POST", change)
        self.expect(404, path + "/configure", BETA, "POST", change)
        self.assertEqual(self.expect(200, "/survey", test)["closingMessage"], "Mensagem de teste")
        cancelled = self.expect(200, path + "/schedule", ADMIN, "POST", {"start": (now + timedelta(hours=1)).isoformat()})
        self.expect(404, "/survey", "Survey " + cancelled["token"])
        self.expect(200, path + "/cancel-schedule", ADMIN, "POST")
        start = datetime.now(timezone.utc) + timedelta(seconds=3)
        scheduled = self.expect(200, path + "/schedule", ADMIN, "POST", {"start": start.isoformat()})
        auth = "Survey " + scheduled["token"]
        self.expect(404, "/survey", auth)
        self.expect(409, path + "/configure", ADMIN, "POST", {**change, "revision": 2})
        for _ in range(50):
            if http("/survey", auth)[0] == 200:
                break
            time.sleep(0.2)
        survey = self.expect(200, "/survey", auth)
        self.assertEqual(survey["closingMessage"], change["closingMessage"])
        question = survey["instrument"]["adicionais"][0]
        self.assertEqual(question["texto"], change["additionalQuestions"][0])
        self.expect(404, "/survey", test)
        self.expect(404, "/survey", "Survey " + cancelled["token"])
        answers = {item["id"]: 1 for item in survey["instrument"]["itens"]}
        submission = {"key": str(uuid.uuid4()), "answers": answers, "consent": True, "open": {question["id"]: "Resposta fictícia"}}
        self.expect(204, "/survey/submissions", auth, "POST", submission)
        self.expect(200, path + "/revoke-invites", ADMIN, "POST")
        self.expect(404, "/survey", auth)
        self.expect(404, "/survey/submissions", auth, "POST", submission)
        self.expect(200, path + "/close", ADMIN, "POST")


if __name__ == "__main__":
    unittest.main(verbosity=2)
