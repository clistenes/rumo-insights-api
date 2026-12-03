"""Aceite de documentos versionados e originais em ciclos fictícios."""
import base64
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


if __name__ == "__main__":
    unittest.main(verbosity=2)
