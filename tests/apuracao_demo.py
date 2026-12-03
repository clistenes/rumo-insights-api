"""Aceite local das regras R1–R4 e do fluxo de revisão, com dados fictícios."""
import base64
import unittest
import uuid
from datetime import datetime, timedelta, timezone
from urllib.error import HTTPError
from urllib.request import Request, urlopen

from coleta_demo import ADMIN, ALFA, API, BETA, RH, http

TECH = "Bearer rumo-demo-review-alfa"
ALERT = "Empresa toda · relato sob apuração"
PROTECTED = "Detalhamento da origem protegido por confidencialidade"


def download(path, auth):
    try:
        with urlopen(Request(API + path, headers={"Authorization": auth}), timeout=10) as res:
            return res.status, res.read()
    except HTTPError as err:
        with err:
            return err.code, err.read()


class Apuracao(unittest.TestCase):
    def expect(self, status, *args):
        code, value = http(*args)
        self.assertEqual(code, status, value if code != status else "")
        return value

    def cycle(self, title, sectors=()):
        body = {"name": "Aceite de apuração · " + title, "eligible": 20, "matrixSize": 5,
                "purpose": "Verificação com dados fictícios", "deadline": (datetime.now(timezone.utc) + timedelta(days=2)).isoformat()}
        if sectors:
            body["sectors"] = [{"id": s, "eligible": 10} for s in sectors]
        cycle = self.expect(201, ALFA, ADMIN, "POST", body)["id"]
        self.path = f"{ALFA}/{cycle}"
        self.assessment = self.path + "/assessment"
        token = self.expect(200, self.path + "/open", ADMIN, "POST")["token"]
        self.token = "Survey " + token
        self.instrument = self.expect(200, "/survey", self.token)["instrument"]
        self.normal = {q["id"]: 0 for q in self.instrument["itens"]}
        self.normal.update({str(i): 4 for i in range(20, 24)})

    def submit(self, overrides=None, sector=None, origins=None, excluded=False):
        answers = {k: 1 for k in self.normal} if excluded else {**self.normal, **(overrides or {})}
        self.expect(204, "/survey/submissions", self.token, "POST",
                    {"key": str(uuid.uuid4()), "answers": answers, "sectorId": sector, "origins": origins, "consent": True})

    def close(self):
        self.expect(200, self.path + "/close", ADMIN, "POST")
        return self.expect(200, self.assessment, TECH)

    def test_r1_limites_e_exclusao(self):
        for n in (0, 4, 5):
            with self.subTest(valid=n):
                self.cycle(f"{n} válidas e um excluído")
                self.expect(404, self.assessment, ADMIN)
                for _ in range(n):
                    self.submit()
                self.submit(excluded=True)
                view = self.close()
                if n < 5:
                    self.assertEqual(view, {"notice": ALERT})
                    self.assertEqual(self.expect(200, self.assessment, ADMIN), view)
                    continue
                self.assertEqual(view["notice"], ALERT)
                self.assertEqual({a["type"] for a in view["actions"]}, {"D20","D21","D22","D23"})
                self.assertTrue(all(a["scope"] == "Empresa toda" and a["priority"] == 1 for a in view["actions"]))
                scope = view["scopes"][0]
                self.assertEqual(scope["base"], 5)
                self.assertEqual(view["participation"], {"completed": 6, "excluded": 1, "valid": 5, "eligible": 20})
                dims = {r["id"]: r for r in scope["indicators"]}
                self.assertEqual((dims["D01"]["meanSum"],dims["D01"]["mean"]), (4,50))
                self.assertNotIn("V11", dims)
                self.assertEqual(len(dims), 33)
                hazards = [h for h in scope["risks"] if h.get("underReview")]
                self.assertEqual(len(hazards), 4)
                self.assertTrue(all(h["probability"] == 0 and h["prevalence"] == 0 for h in hazards))
                for typ in ("D20","D21","D22","D23"):
                    self.assertEqual(dims[typ]["unfavorablePercent"], 0)

    def test_r2_setor_e_complemento(self):
        a,b = [s["id"] for s in self.expect(200, ALFA.replace("/cycles", "/sectors"), ADMIN)[:2]]
        for n,visible in [(4,False),(5,True)]:
            self.cycle(f"complemento de {n}", (a,b))
            for i in range(5):
                self.submit({"20": 0} if i == 0 else {}, a)
            for i in range(n):
                self.submit({"21": 0} if i == 0 else {}, b)
            result = self.close()
            self.assertEqual(len(result["scopes"]), 3 if visible else 1)
            self.assertEqual({(x["type"], x.get("sector")) for x in result["actions"]},
                             {("D20", a if visible else None), ("D21", b if visible else None)})

    def test_r3_r4_origens_liberacoes_revisao_e_evidencia(self):
        for count in (3, 5):
            self.cycle(f"origens 5 e {count}")
            for i in range(5):
                origins = ["Colegas","Subordinados"] if i<count else ["Colegas"]
                self.submit({"20": 0}, origins={"20": origins})
            view = self.close()
            for profile in (BETA,RH,"Bearer rumo-demo-parceira","Bearer rumo-demo-admin"):
                self.expect(404,self.assessment,profile)
            first = view["actions"][0]
            self.assertEqual(first["type"], "D20")
            self.assertEqual(len(view["actions"]), 1)
            self.assertEqual(self.expect(200,self.assessment,TECH)["actions"],view["actions"])
            client = self.expect(200,self.assessment,ADMIN)
            self.assertNotIn("scopes", client)
            self.assertNotIn("origins", client["actions"][0])
            release = {"kind":"survey_results","release":True}
            self.expect(404,self.assessment+"/release",ADMIN,"POST",release)
            self.expect(204,self.assessment+"/release",TECH,"POST",release)
            client = self.expect(200,self.assessment,ADMIN)
            self.assertFalse(client["scopes"][0].get("risks"))
            for obj in (client["actions"][0], client["scopes"][0]["reports"][0]):
                if count==3:
                    self.assertEqual(obj["protection"],PROTECTED)
                    self.assertNotIn("origins",obj)
                else:
                    self.assertEqual(obj["origins"],{"Colegas":5,"Subordinados":5})
            for fmt in ("executivo","tecnico"):
                url=self.assessment+"/export/"+fmt
                status,raw=download(url,ADMIN)
                self.assertEqual(status,200)
                document=raw.decode()
                self.assertIn("Pendente",document)
                if count==3:
                    self.assertIn(PROTECTED,document)
                    self.assertNotIn("Colegas",document)
                    self.assertNotIn("Subordinados",document)
                else:
                    self.assertIn("Colegas: 5",document)
                    self.assertIn("Subordinados: 5",document)
                self.assertEqual(download(url,RH)[0],404)
            if count==3:
                continue
            matrix={"kind":"risk_matrix","release":True}
            self.expect(204,self.assessment+"/release",TECH,"POST",matrix)
            risk=next(h for h in view["scopes"][0]["risks"] if h["name"]=="Assédio sexual")
            self.assertEqual(risk["level"],"Crítico")
            review={"sector":"","hazard":risk["name"],"revision":0,"level":"Alto","source":"Entrevista",
                    "justification":"Revisão fictícia","evidence":"Registro fictício 01"}
            self.expect(409,self.assessment+"/reviews",TECH,"POST",review)
            review.update(hazard="Trabalho emocionalmente exigente",level="Alto")
            self.expect(409,self.assessment+"/reviews",TECH,"POST",{**review,"source":"Análise documental"})
            self.expect(409,self.assessment+"/reviews",TECH,"POST",{**review,"level":"Moderado"})
            self.expect(204,self.assessment+"/reviews",TECH,"POST",review)
            self.expect(409,self.assessment+"/reviews",TECH,"POST",review)
            client=self.expect(200,self.assessment,ADMIN)
            self.assertEqual(client["release"],{"risk_matrix":False,"survey_results":True})
            self.assertNotIn("reviews",client)
            self.expect(204,self.assessment+"/release",TECH,"POST",matrix)
            client=self.expect(200,self.assessment,ADMIN)
            self.assertEqual(client["reviews"][0]["level"],"Alto")
            original=next(h for h in client["scopes"][0]["risks"] if h["name"]==review["hazard"])
            self.assertEqual(original["level"],"Crítico")
            path=self.assessment+"/actions/"+first["id"]
            measure={"revision":1,"responsible":"Responsável fictício","measure":view["alternatives"][0]}
            self.expect(400,path,ADMIN,"POST",{**measure,"complete":True})
            self.expect(400,path,ADMIN,"POST",{**measure,"priority":2})
            self.expect(404,path,TECH,"POST",measure)
            self.expect(204,path,ADMIN,"POST",measure)
            self.expect(409,path,ADMIN,"POST",measure)
            proof=b"Registro ficticio de execucao"
            measure.update(revision=2,complete=True,evidence={"name":"registro.txt","data":base64.b64encode(proof).decode()})
            self.expect(204,path,ADMIN,"POST",measure)
            self.assertEqual(download(path+"/evidence",ADMIN),(200,proof))
            self.assertEqual(download(path+"/evidence",BETA)[0],404)
            self.expect(204,self.assessment+"/reprocess",TECH,"POST")
            self.expect(404,self.assessment+"/reprocess",ADMIN,"POST")
            self.expect(200,self.path+"/close",ADMIN,"POST")
            actions=self.expect(200,self.assessment,ADMIN)["actions"]
            self.assertEqual(len(actions),1)
            self.assertEqual(actions[0]["id"], first["id"])
            self.assertTrue(actions[0]["completed"])
            self.expect(409,path,ADMIN,"POST",measure)

    def test_quatro_tipos_independentes(self):
        for item in ("20", "21", "22", "23"):
            with self.subTest(item=item):
                self.cycle("Somente D" + item)
                for _ in range(4):
                    self.submit()
                self.submit({item: 1})
                result = self.close()
                self.assertEqual([a["type"] for a in result["actions"]], ["D" + item])
                under_review = [h for h in result["scopes"][0]["risks"] if h.get("underReview")]
                self.assertEqual(len(under_review), 1)
                self.assertEqual(under_review[0]["prevalence"], 20)

    def test_sem_relato(self):
        self.cycle("sem relato")
        for _ in range(5):
            self.submit()
        result = self.close()
        self.assertNotIn("notice",result)
        self.assertNotIn("actions",result)


if __name__ == "__main__":
    unittest.main(verbosity=2)
