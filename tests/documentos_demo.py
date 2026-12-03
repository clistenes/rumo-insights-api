"""Aceite de documentos versionados e originais em ciclos fictícios."""
import base64
import io
import json
import os
import subprocess
from pathlib import Path
import xml.etree.ElementTree as ET
import zipfile
import apuracao_demo
import hashlib
import unittest
import uuid

import plano_demo
from apuracao_demo import TECH, download
from coleta_demo import ADMIN, ALFA, BETA, RH


class Documentos(unittest.TestCase):
    expect = plano_demo.Plano.expect
    cycle = plano_demo.Plano.cycle

    def test_enquadramentos_e_aep_original(self):
        for pathway in ("pgr","dispensa"):
            path=self.cycle("Percurso documental "+pathway)+"/documents"
            self.assertIsNone(self.expect(200,path,ADMIN)["pathway"])
            value={"pathway":pathway,"grounds":"","revision":0}
            if pathway=="dispensa":
                self.expect(400,path+"/pathway",ADMIN,"POST",value)
                value["grounds"]="Declaração fictícia da empresa, referência 24"
            self.expect(204,path+"/pathway",ADMIN,"POST",value)
            self.expect(409,path+"/pathway",ADMIN,"POST",value)
            contents=b"Registro de AEP com dados ficticios"
            ident=str(uuid.uuid4())
            doc={"id":ident,"pathwayRevision":1,"title":"Avaliação ergonômica preliminar","file":{
                "name":"aep-ficticia.txt","data":base64.b64encode(contents).decode()}}
            self.expect(204,path+"/aep",ADMIN,"POST",doc)
            self.expect(204,path+"/aep",ADMIN,"POST",doc)
            self.expect(409,path+"/aep",ADMIN,"POST",{**doc,"title":"Outra versão"})
            view=self.expect(200,path,ADMIN)
            item,=view["documents"]
            self.assertEqual((item["kind"],item["version"],item["details"]["pathway"]),("aep",1,pathway))
            self.assertEqual(item["formats"][0]["sha256"],hashlib.sha256(contents).hexdigest())
            file=path+"/"+ident+"/original"
            self.assertEqual(download(file,ADMIN),(200,contents))
            for auth in (BETA,RH,TECH,"Bearer rumo-demo-joana"):
                self.assertEqual(download(file,auth)[0],404)
            self.expect(204,path+"/pathway",ADMIN,"POST",{**value,"revision":1,"grounds":"Atualização fictícia"})
            self.expect(409,path+"/aep",ADMIN,"POST",{**doc,"id":str(uuid.uuid4())})
            self.expect(204,path+"/aep",ADMIN,"POST",{**doc,"id":str(uuid.uuid4()),"pathwayRevision":2})
            self.assertEqual([d["version"] for d in self.expect(200,path,ADMIN)["documents"]],[2,1])
            self.assertEqual(download(file,ADMIN),(200,contents))

    def test_extrato_da_dispensa_preserva_versao(self):
        root=self.cycle("Extrato da dispensa · Beta",collection=ALFA.replace("000002/cycles","000003/cycles"),owner=BETA)
        path=root+"/documents"
        self.expect(204,path+"/pathway",BETA,"POST",{"pathway":"dispensa","grounds":"Referência fictícia","revision":0})
        generation={"id":str(uuid.uuid4()),"pathwayRevision":1}
        self.expect(409,path+"/plan",BETA,"POST",generation)
        self.expect(204,path+"/aep",BETA,"POST",{"id":str(uuid.uuid4()),"pathwayRevision":1,
            "title":"Avaliação de origem","file":{"name":"aep.txt","data":"QUVQ"}})
        plan=self.expect(200,root+"/plan",BETA)
        owner=next(p for p in plan["candidates"] if p["name"]=="Administradora Beta")
        sector=plan["sectors"][0]
        measure={"id":str(uuid.uuid4()),"decision":"create","title":"Distribuir demandas","revision":0}
        self.expect(204,root+"/prevention/decisions",BETA,"POST",measure)
        row={"id":str(uuid.uuid4()),"measure":measure["id"],"sector":sector["id"],"accounts":[owner["id"]],
             "due":"2028-06-15","status":"completed","started":"2026-12-01","finished":"2026-12-02",
             "proof":{"name":"privado.txt","data":"QUVQ"},"revision":0}
        self.expect(204,root+"/plan/executions",BETA,"POST",row)
        for auth in (TECH,ADMIN,RH):
            self.expect(404,path+"/plan",auth,"POST",generation)
        for _ in range(2):
            self.expect(204,path+"/plan",BETA,"POST",generation)
        doc,=[d for d in self.expect(200,path,BETA)["documents"] if d["kind"]=="plan"]
        file=path+"/"+doc["id"]+"/pdf"
        code,pdf=download(file,BETA)
        self.assertEqual(code,200)
        self.assertEqual(hashlib.sha256(pdf).hexdigest(),doc["formats"][0]["sha256"])
        body=subprocess.run(["pdftotext","-","-"],input=pdf,capture_output=True,check=True).stdout.decode()
        for expected in ("Empresa Beta",owner["name"],sector["name"],"Distribuir demandas","15/06/2028","Registrada","Avaliação de origem"):
            self.assertIn(expected,body)
        self.assertNotIn("privado.txt",body)
        self.assertEqual(doc["details"]["counts"],self.expect(200,root+"/plan",BETA)["summary"])
        proof={"id":str(uuid.uuid4()),"plan":doc["id"],"measure":measure["id"],"execution":row["id"]}
        self.expect(204,root+"/plan/executions",BETA,"POST",{**row,"revision":1,"proof":{"name":"posterior.txt","data":"QkJC"}})
        self.expect(404,path+"/evidence",BETA,"POST",{**proof,"execution":str(uuid.uuid4())})
        self.expect(404,path+"/evidence",RH,"POST",proof)
        for _ in range(2):
            self.expect(204,path+"/evidence",BETA,"POST",proof)
        stored=next(d for d in self.expect(200,path,BETA)["documents"] if d["kind"]=="evidence")
        self.assertEqual(stored["details"]["executionRevision"],1)
        self.assertEqual(download(path+"/"+stored["id"]+"/original",BETA),(200,b"AEP"))
        self.assertEqual(stored["formats"][0]["name"],"privado.txt")
        self.expect(204,path+"/selection",BETA,"POST",{"revision":0,"items":[{"id":stored["id"],"download":True}]})
        with zipfile.ZipFile(io.BytesIO(download(path+"/selection/archive?revision=1",BETA)[1])) as bundle:
            included,=json.loads(bundle.read("manifesto.json"))["documents"]
            self.assertEqual(included["sources"],[doc["id"]])
            self.assertEqual(bundle.read(included["formats"][0]["entry"]),b"AEP")
        self.expect(204,root+"/prevention/decisions",BETA,"POST",{**measure,"title":"Novo título","revision":1})
        self.expect(204,path+"/plan",BETA,"POST",{**generation,"id":str(uuid.uuid4())})
        self.assertEqual(download(file,BETA),(200,pdf))
        self.assertEqual(download(file,ADMIN)[0],404)

    def test_selecao_de_versoes_e_zip(self):
        path=self.cycle("Apresentação e portabilidade")+"/documents"
        selection=path+"/selection"
        self.expect(204,path+"/pathway",ADMIN,"POST",{"revision":0,"pathway":"pgr"})
        ids=[str(uuid.uuid4()) for _ in range(3)]
        for i,ident in enumerate(ids):
            self.expect(204,path+"/aep",ADMIN,"POST",{"id":ident,"pathwayRevision":1,"title":"Avaliação fictícia",
                "file":{"name":"avaliação.txt","data":base64.b64encode(("original %d"%i).encode()).decode()}})
        initial=self.expect(200,selection,ADMIN)
        self.assertEqual(initial,{"revision":0,"documents":[]})
        items=[{"id":ids[0],"download":True},{"id":ids[2],"download":False}]
        for auth in (BETA,RH,TECH):
            self.expect(404,selection,auth,"POST",{"revision":0,"items":items})
        self.expect(204,selection,ADMIN,"POST",{"revision":0,"items":items})
        self.expect(409,selection,ADMIN,"POST",{"revision":0,"items":[]})
        self.expect(409,selection,ADMIN,"POST",{"revision":1,"items":[items[1],{"id":str(uuid.uuid4())}]})
        view=self.expect(200,selection,ADMIN)
        self.assertEqual(view["revision"],1)
        self.assertEqual([(d["version"],d["download"]) for d in view["documents"]],[(1,True),(3,False)])
        archive=selection+"/archive?revision=1"
        self.assertEqual(download(archive,BETA)[0],404)
        code,raw=download(archive,ADMIN)
        self.assertEqual(code,200)
        with zipfile.ZipFile(io.BytesIO(raw)) as z:
            manifest=json.loads(z.read("manifesto.json"))
            doc,=manifest["documents"]
            self.assertEqual((doc["id"],doc["version"],manifest["revision"]),(ids[0],1,1))
            f,=doc["formats"]
            recovered=z.read(f["entry"])
            self.assertEqual((recovered,f["sha256"]),(b"original 0",hashlib.sha256(recovered).hexdigest()))
            self.assertEqual(set(z.namelist()),{f["entry"],"manifesto.json"})
        self.expect(204,selection,ADMIN,"POST",{"revision":1,"items":[items[1]]})
        self.assertEqual(download(archive,ADMIN)[0],409)
        self.assertEqual(download(selection+"/archive?revision=2",ADMIN)[0],409)

    def test_anexo_word_excel_e_revogacao(self):
        f=apuracao_demo.Apuracao()
        sectors=[s["id"] for s in self.expect(200,plano_demo.ALFA.replace("/cycles","/sectors"),ADMIN)[:2]]
        f.cycle("Anexo de inventário fictício",sectors)
        for sector in sectors:
            for i in range(5):
                origins=["Colegas","Subordinados"] if i<3 else ["Colegas"]
                f.submit({"20":0},sector,origins={"20":origins})
        result=f.close()
        path=f.path+"/documents"
        generation={"id":str(uuid.uuid4()),"pathwayRevision":1}
        self.expect(204,path+"/pathway",ADMIN,"POST",{"pathway":"pgr","grounds":"","revision":0})
        self.expect(409,path+"/inventory",ADMIN,"POST",generation)
        self.expect(204,path+"/aep",ADMIN,"POST",{"id":str(uuid.uuid4()),"pathwayRevision":1,
            "title":"Avaliação ergonômica de referência","file":{"name":"aep.txt","data":"QUVQ"}})
        for scope in result["scopes"]:
            for risk in scope["risks"][:3]:
                fields={k:("Observação coletiva fictícia para verificar paginação. "*6) for k in
                    ("source","circumstances","activities","groups","harm","controls","evidence")}
                self.expect(204,f.assessment+"/inventory",TECH,"POST",{"sector":scope.get("id",""),"hazard":risk["name"],"revision":0,"fields":fields})
        for product in ("survey_results","risk_matrix"):
            self.expect(204,f.assessment+"/release",TECH,"POST",{"kind":product,"release":True})
        self.expect(204,path+"/inventory",TECH,"POST",generation)
        self.expect(204,path+"/inventory",TECH,"POST",generation)
        documents=self.expect(200,path,ADMIN)["documents"]
        doc,=[d for d in documents if d["kind"]=="inventory"]
        self.assertEqual(len(doc["details"]["scopes"]),3)
        file=path+"/"+doc["id"]+"/"
        for fmt in ("docx","xlsx"):
            status,original=download(file+fmt,ADMIN)
            self.assertEqual(status,200)
            fileinfo=next(o for o in doc["formats"] if o["format"]==fmt)
            self.assertEqual(hashlib.sha256(original).hexdigest(),fileinfo["sha256"])
            with zipfile.ZipFile(io.BytesIO(original)) as z:
                roots={n:ET.fromstring(z.read(n)) for n in z.namelist() if n.endswith(".xml")}
                texts=" ".join(" ".join(node.itertext()) for node in roots.values())
                self.assertIn("Detalhamento da origem protegido por confidencialidade",texts)
                self.assertNotIn("Subordinados",texts)
                self.assertNotIn("Colegas",texts)
                self.assertIn("Avaliação ergonômica de referência",texts)
                if fmt=="docx":
                    word=roots["word/document.xml"]
                    self.assertEqual(len(word.findall(".//{*}tbl")),3)
                    self.assertEqual(len(word.findall(".//{*}tblHeader")),3)
                    self.assertIn("landscape",word.find(".//{*}pgSz").attrib.values())
                else:
                    self.assertEqual(len(roots["xl/workbook.xml"].findall(".//{*}sheet")),3)
            if target:=os.environ.get("RUMO_OFFICE_FIXTURE_DIR"):
                (Path(target)/("inventario."+fmt)).write_bytes(original)
            self.assertEqual(download(file+fmt,BETA)[0],404)
        action=result["actions"][0]
        self.expect(204,f.assessment+"/actions/"+action["id"],ADMIN,"POST",{"revision":1,"responsible":"Coordenação",
            "measure":"Encaminhamento coletivo","complete":True,"evidence":{"name":"comprovante.txt","data":"QUVQ"}})
        plan_id=str(uuid.uuid4())
        self.expect(204,path+"/plan",ADMIN,"POST",{"id":plan_id,"pathwayRevision":1})
        plan_file=path+"/"+plan_id+"/pdf"
        plan=next(d for d in self.expect(200,path,ADMIN)["documents"] if d["id"]==plan_id)
        self.assertIn("Inventário",plan["details"]["source"])
        self.assertTrue(any(m["decision"]=="Obrigatória" for m in plan["details"]["measures"]))
        self.assertTrue(download(plan_file,ADMIN)[1].startswith(b"%PDF"))
        proof_id=str(uuid.uuid4())
        self.expect(204,path+"/evidence",ADMIN,"POST",{"id":proof_id,"plan":plan_id,"measure":action["id"],"execution":action["id"]})
        self.assertEqual(download(path+"/"+proof_id+"/original",ADMIN),(200,b"AEP"))
        selected=path+"/selection"
        self.expect(204,selected,ADMIN,"POST",{"revision":0,"items":[{"id":doc["id"],"download":True},{"id":plan_id,"download":True},{"id":proof_id,"download":True}]})
        self.expect(204,f.assessment+"/release",TECH,"POST",{"kind":"survey_results","release":False})
        self.assertEqual(self.expect(200,selected,ADMIN)["documents"],[])
        self.assertEqual(download(selected+"/archive?revision=1",ADMIN)[0],409)
        self.assertEqual(download(path+"/"+proof_id+"/original",ADMIN)[0],404)
        self.assertEqual(download(plan_file,ADMIN)[0],404)
        self.assertEqual(download(file+"docx",ADMIN)[0],404)
        self.assertFalse(any(d["kind"]=="inventory" for d in self.expect(200,path,ADMIN)["documents"]))


if __name__ == "__main__":
    unittest.main(verbosity=2)
