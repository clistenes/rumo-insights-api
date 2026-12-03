"""Plano preventivo com biblioteca original, decisões e vínculos entre ciclos fictícios."""
import ast
import uuid
import unittest
from datetime import datetime, timedelta, timezone
from pathlib import Path

import coleta_demo
from coleta_demo import ADMIN, ALFA, BETA, RH


class Plano(unittest.TestCase):
    expect = coleta_demo.ColetaDemo.expect

    def cycle(self,name, sectors=None):
        body={"name":name,"purpose":"Plano fictício","eligible":10,"matrixSize":4,
              "deadline":(datetime.now(timezone.utc)+timedelta(days=3)).isoformat()}
        if sectors:
            body["sectors"]=sectors
            body["eligible"]=sum(s["eligible"] for s in sectors)
        return ALFA+"/"+self.expect(201,ALFA,ADMIN,"POST",body)["id"]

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


if __name__ == "__main__":
    unittest.main(verbosity=2)
