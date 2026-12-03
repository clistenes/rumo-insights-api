"""Aceite longitudinal com metas e conclusões humanas de eficácia por empresa."""
import unittest
import uuid
import plano_demo
from apuracao_demo import TECH, download
from coleta_demo import ADMIN, ALFA, BETA, RH

class Eficacia(unittest.TestCase):
    expect=plano_demo.Plano.expect
    cycle=plano_demo.Plano.cycle

    def test_medida_vinculada_em_tres_ciclos(self):
        roots=[self.cycle("Acompanhamento · "+str(i)) for i in range(3)]
        cycles=[p.split("/")[-1] for p in roots]
        mid=str(uuid.uuid4())
        self.expect(204,roots[0]+"/prevention/decisions",ADMIN,"POST",{"id":mid,"decision":"create","revision":0,"title":"Distribuir a carga"})
        path=ALFA.replace("/cycles","/monitoring")
        endpoint=path+"/"+mid
        target={"cycle":cycles[0],"revision":0,"indicator":"Horas adicionais por mês","baseline":"12 h","target":"Até 6 h","due":"2027-05-15"}
        for auth in (TECH,RH,BETA):
            self.expect(404,endpoint+"/target",auth,"POST",target)
        self.expect(404,endpoint+"/target",ADMIN,"POST",{**target,"cycle":cycles[1]})
        self.expect(204,endpoint+"/target",ADMIN,"POST",target)
        for p in roots[1:]:
            self.expect(204,p+"/prevention/link",ADMIN,"POST",{"id":mid})
        self.expect(409,endpoint+"/target",ADMIN,"POST",target)
        self.expect(204,endpoint+"/target",ADMIN,"POST",{**target,"cycle":cycles[1],"revision":1,"target":"Até 5 h"})
        obs={"cycle":cycles[1],"targetRevision":1,"observation":str(uuid.uuid4()),"observed":"2026-12-02","quantitative":"8 h",
             "qualitative":"Escala ajustada","participation":"Reunião de equipe","evidence":{"name":"registro.txt","data":"QXRh"}}
        self.expect(400,endpoint+"/observe",ADMIN,"POST",{**obs,"participation":""})
        for _ in range(2): self.expect(204,endpoint+"/observe",ADMIN,"POST",obs)
        data=self.expect(200,path,TECH)
        row=next(m for m in data["measures"] if m["id"]==mid)
        self.assertEqual([c["id"] for c in row["cycles"]],cycles)
        self.assertEqual([t["revision"] for t in row["targets"]],[2,1])
        first,=row["observations"]
        self.assertEqual((first["targetRevision"],first["reviews"]),(1,[]))
        proof=endpoint+"/evidence/"+obs["observation"]
        self.assertEqual(download(proof,TECH),(200,b"Ata"))
        for auth in (RH,BETA,"Bearer rumo-demo-carlos"):
            self.assertEqual(download(proof,auth)[0],404)
        review={"cycle":cycles[2],"observation":obs["observation"],"revision":0,"outcome":"partial","rationale":"Houve redução frente à linha de base, ainda acima da meta."}
        self.expect(404,endpoint+"/review",ADMIN,"POST",review)
        self.expect(400,endpoint+"/review",TECH,"POST",{**review,"rationale":""})
        for revision,outcome in enumerate(("partial","insufficient","ineffective","effective")):
            self.expect(204,endpoint+"/review",TECH,"POST",{**review,"revision":revision,"outcome":outcome})
        self.expect(409,endpoint+"/review",TECH,"POST",review)
        row=next(m for m in self.expect(200,path,ADMIN)["measures"] if m["id"]==mid)
        reviews=row["observations"][0]["reviews"]
        self.assertEqual([v["outcome"] for v in reviews],["effective","ineffective","insufficient","partial"])
        self.assertTrue(all(v["cycle"]==cycles[2] for v in reviews))
        self.assertEqual(self.expect(200,roots[0]+"/plan",ADMIN)["summary"]["completed"],0)

if __name__=="__main__":
    unittest.main(verbosity=2)
