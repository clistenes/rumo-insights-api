"""Comparação autorizada de recortes comuns em ciclos fictícios."""
import unittest
from datetime import datetime, timedelta, timezone
import apuracao_demo
from apuracao_demo import TECH
from coleta_demo import ADMIN, ALFA, BETA, RH

class Comparativos(unittest.TestCase):
    expect=apuracao_demo.Apuracao.expect

    def cycle(self, label, sectors=(), split=None):
        f=apuracao_demo.Apuracao()
        f.cycle(label,sectors)
        groups=sectors or [None]
        for index,sector in enumerate(groups):
            for n in range(split[index] if split else 5):
                f.submit({"1B":4} if label=="Referência" else {"1B":0},sector)
        view=f.close()
        for kind in ("survey_results","risk_matrix"):
            self.expect(204,f.assessment+"/release",TECH,"POST",{"release":True,"kind":kind})
        return f,view

    def test_contexto_diferencas_e_protecao(self):
        endpoint=ALFA.replace("/cycles","/comparisons")
        sectors=[s["id"] for s in self.expect(200,ALFA.replace("/cycles","/sectors"),ADMIN)[:2]]
        a,av=self.cycle("Referência",sectors)
        b,bv=self.cycle("Reavaliação",sectors,[6,4])
        p=endpoint+"/"+a.path.split("/")[-1]+"/"+b.path.split("/")[-1]
        self.assertEqual(self.expect(200,p,ADMIN)["metrics"],[])
        for auth in (RH,BETA): self.expect(404,p,auth)
        context={"revision":0,"compatible":True,"rationale":"População e condições de trabalho coletivas conferidas."}
        self.expect(404,p,ADMIN,"POST",context)
        self.expect(204,p,TECH,"POST",context)
        self.expect(409,p,TECH,"POST",context)
        view=self.expect(200,p,ADMIN)
        self.assertEqual(view["reasons"],[])
        self.assertEqual({m["scope"] for m in view["metrics"]},{""})
        metric=next(m for m in view["metrics"] if m["id"]=="D01")
        def score(v):return next(d["unfavorablePercent"] for d in v["scopes"][0]["indicators"] if d["id"]=="D01")
        self.assertEqual((metric["from"],metric["to"],metric["change"]),(score(av),score(bv),round(score(bv)-score(av),2)))
        self.assertNotEqual(metric["change"],0)
        self.expect(204,p,TECH,"POST",{**context,"revision":1,"compatible":False,"rationale":"Contexto alterado após a avaliação humana."})
        self.assertEqual(self.expect(200,p,ADMIN)["metrics"],[])
        self.expect(204,p,TECH,"POST",{**context,"revision":2})
        self.expect(204,b.assessment+"/release",TECH,"POST",{"kind":"survey_results","release":False})
        self.assertEqual({m["group"] for m in self.expect(200,p,ADMIN)["metrics"]},{"Prevalência por perigo"})
        self.expect(204,a.assessment+"/release",TECH,"POST",{"kind":"risk_matrix","release":False})
        self.assertEqual(self.expect(200,p,ADMIN)["metrics"],[])
        other,_=self.cycle("Abrangência diferente")
        mismatch=endpoint+"/"+a.path.split("/")[-1]+"/"+other.path.split("/")[-1]
        self.assertTrue(any("estrutura" in s for s in self.expect(200,mismatch,ADMIN)["reasons"]))
        self.expect(409,mismatch,TECH,"POST",context)

    def test_matriz_e_populacao_congeladas(self):
        a,_=self.cycle("Referência")
        for matrix,eligible,label in [(4,20,"matrizes"),(5,25,"populações")]:
            path=ALFA+"/"+self.expect(201,ALFA,ADMIN,"POST",{"name":"Par incompatível","purpose":"Verificação com dados fictícios",
                "matrixSize":matrix,"eligible":eligible,"deadline":(datetime.now(timezone.utc)+timedelta(days=1)).isoformat()})["id"]
            f=apuracao_demo.Apuracao()
            f.token="Survey "+self.expect(200,path+"/open",ADMIN,"POST")["token"]
            f.normal={k:0 for k in a.normal}
            f.normal.update({"20":4,"21":4,"22":4,"23":4})
            for _ in range(5): f.submit()
            self.expect(200,path+"/close",ADMIN,"POST")
            self.expect(204,path+"/assessment/release",TECH,"POST",{"release":True,"kind":"survey_results"})
            pair=ALFA.replace("/cycles","/comparisons")+"/"+a.path.split("/")[-1]+"/"+path.split("/")[-1]
            v=self.expect(200,pair,ADMIN)
            self.assertTrue(any(label in s for s in v["reasons"]))
            self.assertEqual(v["metrics"],[])
            self.expect(409,pair,TECH,"POST",{"revision":0,"compatible":True,"rationale":"Verificação técnica."})

if __name__=="__main__":
    unittest.main(verbosity=2)
