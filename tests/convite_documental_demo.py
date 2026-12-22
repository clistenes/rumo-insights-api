"""Aceite do convite individual usando destinatários fictícios e a caixa SMTP local."""
import io
import json
import re
import time
import unittest
import uuid
import zipfile
from datetime import datetime, timedelta, timezone
from urllib.parse import urlencode
from urllib.request import urlopen

from apuracao_demo import TECH, download
from coleta_demo import ADMIN, BETA, RH
import plano_demo
import relatorios_demo


def mailbox(path):
    with urlopen("http://127.0.0.1:8025/api/v1/"+path,timeout=4) as res:
        return json.load(res)


class Convite(unittest.TestCase):
    expect=plano_demo.Plano.expect
    cycle=plano_demo.Plano.cycle

    def setUp(self):
        self.root=self.cycle("Pasta documental temporária")
        self.docs=self.root+"/documents"
        self.expect(204,self.docs+"/pathway",ADMIN,"POST",{"pathway":"pgr","revision":0})
        self.ids=[str(uuid.uuid4()) for _ in range(3)]
        for index,ident in enumerate(self.ids):
            self.expect(204,self.docs+"/aep",ADMIN,"POST",{"id":ident,"pathwayRevision":1,"title":"Avaliação "+str(index),
                       "file":{"name":"aep.txt","data":"QUVQ"}})
        self.items=[{"id":self.ids[0],"download":True},{"id":self.ids[1],"download":False}]
        self.expect(204,self.docs+"/selection",ADMIN,"POST",{"revision":0,"items":self.items})
        self.invites=self.docs+"/invitations"
        self.email="visitante-"+str(uuid.uuid4())+"@example.test"

    def message(self,subject):
        query=urlencode({"query":"to:"+self.email})
        for _ in range(20):
            for hit in mailbox("search?"+query)["messages"]:
                if hit["Subject"]==subject:
                    return mailbox("message/"+hit["ID"])["Text"]
            time.sleep(.1)
        self.fail("Mensagem não recebida pela caixa local.")

    def invite(self,seconds=600):
        ident=str(uuid.uuid4())
        expiry=datetime.now(timezone.utc)+timedelta(seconds=seconds)
        body={"id":ident,"email":self.email,"expires":expiry.isoformat(),"revision":1}
        self.expect(404,self.invites,BETA,"POST",body)
        for _ in range(2):
            self.expect(204,self.invites,ADMIN,"POST",body)
        self.assertIn("/documentos/#"+ident,self.message("Convite para documentos"))
        return ident,expiry

    def enter(self,ident):
        link="/shared/"+ident
        self.expect(204,link+"/code","","POST")
        text=self.message("Codigo de acesso aos documentos")
        code=re.search(r"único é ([A-Z2-7]{13})",text)[1]
        self.expect(403,link+"/verify","","POST",{"code":"INCORRETO"})
        token=self.expect(200,link+"/verify","","POST",{"code":code})["token"]
        self.expect(403,link+"/verify","","POST",{"code":code})
        return "Guest "+token

    def test_sair_encerra_apenas_a_consulta_do_convite(self):
        first,_=self.invite()
        visitor=self.enter(first)
        self.email="outra-visita-"+str(uuid.uuid4())+"@example.test"
        second,_=self.invite()
        other=self.enter(second)
        path="/shared/documents"
        file=path+"/"+self.ids[0]+"/original"
        logout="/shared/"+first+"/logout"
        self.expect(404,logout,ADMIN,"POST")
        self.expect(204,logout,other,"POST")
        self.expect(200,path,visitor)
        for _ in range(2):
            self.expect(204,logout,visitor,"POST")
        self.expect(404,path,visitor)
        self.assertEqual(download(file,visitor)[0],404)
        self.assertEqual(download(file,other),(200,b"AEP"))
        self.assertEqual({i["id"]:i["status"] for i in self.expect(200,self.invites,ADMIN)},
                         {first:"active",second:"active"})

    def test_pasta_leitura_download_e_revogacao(self):
        ident,_=self.invite()
        auth=self.enter(ident)
        path="/shared/documents"
        self.expect(404,path,ADMIN)
        self.expect(404,self.invites,RH)
        self.assertEqual([(d["id"],d["download"]) for d in self.expect(200,path,auth)],[(i["id"],i["download"]) for i in self.items])
        files=[path+"/"+i+"/original" for i in self.ids]
        self.assertEqual(download(files[0],auth),(200,b"AEP"))
        for file in files[1:]:
            self.assertEqual(download(file,auth)[0],404)
        self.expect(404,self.invites+"/"+ident+"/revoke",BETA,"POST")
        self.expect(204,self.invites+"/"+ident+"/revoke",ADMIN,"POST")
        self.expect(404,path,auth)
        self.assertEqual(download(files[0],auth)[0],404)
        self.expect(404,"/shared/"+ident+"/code","","POST")
        self.assertEqual(self.expect(200,self.invites,ADMIN)[0]["status"],"revoked")
        events=self.expect(200,self.root+"/history",ADMIN)
        actions={e["action"] for e in events if e["details"] and e["details"].get("invite")==ident}
        self.assertTrue({"document.code_rejected","document.guest_verified","document.guest_viewed","document.guest_downloaded","document.invite_revoked"}<=actions)

    def test_validade_em_sessao_aberta(self):
        ident,expiry=self.invite(4)
        auth=self.enter(ident)
        self.expect(200,"/shared/documents",auth)
        time.sleep(max(0,(expiry-datetime.now(timezone.utc)).total_seconds())+.1)
        self.expect(404,"/shared/documents",auth)
        self.assertEqual(download("/shared/documents/"+self.ids[0]+"/original",auth)[0],404)
        self.assertEqual(self.expect(200,self.invites,ADMIN)[0]["status"],"expired")

    def test_mudanca_de_selecao(self):
        ident,_=self.invite()
        auth=self.enter(ident)
        self.expect(204,self.docs+"/selection",ADMIN,"POST",{"revision":1,"items":self.items[:1]})
        self.expect(404,"/shared/documents",auth)
        self.assertEqual(self.expect(200,self.invites,ADMIN)[0]["status"],"superseded")


