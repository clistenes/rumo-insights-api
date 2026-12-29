"""Plano preventivo com biblioteca original, decisões e vínculos entre ciclos fictícios."""
import ast
import base64
import apuracao_demo
from apuracao_demo import download
import uuid
import unittest
from datetime import datetime, timedelta, timezone
from pathlib import Path

import coleta_demo
from coleta_demo import ADMIN, ALFA, BETA, RH


class Plano(unittest.TestCase):
    expect = coleta_demo.ColetaDemo.expect

    def cycle(self,name,sectors=None,*,collection=ALFA,owner=ADMIN):
        body={"name":name,"purpose":"Plano fictício","eligible":10,"matrixSize":4,
              "deadline":(datetime.now(timezone.utc)+timedelta(days=3)).isoformat()}
        if sectors:
            body["sectors"]=sectors
            body["eligible"]=sum(s["eligible"] for s in sectors)
        return collection+"/"+self.expect(201,collection,owner,"POST",body)["id"]

    def test_biblioteca_decisoes_e_reavaliacao(self):
        first=self.cycle("Plano de prevenção")
        second=self.cycle("Reavaliação preventiva")
        path=first+"/prevention"
        view=self.expect(200,path,ADMIN)
        reference=next((Path(__file__).resolve().parents[1]/"docs").rglob("dist/index.html"))
        expected=ast.literal_eval(reference.read_text().split("const LIB=",1)[1].split("};",1)[0]+"}")
        self.assertEqual(104,len(view["library"]))
        self.assertEqual([ [r[k] for k in ("hazard","title","kind","responsible","implementation","indicator")] for r in view["library"]],
                         [[hazard,*row] for hazard,group in expected.items() for row in group])
        rec=view["library"][0]
        prelim=str(uuid.uuid4())
        self.expect(204,first+"/preliminary",ADMIN,"POST",{"id":prelim,"location":"Local de teste","observation":"Situação coletiva",
                                                        "source":"Observação técnica","response":"Providência local"})
        mid=str(uuid.uuid4())
        decide=path+"/decisions"
        decision={"id":mid,"preliminary":prelim,"recommendation":rec["id"],"decision":"accept","revision":0}
        for auth in (BETA,RH,"Bearer rumo-demo-carlos"):
            self.expect(404,decide,auth,"POST",decision)
        self.expect(204,decide,ADMIN,"POST",decision)
        self.expect(204,decide,ADMIN,"POST",decision)
        change={**decision,"revision":1,"decision":"adapt","title":"Distribuir a demanda"}
        self.expect(400,decide,ADMIN,"POST",change)
        self.expect(204,decide,ADMIN,"POST",{**change,"justification":"Ajuste para o trabalho observado."})
        self.expect(409,decide,ADMIN,"POST",{**change,"justification":"Outra decisão."})
        entry,=self.expect(200,path,ADMIN)["measures"]
        self.assertEqual(entry["recommendation"],rec)
        self.assertEqual(entry["location"],"Local de teste")
        self.assertEqual(len(entry["history"]),2)
        self.expect(204,second+"/prevention/link",ADMIN,"POST",{"id":mid})
        self.expect(204,second+"/prevention/link",ADMIN,"POST",{"id":mid})
        linked,=self.expect(200,second+"/prevention",ADMIN)["measures"]
        self.assertEqual((linked["id"],linked["originCycle"]), (mid,first.split("/")[-1]))
        for revision,choice in enumerate(("replace","defer","decline"),2):
            self.expect(204,decide,ADMIN,"POST",{**change,"revision":revision,"decision":choice,"justification":"Decisão documentada."})
        third=self.cycle("Sem duplicação")
        self.expect(409,third+"/prevention/link",ADMIN,"POST",{"id":mid})
        custom={"id":str(uuid.uuid4()),"decision":"create","title":"Proposta própria","revision":0}
        self.expect(204,decide,ADMIN,"POST",custom)
        own=next(m for m in self.expect(200,path,ADMIN)["measures"] if m["id"]==custom["id"])
        self.assertIsNone(own["recommendation"])

    def test_dez_execucoes_sete_setores_e_permissoes(self):
        carlos,joana="Bearer rumo-demo-carlos","Bearer rumo-demo-joana"
        sectors=self.expect(200,ALFA.replace("/cycles","/sectors"),ADMIN)[:7]
        self.assertEqual(len(sectors),7)
        root=self.cycle("Plano J1 · dez execuções", [{"id":s["id"],"eligible":5} for s in sectors])
        path=root+"/plan"
        self.expect(404,path,carlos)
        view=self.expect(200,path,ADMIN)
        cid=next(p["id"] for p in view["candidates"] if p["name"].startswith("Carlos"))
        jid=next(p["id"] for p in view["candidates"] if p["name"].startswith("Joana"))
        mid=str(uuid.uuid4())
        self.expect(204,root+"/prevention/decisions",ADMIN,"POST",
                    {"id":mid,"decision":"create","revision":0,"title":"Medida para sete setores"})
        write=path+"/executions"
        payloads=[]
        for i in range(10):
            body={"id":str(uuid.uuid4()),"measure":mid,"sector":sectors[i%7]["id"],"revision":0,
                  "status":"planned","due":"2020-01-01","accounts":[jid]}
            self.expect(204,write,ADMIN,"POST",body)
            payloads.append(body)
        self.expect(204,write,ADMIN,"POST",payloads[-1])
        view=self.expect(200,path,ADMIN)
        self.assertEqual(view["summary"],{"measures":1,"executions":10,"completed":0,"overdue":10,"pendingProof":0})
        self.assertEqual(len({r["sector"] for r in view["rows"]}),7)
        dashboard=next(c for c in self.expect(200,ALFA,ADMIN) if c["id"]==root.split("/")[-1])
        self.assertEqual(dashboard["plan"],view["summary"])
        status,raw=download(path+"/export",ADMIN)
        self.assertEqual(status,200)
        self.assertIn("1 medidas · 10 execuções",raw.decode())
        self.assertEqual(raw.decode().count("<h2>Medida para sete setores</h2>"),1)
        settings={"mode":"restricted","revision":0,"members":[{"id":cid,"admin":False}]}
        self.expect(204,path+"/access",ADMIN,"POST",settings)
        row={**payloads[0],"revision":1,"due":"2028-01-02"}
        self.expect(404,write,carlos,"POST",row)
        self.expect(409,write,joana,"POST",row)
        row["reason"]="Ajuste de cronograma solicitado pela equipe"
        self.expect(204,write,joana,"POST",row)
        self.expect(404,write,joana,"POST",{**row,"revision":2,"accounts":[cid]})
        self.expect(204,write,ADMIN,"POST",{**row,"revision":2,"accounts":[cid,jid]})
        row.update(revision=3,accounts=[cid,jid],status="underway",started="2026-12-01")
        self.expect(204,write,carlos,"POST",row)
        self.expect(204,write,ADMIN,"POST",{**row,"revision":4,"accounts":[jid]})
        self.expect(404,write,carlos,"POST",{**row,"revision":5,"accounts":[jid]})
        self.expect(204,path+"/access",ADMIN,"POST",{**settings,"revision":1,"mode":"general"})
        row.update(revision=5,accounts=[jid],status="completed",finished="2026-12-03")
        evidence=b"Execucao coletiva ficticia"
        row["proof"]={"name":"registro.txt","data":base64.b64encode(evidence).decode()}
        self.expect(409,write,carlos,"POST",row)
        self.expect(204,write,carlos,"POST",{**row,"confirmOther":True})
        file=write+"/"+mid+"/"+row["id"]+"/evidence"
        self.assertEqual(download(file,joana),(200,evidence))
        self.assertEqual(download(file,BETA)[0],404)
        changed=self.expect(200,path,ADMIN)
        current=next(e for e in changed["rows"] if e["id"]==row["id"])
        self.assertEqual(current["accounts"],[jid])
        self.assertTrue(current["author"].startswith("Carlos"))
        self.assertEqual(changed["summary"]["completed"],1)
        self.expect(204,path+"/access",ADMIN,"POST",{**settings,"revision":2,"members":[{"id":cid,"admin":True}]})
        self.assertTrue(self.expect(200,path,carlos)["admin"])
        self.expect(204,root+"/prevention/decisions",carlos,"POST",{"id":mid,"decision":"create","revision":1,"title":"Medida ajustada por Carlos"})
        self.expect(204,path+"/access",carlos,"POST",{**settings,"revision":3,"members":[]})
        self.expect(404,path,carlos)
        self.assertEqual(download(file,carlos)[0],404)
        other=self.cycle("Reavaliação J1")
        self.expect(204,other+"/prevention/link",ADMIN,"POST",{"id":mid})
        self.assertEqual(self.expect(200,other+"/plan",ADMIN)["summary"]["executions"],9)
        self.assertEqual(self.expect(200,path,ADMIN)["summary"]["executions"],10)

    def test_encaminhamento_obrigatorio_nas_contagens(self):
        fixture = apuracao_demo.Apuracao()
        fixture.cycle("Encaminhamento no Plano")
        for _ in range(4):
            fixture.submit()
        fixture.submit({"20": 0})
        action, = fixture.close()["actions"]
        path = fixture.path + "/plan"
        view = self.expect(200,path,ADMIN)
        self.assertEqual(view["mandatory"][0]["id"],action["id"])
        self.assertEqual((view["summary"]["measures"],view["summary"]["executions"],view["summary"]["pendingProof"]),(1,1,1))
        self.expect(204,fixture.assessment + "/actions/" + action["id"],ADMIN,"POST",{
            "revision":1,"responsible":"Gestão","measure":"Acolhimento externo","complete":True,
            "evidence":{"name":"evidencia.txt","data":base64.b64encode(b"Evidencia ficticia").decode()}})
        after=self.expect(200,path,ADMIN)["summary"]
        self.assertEqual((after["completed"],after["pendingProof"]),(1,0))
        self.assertIn("Encaminhamento obrigatório",download(path + "/export",ADMIN)[1].decode())


if __name__ == "__main__":
    unittest.main(verbosity=2)
