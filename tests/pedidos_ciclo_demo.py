"""Atendimento de novo ciclo com a identidade comercial apropriada à carteira."""
import json
import time
import unittest
import uuid
from urllib.parse import urlencode

from capacidade_demo import RUMO,sql
import carteira_parceira_demo
from carteira_parceira_demo import MANAGER,CONSULT,PARTNER
from coleta_demo import ADMIN,BETA
from convite_documental_demo import mailbox


class Pedidos(unittest.TestCase):
    expect=carteira_parceira_demo.Portfolio.expect

    def test_pedido_privado_e_atendimento_direto(self):
        commercial='/commercial/cycle-requests'
        name='Cliente reservada '+uuid.uuid4().hex
        client=self.expect(201,'/partner/portfolio',MANAGER,'POST',{'partner':PARTNER,'name':name,'whiteLabel':True})
        org=client['id']
        sql("INSERT INTO rumo.access_grants(organization_id,account_id,role_code) VALUES(:'org','30000000-0000-4000-8000-000000000002','client_admin')",org)
        self.addCleanup(sql,"UPDATE rumo.access_grants SET revoked_at=clock_timestamp() WHERE organization_id=:'org' AND revoked_at IS NULL",org)
        path='/organizations/'+org+'/cycle-requests'
        msg={'id':str(uuid.uuid4()),'assignment':client['assignment']}
        self.expect(404,path,CONSULT)
        self.expect(404,path,BETA,'POST',msg)
        self.expect(404,path,ADMIN,'POST',{**msg,'assignment':None})
        self.expect(404,commercial,MANAGER)
        self.expect(202,path,ADMIN,'POST',msg)
        self.expect(202,path,ADMIN,'POST',msg)
        self.assertEqual(len(self.expect(200,path,MANAGER)['requests']),1)
        rows=self.expect(200,commercial,RUMO)
        entry=next(r for r in rows if r['id']==msg['id'])
        self.assertTrue(entry['partner'])
        self.assertEqual(entry['origin'],'Consultoria Horizonte')
        self.assertFalse(any(secret in json.dumps(entry) for secret in [name,org,client['assignment']]))
        self.expect(404,commercial+'/'+msg['id']+'/receive',MANAGER,'POST')
        self.expect(204,commercial+'/'+msg['id']+'/receive',RUMO,'POST')
        self.expect(204,commercial+'/'+msg['id']+'/receive',RUMO,'POST')
        self.expect(409,path+'/'+msg['id']+'/withdraw',ADMIN,'POST')
        self.assertEqual(self.expect(200,path,MANAGER)['requests'][0]['state'],'received')
        for actor,mail,expected in [(RUMO,'rumo@example.invalid','Consultoria Horizonte'),(MANAGER,'gestao-horizonte@example.invalid',name)]:
            for _ in range(85):
                notices=[n for n in self.expect(200,'/me/notifications/inbox',actor) if msg['id'] in n['message']]
                matches=mailbox('search?'+urlencode({'query':'to:'+mail+' '+msg['id']}))['messages']
                if notices and matches: break
                time.sleep(.15)
            self.assertEqual(len(matches),1)
            words=mailbox('message/'+matches[0]['ID'])['Text']
            self.assertIn(expected,words)
            self.assertIn(expected,notices[0]['message'])
            if actor==RUMO:
                self.assertNotIn(name,words)
                self.assertNotIn(org,words)
        direct='/organizations/10000000-0000-4000-8000-000000000003/cycle-requests'
        second={'id':str(uuid.uuid4())}
        self.assertEqual(self.expect(200,direct,BETA)['assignments'],[])
        self.expect(202,direct,BETA,'POST',second)
        self.expect(204,direct+'/'+second['id']+'/withdraw',BETA,'POST')
        row=next(r for r in self.expect(200,commercial,RUMO) if r['id']==second['id'])
        self.assertEqual((row['origin'],row['state'],row['partner']),('Empresa Beta','withdrawn',False))
        self.expect(409,commercial+'/'+second['id']+'/receive',RUMO,'POST')


if __name__=='__main__':
    unittest.main()
