"""Aceite de documentos versionados e originais em ciclos fictícios."""
import base64
import io
import os
from pathlib import Path
import xml.etree.ElementTree as ET
import zipfile
import apuracao_demo
import hashlib
import unittest
import uuid

import plano_demo
from apuracao_demo import TECH, download
from coleta_demo import ADMIN, BETA, RH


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
        self.expect(204,f.assessment+"/release",TECH,"POST",{"kind":"survey_results","release":False})
        self.assertEqual(download(file+"docx",ADMIN)[0],404)
        self.assertFalse(any(d["kind"]=="inventory" for d in self.expect(200,path,ADMIN)["documents"]))


if __name__ == "__main__":
    unittest.main(verbosity=2)
