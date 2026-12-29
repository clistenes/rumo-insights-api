"""Jornada por ciclo e projeção compartilhada com o Painel."""
import base64
import uuid
import subprocess
import concurrent.futures
import unittest
from datetime import datetime, timedelta, timezone

import coleta_demo
from apuracao_demo import TECH, download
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
        panel = ALFA.removesuffix('/cycles') + '/dashboard'
        for actor in (BETA,RH,TECH):
            self.expect(404,panel,actor)
            self.expect(404,panel+'/'+cycle,actor)
        official = [row['id'] for row in self.expect(200,panel,ADMIN)]
        self.assertIn(cycle,official)
        self.assertNotIn(test,official)
        self.expect(404,panel+'/'+test,ADMIN)
        before=self.expect(200,panel+'/'+cycle,ADMIN)
        self.assertEqual(before["collection"]["completed"], 0)
        self.assertEqual(before["collection"]["eligible"], 10)
        instrument = before["instrument"]
        self.assertEqual((instrument["items"], len(instrument["scales"]), instrument["matrix"]), (40, 7, 4))
        self.assertEqual(set(instrument), {"name", "version", "items", "matrix", "method", "scales"})
        self.assertIsNone(before['journey'])
        self.assertFalse(before['matrixReleased'])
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
            home=self.expect(200,panel+'/'+cycle,ADMIN)
            self.assertEqual({k:home['journey'][k] for k in dashboard},dashboard)
            self.assertFalse(home['journey']['assignedToMe'])
            self.assertEqual(home['plan']['executions'],0)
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

    def test_tres_modos_e_retirada_da_designacao(self):
        carlos, joana = "Bearer rumo-demo-carlos", "Bearer rumo-demo-joana"
        name = "Jornada compartilhada fictícia"
        body = {"name": name, "purpose": "Aceite de permissões", "eligible": 10,
                "matrixSize": 4, "deadline": (datetime.now(timezone.utc) + timedelta(days=2)).isoformat()}
        cycle = self.expect(201, ALFA, ADMIN, "POST", body)["id"]
        path = f"{ALFA}/{cycle}/journey"
        self.expect(404, path, carlos)
        self.expect(204, path + "/start", ADMIN, "POST")
        self.assertEqual(self.expect(200, path, carlos)["editMode"], "admin")
        self.assertIn(cycle, [c["id"] for c in self.expect(200, ALFA.replace("/cycles","/journeys"), joana)])
        self.expect(404, f"{ALFA}/{cycle}/preliminary", carlos)
        members = self.expect(200, ALFA.replace("/cycles","/journey-members"), ADMIN)
        cid = next(m["id"] for m in members if m["name"].startswith("Carlos"))
        write = {"activity":"1.1","revision":0,"status":"underway","note":"Nota fictícia"}
        access = {"activity":"1.1","revision":0,"mode":"assigned","accounts":[cid]}
        self.expect(404, path + "/activities", carlos,"POST",write)
        self.expect(404, path + "/access", carlos,"POST",access)
        self.expect(204, path + "/access", ADMIN,"POST",access)
        self.expect(409, path + "/access", ADMIN,"POST",access)
        self.expect(404, path + "/activities", joana,"POST",write)
        self.expect(204, path + "/activities", carlos,"POST",write)
        self.expect(404, path + "/activities", carlos,"POST",{**write,"activity":"1.2"})
        self.expect(204, path + "/access", ADMIN,"POST",{**access,"revision":1,"accounts":[]})
        self.expect(404, path + "/activities", carlos,"POST",{**write,"revision":1})
        self.expect(204, path + "/access", ADMIN,"POST",{**access,"revision":2,"mode":"all","accounts":[]})
        self.expect(204, path + "/activities", joana,"POST",{**write,"revision":1,"note":"Registrado por Joana"})
        view = self.expect(200, path, carlos)
        self.assertTrue(view["history"][0]["author"].startswith("Joana"))
        self.expect(404, path, BETA)
        self.expect(404, path, RH)

    def test_evidencia_original_e_revogacao(self):
        body = {"name":"Evidências fictícias", "purpose":"Aceite", "eligible":5, "matrixSize":4,
                "deadline":(datetime.now(timezone.utc)+timedelta(days=1)).isoformat()}
        cycle=self.expect(201,ALFA,ADMIN,"POST",body)["id"]
        path=f"{ALFA}/{cycle}/journey"
        file_id=str(uuid.uuid4())
        content=b"Ata coletiva de exemplo."
        attach={"id":file_id,"activity":"1.1","file":{"name":"ata.txt","data":base64.b64encode(content).decode()}}
        evidence=path+"/evidence"
        self.expect(204,evidence,ADMIN,"POST",attach)
        self.expect(204,evidence,ADMIN,"POST",attach)
        self.expect(409,evidence,ADMIN,"POST",{**attach,"file":{**attach["file"],"name":"outra.txt"}})
        self.expect(204,evidence,ADMIN,"POST",{"id":file_id,"activity":"1.2"})
        files=self.expect(200,evidence,ADMIN)
        self.assertEqual(len(files),1)
        self.assertEqual(files[0]["activities"],["1.1","1.2"])
        self.assertEqual(download(evidence+"/"+file_id,ADMIN),(200,content))
        self.assertEqual(self.expect(200,path,ADMIN)["done"],0)
        carlos="Bearer rumo-demo-carlos"
        self.assertEqual(self.expect(200,evidence,carlos),[])
        self.assertEqual(download(evidence+"/"+file_id,carlos)[0],404)
        members=self.expect(200,ALFA.replace("/cycles","/journey-members"),ADMIN)
        cid=next(m["id"] for m in members if m["name"].startswith("Carlos"))
        assign={"mode":"assigned","revision":0,"activity":"1.2","accounts":[cid]}
        self.expect(204,path+"/access",ADMIN,"POST",assign)
        self.assertEqual(self.expect(200,evidence,carlos)[0]["activities"],["1.2"])
        self.assertEqual(download(evidence+"/"+file_id,carlos),(200,content))
        self.expect(404,evidence,carlos,"POST",{"activity":"1.3","id":file_id})
        self.expect(204,path+"/access",ADMIN,"POST",{**assign,"revision":1,"accounts":[]})
        self.assertEqual(download(evidence+"/"+file_id,carlos)[0],404)
        self.assertEqual(download(evidence+"/"+file_id,BETA)[0],404)

    def test_resumo_pdf_ciclo_e_original(self):
        body={"name":"Jornada do comitê São Luís","purpose":"Aceite com nomes fictícios","eligible":5,"matrixSize":4,
              "deadline":(datetime.now(timezone.utc)+timedelta(days=1)).isoformat()}
        root=ALFA+"/"+self.expect(201,ALFA,ADMIN,"POST",body)["id"]+"/journey"
        path=root+"/summary"
        ident={"id":str(uuid.uuid4())}
        self.expect(409,path,ADMIN,"POST",ident)
        self.expect(204,root+"/start",ADMIN,"POST")
        self.expect(204,root+"/coordinator",ADMIN,"POST",{"coordinator":"Coordenação Alfa","revision":0})
        update={"activity":"1.1","revision":0,"responsible":"Secretaria Alfa","due":"2026-12-08","started":"2026-12-01",
                "finished":"2026-12-03","status":"completed","note":"Nota restrita de teste"}
        self.expect(204,root+"/activities",ADMIN,"POST",update)
        doc=self.expect(200,path,ADMIN,"POST",ident)
        self.assertEqual(doc["coordinator"],"Coordenação Alfa")
        self.assertEqual((doc["done"],doc["total"]),(1,40))
        self.assertNotIn("Nota restrita",str(doc))
        self.assertEqual(doc,self.expect(200,path,ADMIN))
        file=path+"/"+ident["id"]+"/pdf"
        status,pdf=download(file,ADMIN)
        self.assertEqual(status,200)
        self.assertTrue(pdf.startswith(b"%PDF-"))
        text=subprocess.run(["pdftotext","-","-"],input=pdf,capture_output=True,check=True).stdout.decode()
        for word in ("São Luís","Coordenação Alfa","Secretaria Alfa","Realizada","03/12/2026","08/12/2026"):
            self.assertIn(word,text)
        self.assertNotIn("Nota restrita",text)
        self.assertGreater(text.count("\f"),1)
        self.expect(204,root+"/coordinator",ADMIN,"POST",{"coordinator":"Outra coordenação","revision":1})
        self.assertEqual(self.expect(200,path,ADMIN,"POST",ident),doc)
        self.assertEqual(download(file,ADMIN)[1],pdf)
        fresh=self.expect(200,path,ADMIN,"POST",{"id":str(uuid.uuid4())})
        self.assertEqual(fresh["coordinator"],"Outra coordenação")
        for profile in (BETA,RH,TECH,"Bearer rumo-demo-carlos"):
            self.assertEqual(download(file,profile)[0],404)

    def test_roteiro_complementar_preferencia_e_visitas(self):
        body={"name":"Atividade complementar","purpose":"Teste fictício","eligible":5,"matrixSize":4,
              "deadline":(datetime.now(timezone.utc)+timedelta(days=1)).isoformat()}
        root=ALFA+"/"+self.expect(201,ALFA,ADMIN,"POST",body)["id"]+"/journey"
        self.expect(204,root+"/start",ADMIN,"POST")
        first=self.expect(200,root,ADMIN)
        stage=first["stages"][0]
        task={"activity":str(uuid.uuid4()),"name":"Oficina do turno","guide":"Reunir sugestões coletivas",
              "evidence":"Ata da oficina","stage":stage["name"],"action":"save","revision":0}
        path=root+"/structure"
        self.expect(204,path,ADMIN,"POST",task)
        self.expect(409,path,ADMIN,"POST",task)
        changed=self.expect(200,root,ADMIN)
        self.assertEqual(changed["total"],41)
        self.assertEqual(changed["stages"][0]["activities"][-1]["id"],task["activity"])
        move={"activity":stage["activities"][1]["id"],"stage":stage["name"],"action":"up","revision":1}
        self.expect(204,path,ADMIN,"POST",move)
        self.assertEqual(self.expect(200,root,ADMIN)["next"]["id"],move["activity"])
        self.expect(204,root+"/preference",ADMIN,"POST",{"receive":True})
        self.assertTrue(self.expect(200,root,ADMIN)["receiveUpdates"])
        carlos="Bearer rumo-demo-carlos"
        self.assertFalse(self.expect(200,root,carlos)["receiveUpdates"])
        self.expect(404,path,carlos,"POST",{**move,"revision":2})
        visit={"id":str(uuid.uuid4())}
        updates=self.expect(200,root+"/visit",ADMIN,"POST",visit)
        self.assertEqual(len(updates),3)
        self.assertEqual(self.expect(200,root+"/visit",ADMIN,"POST",visit),updates)
        self.assertEqual(self.expect(200,root+"/visit",ADMIN,"POST",{"id":str(uuid.uuid4())}),[])
        self.assertTrue(self.expect(200,root+"/visit",carlos,"POST",{"id":str(uuid.uuid4())}))


if __name__ == "__main__":
    unittest.main(verbosity=2)
