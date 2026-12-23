"""Portabilidade da empresa com originais versionados e manifesto assinado."""
import base64
import hashlib
import io
import json
import unittest
import uuid
import zipfile

import plano_demo
from apuracao_demo import download
from coleta_demo import ADMIN, ALFA, BETA, RH

PORT = ALFA.rsplit("/",1)[0]+"/portability"

class Portabilidade(unittest.TestCase):
    expect=plano_demo.Plano.expect
    cycle=plano_demo.Plano.cycle

    def test_selecao_e_originais(self):
        first=self.cycle("Portabilidade A")
        second=self.cycle("Portabilidade A")
        ids=[p.rsplit("/",1)[1] for p in (first,second)]
        options={row["id"]:row for row in self.expect(200,PORT,ADMIN) if row["id"] in ids}
        self.assertEqual(set(options),set(ids))
        self.assertEqual(len({row["name"] for row in options.values()}),1)
        other=self.cycle("Portabilidade de outra empresa",collection=ALFA.replace("000002/","000003/"),owner=BETA)
        for credential in (RH,BETA,"Bearer rumo-demo-consultor"):
            self.expect(404,PORT,credential)
            self.expect(404,PORT,credential,"POST",{"all":True})
        self.expect(404,PORT,ADMIN,"POST",{"cycles":[ids[0],other.rsplit("/",1)[1]]})
        self.expect(400,PORT,ADMIN,"POST",{})
        self.expect(400,PORT,ADMIN,"POST",{"all":True,"cycles":ids})
        self.expect(204,first+"/documents/pathway",ADMIN,"POST",{"revision":0,"pathway":"pgr"})
        payloads={}
        def add_original(n):
            doc=str(uuid.uuid4())
            payloads[doc]=f"AEP original {n}".encode()
            self.expect(204,first+"/documents/aep",ADMIN,"POST",{
                "id":doc,"title":"AEP","pathwayRevision":1,"file":{
                    "name":"avaliação.txt","data":base64.b64encode(payloads[doc]).decode()}})
            return doc
        first_doc=add_original(1)
        ticket=self.expect(201,PORT,ADMIN,"POST",{"cycles":ids})
        self.assertEqual(ticket["count"],2)
        endpoint=PORT+"/"+ticket["id"]+"/archive"
        for credential in (BETA,RH):
            self.assertEqual(download(endpoint,credential)[0],404)
        code,previous=download(endpoint,ADMIN)
        self.assertEqual(code,200)
        add_original(2)
        code,data=download(endpoint,ADMIN)
        self.assertEqual(code,200,data[:400])
        with zipfile.ZipFile(io.BytesIO(previous)) as saved:
            previous_manifest=json.loads(saved.read("manifesto.json"))
            previous_cycle=next(c for c in previous_manifest["cycles"] if c["id"]==ids[0])
            original,=previous_cycle["files"]
            self.assertEqual((original["id"],original["revision"]),(first_doc,1))
            self.assertEqual(saved.read(original["entry"]),payloads[first_doc])
        with zipfile.ZipFile(io.BytesIO(data)) as z:
            manifest=json.loads(z.read("manifesto.json"))
            self.assertEqual(manifest["organization"],ALFA.split("/")[2])
            self.assertEqual(manifest["schema"],1)
            self.assertEqual(len(z.read("assinatura.ed25519")),64)
            self.assertEqual({c["id"] for c in manifest["cycles"]},set(ids))
            self.assertEqual({c["id"]:c["year"] for c in manifest["cycles"]},
                             {ident:row["year"] for ident,row in options.items()})
            a=next(c for c in manifest["cycles"] if c["id"]==ids[0])
            self.assertEqual({f["revision"] for f in a["files"]},{1,2})
            self.assertEqual(a["snapshot"]["participation"]["completed"],0)
            for f in a["files"]:
                raw=z.read(f["entry"])
                self.assertEqual(raw,payloads[f["id"]])
                self.assertEqual(hashlib.sha256(raw).hexdigest(),f["sha256"])
                self.assertEqual(f["name"],"avaliação.txt")
            self.assertEqual(set(z.namelist()),{"manifesto.json","assinatura.ed25519",*(f["entry"] for f in a["files"])})
        self.assertGreaterEqual(self.expect(201,PORT,ADMIN,"POST",{"all":True})["count"],2)

if __name__=="__main__":
    unittest.main()