class ConviteRelatorios(unittest.TestCase):
    def test_publicacao_por_versao_na_mesma_consulta(self):
        desk = relatorios_demo.Relatorios()
        cycle = desk.cycle(3)
        executive = desk.issue(cycle, "executive_report", True)
        technical = desk.issue(cycle, "technical_report", True)
        docs = cycle.path + "/documents"
        selection = docs + "/selection"
        archive = selection + "/archive?revision=1"
        items = [{"id": executive, "download": True}, {"id": technical, "download": False}]
        desk.expect(204, selection, ADMIN, "POST", {"revision": 0, "items": items})
        guest = Convite()
        guest.email = f"relatorios-{uuid.uuid4()}@example.test"
        guest.invites = docs + "/invitations"
        invitation, _ = guest.invite()
        visitor = guest.enter(invitation)
        originals = {}
        for fmt in ("docx", "pdf"):
            status, data = download(f"{docs}/{executive}/{fmt}", ADMIN)
            self.assertEqual(status, 200)
            originals[fmt] = data

        def check(visible):
            expected = {item["id"]: item["download"] for item in visible}
            folder = desk.expect(200, "/shared/documents", visitor)
            saved = desk.expect(200, selection, ADMIN)
            self.assertEqual(saved["revision"], 1)
            for rows in (folder, saved["documents"]):
                self.assertEqual({row["id"]: row["download"] for row in rows}, expected)
            for fmt, data in originals.items():
                self.assertEqual(download(f"/shared/documents/{technical}/{fmt}", visitor)[0], 404)
                result = download(f"/shared/documents/{executive}/{fmt}", visitor)
                if executive in expected:
                    self.assertEqual(result, (200, data))
                else:
                    self.assertEqual(result[0], 404)
            status, data = download(archive, ADMIN)
            if executive not in expected:
                self.assertEqual(status, 409)
                return
            self.assertEqual(status, 200)
            with zipfile.ZipFile(io.BytesIO(data)) as package:
                doc, = json.loads(package.read("manifesto.json"))["documents"]
                self.assertEqual(doc["id"], executive)
                self.assertEqual({f["format"]: package.read(f["entry"]) for f in doc["formats"]}, originals)
                self.assertEqual(len(package.namelist()), len(originals) + 1)

        def publish(document, enabled):
            history = desk.expect(200, cycle.path + "/reports", TECH)["reports"]
            signed = next(row for row in history if row.get("document") == document)
            desk.expect(204, cycle.path + "/reports/publication", TECH, "POST",
                        {"document": document, "revision": signed["publicationRevision"], "publish": enabled})

        check(items)
        publish(executive, False)
        check(items[1:])
        publish(executive, True)
        publish(technical, False)
        check(items[:1])
        desk.expect(204, cycle.assessment + "/release", TECH, "POST", {"kind": "risk_matrix", "release": False})
        check([])


if __name__=="__main__":
    unittest.main(verbosity=2)
