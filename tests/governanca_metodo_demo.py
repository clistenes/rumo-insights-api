"""Importação local e homologação de uma regra fictícia com fontes e gabaritos."""
import base64
import copy
import hashlib
import json
import unittest
import uuid
from apuracao_demo import TECH, download
import coleta_demo
from coleta_demo import ADMIN, BETA

EDITOR="Bearer rumo-demo-method"
def file(name,data):
    return {"name":name,"data":base64.b64encode(data).decode()}

class Governanca(unittest.TestCase):
    expect=coleta_demo.ColetaDemo.expect
    def test_rascunho_lacunas_e_publicacao(self):
        path="/methods"
        ident=str(uuid.uuid4())
        q={"items":[{"id":"I1","text":"A prioridade da jornada foi combinada?","reference":"Questionário · item 1",
                     "options":[{"label":"Não","score":0},{"label":"Sim","score":2}]}]}
        d={"id":"D1","name":"Organização fictícia","items":["I1"],"operation":"mean","decimals":2,"interpretation":"bands",
           "bands":[{"through":0,"label":"Primeira faixa"},{"label":"Segunda faixa"}],"reference":"Manual fictício, seção 2"}
        g={"reference":"Caso de referência, página 1","answers":{"I1":1},"expected":{"D1":{"score":2,"band":"Segunda faixa"}}}
        manual={"dimensions":[d],"examples":[g]}
        qraw=json.dumps(q,ensure_ascii=False).encode()
        mraw=json.dumps(manual,ensure_ascii=False).encode()
        create={"id":ident,"name":"Método fictício de conferência","questionnaire":file("questoes.json",qraw),"manual":file("manual.json",mraw)}
        for auth in (ADMIN,BETA,TECH):
            self.expect(404,path,auth,"POST",create)
        for _ in range(2): self.expect(204,path,EDITOR,"POST",create)
        point=path+"/"+ident
        self.assertEqual(download(point+"/sources/manual",TECH),(200,mraw))
        self.assertEqual(download(point+"/sources/manual",ADMIN)[0],404)
        def row(): return next(p for p in self.expect(200,path,TECH)["proposals"] if p["id"]==ident)
        v=row()
        self.assertEqual(v["state"],"draft")
        self.assertEqual(next(s for s in v["sources"] if s["kind"]=="manual")["sha256"],hashlib.sha256(mraw).hexdigest())
        self.assertEqual(v["definition"]["dimensions"][0]["operation"],"mean")
        self.assertTrue(self.expect(200,point,EDITOR,"POST",{"operation":"check","revision":1})["issues"])
        self.expect(409,point,EDITOR,"POST",{"operation":"publish","revision":1})
        def save(rev,definition):
            self.expect(204,point,EDITOR,"POST",{"operation":"save","revision":rev,"definition":definition,"rights":"Autorização fictícia de uso, referência 1."})
        definition={**q,**manual}
        unsupported=copy.deepcopy(definition);unsupported["dimensions"][0]["operation"]="modelo_sem_motor"
        save(1,unsupported)
        self.assertTrue(any("motor" in x for x in self.expect(200,point,TECH,"POST",{"operation":"check","revision":2})["issues"]))
        wrong=copy.deepcopy(definition);wrong["examples"][0]["expected"]["D1"]["score"]=0
        save(2,wrong)
        self.expect(409,point,TECH,"POST",{"operation":"review","revision":3})
        save(3,definition)
        self.assertEqual(self.expect(200,point,EDITOR,"POST",{"operation":"check","revision":4})["issues"],[])
        self.expect(404,point,EDITOR,"POST",{"operation":"review","revision":4})
        self.expect(409,point,EDITOR,"POST",{"operation":"publish","revision":4})
        self.expect(204,point,TECH,"POST",{"operation":"review","revision":4})
        self.expect(204,point,EDITOR,"POST",{"operation":"publish","revision":5})
        v=row()
        self.assertEqual(v["state"],"published")
        self.assertTrue(v["published"])
        self.assertEqual(len(v["history"]),6)
        self.expect(409,point,EDITOR,"POST",{"operation":"save","revision":6,"definition":unsupported})
        second=str(uuid.uuid4())
        self.expect(204,path,EDITOR,"POST",{**create,"id":second,"manual":None})
        target=path+"/"+second
        self.assertTrue(any("manual" in s for s in self.expect(200,target,TECH,"POST",{"operation":"check","revision":1})["issues"]))
        self.expect(204,target,EDITOR,"POST",{"revision":1,"operation":"save","manual":file("manual.json",mraw),"definition":definition,"rights":"Referência do uso."})
        self.assertEqual(self.expect(200,target,TECH,"POST",{"operation":"check","revision":2})["issues"],[])

if __name__=="__main__":
    unittest.main(verbosity=2)
