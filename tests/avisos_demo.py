"""Preferências, prazos contratuais e entrega no Mailpit sem criar conta."""
import subprocess
import time
import unittest
import uuid
from datetime import datetime,timedelta
from urllib.parse import urlencode
from zoneinfo import ZoneInfo

import capacidade_demo
from capacidade_demo import RUMO,sql
from coleta_demo import ADMIN,BETA
from convite_documental_demo import mailbox

class Avisos(unittest.TestCase):
    setUp=capacidade_demo.Capacity.setUp
    expect=capacidade_demo.Capacity.expect
    cycle=capacidade_demo.Capacity.cycle

    def mails(self,addr):
        return mailbox('search?'+urlencode({'query':'to:'+addr}))['messages']

    def test_destinatario_sem_conta_e_prioridades(self):
        self.expect(204,self.capacity,RUMO,'POST',self.term)
        addr='aviso-'+uuid.uuid4().hex+'@example.test'
        person=self.expect(201,self.root+'/people',ADMIN,'POST',{'name':'Contato sem login','email':addr})
        path=self.root+'/notifications'
        view=self.expect(200,path,ADMIN)
        self.assertFalse(next(p for p in view['people'] if p['id']==person['id'])['account'])
        rule={'recipients':[person['id']],'internal':True,'email':True,'cadence':'event','revision':0}
        self.expect(404,path+'/contract',BETA,'POST',rule)
        self.expect(409,path+'/critico',ADMIN,'POST',{**rule,'internal':False})
        self.expect(409,path+'/contract',ADMIN,'POST',{**rule,'cadence':'weekly'})
        self.expect(404,path+'/contract',ADMIN,'POST',{**rule,'recipients':['20000000-0000-4000-8000-000000000003']})
        self.expect(204,path+'/contract',ADMIN,'POST',rule)
        self.expect(409,path+'/contract',ADMIN,'POST',rule)
        today=datetime.now(ZoneInfo('America/Fortaleza')).date()
        self.expect(204,self.root+'/contract-access',RUMO,'POST',{'state':'ended','revision':0,'contract':self.term['id'],
            'effective':(today-timedelta(days=10)).isoformat(),'reason':'Prazo fictício T13'})
        for _ in range(90):
            messages=self.mails(addr)
            if len(messages)>=2:break
            time.sleep(.2)
        self.assertEqual(len(messages),2)
        texts=[mailbox('message/'+m['ID'])['Text'] for m in messages]
        self.assertTrue(any('cinco dias' in m for m in texts),texts)
        self.assertTrue(any('Encerramento contratual registrado' in m for m in texts),texts)
        self.assertFalse(any('/v1/' in m or 'token' in m for m in texts))
        self.expect(401,self.root+'/cycles','Bearer '+addr)
        self.assertFalse(next(p for p in self.expect(200,path,ADMIN)['people'] if p['id']==person['id'])['account'])

    def test_resumo_e_preferencia_antes_do_envio(self):
        org=self.root.split('/')[2]
        addr='resumo-'+uuid.uuid4().hex+'@example.test'
        p=self.expect(201,self.root+'/people',ADMIN,'POST',{'name':'Resumo da gestão','email':addr})
        rule={'recipients':[p['id']],'internal':False,'email':True,'cadence':'weekly','revision':0}
        self.expect(204,self.root+'/notifications/coleta',ADMIN,'POST',rule)
        for _ in range(2):
            cycle=self.cycle(5)
            self.expect(200,cycle+'/open',ADMIN,'POST')
            self.expect(200,cycle+'/close',ADMIN,'POST')
        self.assertEqual(self.mails(addr),[])
        # Advance this tenant's pending digest instead of the machine clock.
        sql("""UPDATE rumo.notice_deliveries SET due_at=date_trunc('day',now())
               WHERE organization_id=:'org' AND channel='email';""",org)
        for _ in range(65):
            hits=self.mails(addr)
            if hits:break
            time.sleep(.2)
        self.assertEqual(len(hits),1)
        body=mailbox('message/'+hits[0]['ID'])['Text']
        self.assertEqual(body.count('Uma coleta oficial'),2)
        cycle=self.cycle(5)
        self.expect(200,cycle+'/open',ADMIN,'POST')
        self.expect(200,cycle+'/close',ADMIN,'POST')
        self.expect(204,self.root+'/notifications/coleta',ADMIN,'POST',{**rule,'email':False,'revision':1})
        sql("""UPDATE rumo.notice_deliveries SET due_at=statement_timestamp()-interval '1 day'
            WHERE organization_id=:'org' AND channel='email' AND delivered_at IS NULL;""",org)
        for _ in range(60):
            try:
                sql("""SELECT 1/(EXISTS(SELECT FROM rumo.notice_deliveries WHERE organization_id=:'org'
                    AND cancelled_at IS NOT NULL))::integer;""",org)
                break
            except subprocess.CalledProcessError:time.sleep(.25)
        else:self.fail('Envio pendente não foi cancelado.')
        self.assertEqual(len(self.mails(addr)),1)

if __name__=='__main__':
    unittest.main()
