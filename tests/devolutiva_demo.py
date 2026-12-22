"""Confere a seleção de medidas e os arquivos reais de devolutiva do ciclo."""
import io
import os
from pathlib import Path
import subprocess
import unittest
import uuid
import zipfile
import xml.etree.ElementTree as ET

from apuracao_demo import TECH, download
from coleta_demo import ADMIN, BETA
import relatorios_demo


class Devolutiva(unittest.TestCase):
    expect=relatorios_demo.Relatorios.expect

    def test_previas_medidas_e_quatro_formatos(self):
        f=relatorios_demo.Relatorios().cycle(3)
        endpoint=f.path+"/feedback"
        measures=[]
        for name in ("Organizar escalas","Outra medida assumida"):
            mid=str(uuid.uuid4())
            self.expect(204,f.path+"/prevention/decisions",ADMIN,"POST",{"id":mid,"title":name,"decision":"create","revision":0})
            measures.append(mid)
        available=self.expect(200,endpoint,ADMIN)
        self.assertTrue(set(measures)<={m["id"] for m in available})
        self.expect(404,endpoint,BETA)
        ids=[]
        opening=["Comunicado à equipe & avaliação."]+[f"Ponto {n} para discussão." for n in range(1,8)]
        for version,variant in enumerate(("full","brief","text"),1):
            edit={"variant":variant,"opening":"\n".join(opening),"next":"Conferir a execução no próximo encontro.","measures":measures[:1]}
            self.expect(409,endpoint,ADMIN,"POST",{"edit":{**edit,"measures":[str(uuid.uuid4())]}})
            preview=self.expect(200,endpoint,ADMIN,"POST",{"edit":edit})
            body={"id":str(uuid.uuid4()),"digest":preview["digest"],"edit":edit}
            self.expect(409,endpoint,ADMIN,"POST",{**body,"edit":{**edit,"next":"Texto alterado."}})
            self.expect(204,endpoint,ADMIN,"POST",body)
            self.expect(204,endpoint,ADMIN,"POST",body)
            ids.append(body["id"])
            doc=next(d for d in self.expect(200,f.path+"/documents",ADMIN)["documents"] if d["id"]==body["id"])
            self.assertEqual(doc["version"],version)
            self.assertEqual(doc["details"]["feedback"],preview["preview"])
            self.assertEqual({x["format"] for x in doc["formats"]},{"docx","pdf","pptx","txt"})
            for fmt in doc["formats"]:
                suffix=fmt["format"]
                status,data=download(f.path+"/documents/"+doc["id"]+"/"+suffix,ADMIN)
                self.assertEqual(status,200)
                if suffix=="pdf":
                    text=subprocess.run(["pdftotext","-","-"],input=data,check=True,capture_output=True).stdout.decode()
                    self.assertIn(edit["opening"],text)
                elif suffix=="txt":
                    text=data.decode()
                    self.assertIn(edit["opening"],text)
                else:
                    with zipfile.ZipFile(io.BytesIO(data)) as z:
                        names=["word/document.xml"] if suffix=="docx" else [n for n in z.namelist() if n.startswith("ppt/slides/slide") and n.endswith(".xml")]
                        if suffix=="pptx":
                            names.sort(key=lambda name:int(Path(name).stem[5:]))
                        roots=[ET.fromstring(z.read(n)) for n in names]
                        text=" ".join(" ".join(root.itertext()) for root in roots)
                        if suffix=="pptx":
                            slides=[[node.text for node in root.findall(".//{*}t")] for root in roots]
                            self.assertEqual([s[1:-1] for s in slides if s[0]=="Apresentação"],[opening[:7],opening[7:]])
                        else:
                            paragraph=next(p for p in roots[0].findall(".//{*}p") if opening[0] in "".join(p.itertext()))
                            self.assertEqual(len(paragraph.findall(".//{*}br")),len(opening)-1)
                text=" ".join(text.split())
                for wanted in (*opening,edit["next"],"Organizar escalas","Detalhamento da origem protegido por confidencialidade"):
                    self.assertIn(wanted,text)
                for unwanted in ("Outra medida assumida","Colegas","Subordinados","Assinatura em ambiente"):
                    self.assertNotIn(unwanted,text)
                if variant=="full" and (target:=os.environ.get("RUMO_OFFICE_FIXTURE_DIR")):
                    (Path(target)/("devolutiva."+suffix)).write_bytes(data)
        self.expect(204,f.assessment+"/release",TECH,"POST",{"kind":"risk_matrix","release":False})
        for ident in ids:
            self.assertEqual(download(f.path+"/documents/"+ident+"/pptx",ADMIN)[0],404)


if __name__=="__main__":
    unittest.main(verbosity=2)
