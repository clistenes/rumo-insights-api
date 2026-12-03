"""Autorizações e catálogo da biblioteca colaborativa em desenvolvimento."""
import uuid
import unittest

import plano_demo
from coleta_demo import ADMIN, ALFA, BETA, RH

CURATOR="Bearer rumo-demo-curator"
TERMS="Autorizo o compartilhamento da medida e dos resultados observados, sem identificação ou associação à minha empresa"

class Biblioteca(unittest.TestCase):
    expect=plano_demo.Plano.expect
    cycle=plano_demo.Plano.cycle

    def test_consentimento_e_curadoria(self):
        root=self.cycle("Experiência fictícia")
        mid=str(uuid.uuid4())
        self.expect(204,root+"/prevention/decisions",ADMIN,"POST",{"id":mid,"revision":0,"decision":"create","title":"Redistribuir a demanda"})
        path=ALFA.replace("/cycles","/library")
        ident=str(uuid.uuid4())
        raw={"measure":"Redistribuir a demanda na Empresa Alfa","difficulties":"Plantão da Empresa Alfa","learning":"Reuniões curtas","observed":"Equipe relata melhora."}
        body={"id":ident,"measure":mid,"terms":TERMS,"content":raw}
        self.expect(400,path,ADMIN,"POST",{**body,"terms":""})
        self.assertFalse(any(v["id"]==ident for v in self.expect(200,path,ADMIN)))
        for auth in (BETA,RH,CURATOR): self.expect(404,path,auth,"POST",body)
        self.expect(204,path,ADMIN,"POST",body)
        self.expect(204,path,ADMIN,"POST",body)
        own=path+"/"+ident
        cur="/library/curation/"+ident
        self.expect(404,"/library/curation",ADMIN)
        self.expect(404,"/library/curation",BETA)
        private=next(v for v in self.expect(200,"/library/curation",CURATOR) if v["id"]==ident)
        self.assertEqual((private["source"],private["terms"]),(raw,TERMS))
        self.expect(409,cur,CURATOR,"POST",{"operation":"publish","revision":1,"reviewed":True})
        prepare={"operation":"prepare","revision":1,"material":True,"candidate":raw}
        self.expect(409,cur,CURATOR,"POST",prepare)
        public={"title":"Acompanhamento coletivo","risk":"Carga de trabalho","experience":"Reunião de planejamento","measure":"Distribuir a carga com a equipe","difficulties":"Reorganizar plantões","learning":"Reuniões curtas","observed":"Melhora parcial observada."}
        self.expect(204,cur,CURATOR,"POST",{**prepare,"candidate":public})
        self.expect(409,cur,CURATOR,"POST",{"operation":"publish","revision":2,"reviewed":True})
        self.assertEqual(next(v for v in self.expect(200,path,ADMIN) if v["id"]==ident)["candidate"],public)
        self.expect(204,own,ADMIN,"POST",{"operation":"authorize","revision":2})
        self.expect(409,cur,CURATOR,"POST",{"operation":"publish","revision":3})
        self.expect(204,cur,CURATOR,"POST",{"operation":"publish","revision":3,"reviewed":True})
        catalog=self.expect(200,"/library/catalog",BETA)
        rows=[v for v in catalog if v["content"]==public]
        self.assertEqual(len(rows),1)
        entry,=rows
        self.assertNotEqual(entry["id"],ident)
        self.assertEqual(set(entry),{"id","content"})
        self.expect(204,own,ADMIN,"POST",{"operation":"request_removal","revision":4})
        self.assertFalse(any(v["id"]==entry["id"] for v in self.expect(200,"/library/catalog",BETA)))
        self.expect(204,cur,CURATOR,"POST",{"operation":"remove","revision":5})
        second=str(uuid.uuid4())
        self.expect(204,path,ADMIN,"POST",{**body,"id":second,"measure":None})
        self.expect(204,path+"/"+second,ADMIN,"POST",{"operation":"withdraw","revision":1})
        self.expect(409,"/library/curation/"+second,CURATOR,"POST",{**prepare,"candidate":public,"revision":2})
        final=next(v for v in self.expect(200,path,ADMIN) if v["id"]==ident)
        self.assertEqual([r["state"] for r in final["history"]],["removed","removal_requested","published","authorized","prepared","offered"])

if __name__=="__main__":
    unittest.main(verbosity=2)
