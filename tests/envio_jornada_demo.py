"""Designação e resumo revisado saem pela caixa local com os destinatários escolhidos."""
import email
from email import policy
import time
import unittest
import uuid
from urllib.parse import urlencode
from urllib.request import urlopen

import capacidade_demo
from apuracao_demo import download
from coleta_demo import ADMIN,BETA,RH
from convite_documental_demo import mailbox


class EnvioJornada(unittest.TestCase):
    expect=capacidade_demo.Capacity.expect
    setUp=capacidade_demo.Capacity.setUp
    cycle=capacidade_demo.Capacity.cycle

    def test_destinatarios_e_original_revisado(self):
        def contact(label):
            address=uuid.uuid4().hex+'@example.test'
            person=self.expect(201,self.root+'/people',ADMIN,'POST',{'name':label,'email':address})
            return person['id'],address
        owner,address=contact('Contato institucional da atividade')
        committee,committee_address=contact('Pessoa do comitê')
        path=self.cycle(5)+'/journey'
        self.expect(204,path+'/start',ADMIN,'POST')
        task=self.expect(200,path,ADMIN)['next']
        self.expect(204,path+'/activities',ADMIN,'POST',{'activity':task['id'],'revision':0,'responsible':address,
            'due':'2027-02-17','status':'underway','note':'Encaminhamento fictício'})
        endpoint=path+'/mail'
        desk=endpoint+'?activity='+task['id']
        self.assertEqual([p['id'] for p in self.expect(200,desk,ADMIN)['contacts']],[owner])
        msg={'id':str(uuid.uuid4()),'activity':task['id'],'revision':1,'recipients':[owner]}
        for actor in [RH,BETA]:
            self.expect(404,desk,actor)
            self.expect(404,endpoint,actor,'POST',msg)
        self.expect(404,endpoint,ADMIN,'POST',{**msg,'recipients':[committee]})
        self.expect(409,endpoint,ADMIN,'POST',{**msg,'revision':0})
        self.expect(202,endpoint,ADMIN,'POST',msg)
        self.expect(202,endpoint,ADMIN,'POST',msg)
        self.expect(409,endpoint,ADMIN,'POST',{**msg,'recipients':[committee]})

        doc=self.expect(200,path+'/summary',ADMIN,'POST',{'id':str(uuid.uuid4())})
        send={'id':str(uuid.uuid4()),'summary':doc['id'],'reviewed':False,'recipients':[committee]}
        self.expect(400,endpoint,ADMIN,'POST',send)
        self.expect(404,endpoint,ADMIN,'POST',{**send,'reviewed':True,'summary':str(uuid.uuid4())})
        self.expect(202,endpoint,ADMIN,'POST',{**send,'reviewed':True})
        self.expect(202,endpoint,ADMIN,'POST',{**send,'reviewed':True})

        def received(target):
            for _ in range(65):
                messages=mailbox('search?'+urlencode({'query':'to:'+target}))['messages']
                if messages:
                    self.assertEqual(len(messages),1)
                    with urlopen('http://127.0.0.1:8025/api/v1/message/'+messages[0]['ID']+'/raw',timeout=5) as res:
                        return email.message_from_bytes(res.read(),policy=policy.default)
                time.sleep(.15)
            self.fail('A mensagem não chegou à caixa de teste.')
        design=received(address)
        self.assertIn(task['name'],design.get_content())
        self.assertIn('17/02/2027',design.get_content())
        self.assertIn('/#jornada/'+path.split('/')[-2]+'/'+task['id'],design.get_content())
        self.assertFalse(list(design.iter_attachments()))
        original=received(committee_address)
        attached=list(original.iter_attachments())
        self.assertEqual(len(attached),1)
        self.assertEqual(attached[0].get_content_type(),'application/pdf')
        self.assertEqual((200,attached[0].get_payload(decode=True)),download(path+'/summary/'+doc['id']+'/pdf',ADMIN))
        self.assertEqual([row['state'] for row in self.expect(200,desk,ADMIN)['history']],['delivered'])
        self.assertEqual([row['state'] for row in self.expect(200,endpoint,ADMIN)['history']],['delivered'])
        self.expect(401,path,'Bearer '+committee_address)

        # Simula o retorno do serviço com um envio persistido antes da alteração do contato.
        request=str(uuid.uuid4())
        cycle=path.split('/')[-2]
        capacidade_demo.sql(f"""
            BEGIN;
            INSERT INTO rumo.journey_mail_requests(cycle_id,id,organization_id,actor_id,summary_id,activity_revision,recipients)
              SELECT cycle_id,'{request}',organization_id,actor_id,summary_id,0,recipients FROM rumo.journey_mail_requests
              WHERE cycle_id='{cycle}' AND id='{send["id"]}';
            INSERT INTO rumo.journey_mail_deliveries(cycle_id,request_id,person_id,address)
              SELECT cycle_id,'{request}',person_id,address FROM rumo.journey_mail_deliveries
              WHERE cycle_id='{cycle}' AND request_id='{send["id"]}';
            UPDATE rumo.people SET email='alterado-{request}@example.test' WHERE id='{committee}';
            COMMIT;""",self.root.split('/')[-1])
        for _ in range(70):
            row=next(r for r in self.expect(200,endpoint,ADMIN)['history'] if r['id']==request)
            if row['state']=='cancelled':
                break
            time.sleep(.15)
        self.assertEqual(row['state'],'cancelled')
        self.assertEqual(len(mailbox('search?'+urlencode({'query':'to:'+committee_address}))['messages']),1)
        self.assertFalse(mailbox('search?'+urlencode({'query':'to:alterado-'+request+'@example.test'}))['messages'])


if __name__=='__main__':
    unittest.main()
