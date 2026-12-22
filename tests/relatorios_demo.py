"""Relatórios fictícios com revisão, assinatura de demonstração e liberação da versão emitida."""
import hashlib
import io
import os
from pathlib import Path
import subprocess
import unittest
import uuid
import xml.etree.ElementTree as ET
import zipfile

import apuracao_demo
from apuracao_demo import TECH, download
from coleta_demo import ADMIN, ALFA, BETA, RH

SIGNER="Bearer rumo-demo-signer-alfa"


class Relatorios(unittest.TestCase):
    expect=apuracao_demo.Apuracao.expect

    def cycle(self,second_origin):
        f=apuracao_demo.Apuracao()
        sectors=[s["id"] for s in self.expect(200,ALFA.replace("/cycles","/sectors"),ADMIN)[:2]]
        f.cycle("Redação e privacidade",sectors)
        for sector in sectors:
            for n in range(5):
                origins=["Colegas","Subordinados"] if n<second_origin else ["Colegas"]
                f.submit({"20":0},sector,origins={"20":origins})
        f.close()
        for kind in ("risk_matrix","survey_results"):
            self.expect(204,f.assessment+"/release",TECH,"POST",{"kind":kind,"release":True})
        return f

    def issue(self,f,kind,protected):
        path=f.path+"/reports"
        endpoint=path+"/"+kind
        def submit(op,rev,actor=TECH,code=204,**kw):
            self.expect(code,endpoint,actor,"POST",{"revision":rev,"operation":op,**kw})
        text={"analysis":"Interpretação coletiva fictícia.\nSegunda linha da análise.","next":"Reavaliar a organização do trabalho."}
        submit("save",0,ADMIN,404,narrative=text)
        submit("save",0,narrative=text)
        submit("save",0,code=409,narrative=text)
        submit("approve",1,code=409)
        submit("review",1)
        submit("approve",2)
        submit("sign",3,code=404)
        submit("sign",3,SIGNER)
        desk=self.expect(200,path,TECH)
        self.assertFalse(desk["canSign"])
        self.assertTrue(self.expect(200,path,SIGNER)["canSign"])
        history=[v for v in desk["reports"] if v["kind"]==kind]
        self.assertEqual([v["state"] for v in history],["signed","approved","review","draft"])
        signed=history[0];ident=signed["document"]
        file=f.path+"/documents/"+ident+"/"
        self.assertEqual(download(file+"pdf",ADMIN)[0],404)
        self.assertFalse(any(d["id"]==ident for d in self.expect(200,f.path+"/documents",ADMIN)["documents"]))
        publish={"document":ident,"revision":0,"publish":True}
        self.expect(404,path+"/publication",ADMIN,"POST",publish)
        self.expect(204,path+"/publication",TECH,"POST",publish)
        original=None
        for fmt in ("docx","pdf"):
            code,data=download(file+fmt,ADMIN)
            self.assertEqual(code,200)
            doc=next(d for d in self.expect(200,f.path+"/documents",ADMIN)["documents"] if d["id"]==ident)
            form=next(o for o in doc["formats"] if o["format"]==fmt)
            self.assertEqual(form["sha256"],hashlib.sha256(data).hexdigest())
            if fmt=="pdf":
                original=data
                words=subprocess.run(["pdftotext","-","-"],input=data,check=True,capture_output=True).stdout.decode()
                self.assertRegex(words,r"Interpretação coletiva fictícia\.\s*\n\s*Segunda linha da análise\.")
            else:
                with zipfile.ZipFile(io.BytesIO(data)) as z:
                    word=ET.fromstring(z.read("word/document.xml"))
                    paragraph=next(p for p in word.findall(".//{*}p") if "Interpretação coletiva fictícia." in "".join(p.itertext()))
                    self.assertIsNotNone(paragraph.find(".//{*}br"))
                    words=" ".join(word.itertext())
            words=" ".join(words.split())
            self.assertNotIn("Pendente de comprovação ·",words)
            for wanted in (*text["analysis"].splitlines(),text["next"],"Credencial fictícia","V8.1.12", "Encaminhamento obrigatório"):
                self.assertIn(wanted,words)
            if protected:
                self.assertIn("Detalhamento da origem protegido por confidencialidade",words)
                self.assertNotIn("Subordinados",words)
                self.assertNotIn("Colegas",words)
            else:
                self.assertIn("Subordinados",words)
                self.assertIn("Colegas",words)
            if target:=os.environ.get("RUMO_OFFICE_FIXTURE_DIR"):
                (Path(target)/(kind+"."+fmt)).write_bytes(data)
        submit("save",4,narrative={**text,"analysis":"Correção posterior."})
        updated=next(v for v in self.expect(200,path,TECH)["reports"] if v["kind"]==kind)
        self.assertEqual((updated["version"],updated["state"]),(2,"draft"))
        self.assertEqual(download(file+"pdf",ADMIN),(200,original))
        self.expect(204,path+"/publication",TECH,"POST",{**publish,"revision":1,"publish":False})
        self.assertEqual(download(file+"pdf",ADMIN)[0],404)
        self.expect(204,path+"/publication",TECH,"POST",{**publish,"revision":2})
        return ident

    def test_dois_modelos_com_origens_protegidas_e_divulgaveis(self):
        for n in (3,5):
            with self.subTest(origens=n):
                f=self.cycle(n)
                for profile in (ADMIN,BETA,RH):
                    self.expect(404,f.path+"/reports",profile)
                ids=[self.issue(f,k,n==3) for k in ("executive_report","technical_report")]
                self.expect(204,f.assessment+"/release",TECH,"POST",{"kind":"risk_matrix","release":False})
                for ident in ids:
                    self.assertEqual(download(f.path+"/documents/"+ident+"/pdf",ADMIN)[0],404)


if __name__=="__main__":
    unittest.main(verbosity=2)
