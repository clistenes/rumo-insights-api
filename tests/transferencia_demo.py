"""Mudança de carteira individual e autorizada pela empresa, preservando os originais."""
import hashlib
import uuid
import unittest

from apuracao_demo import download
from capacidade_demo import RUMO,sql
import carteira_parceira_demo
from carteira_parceira_demo import MANAGER,CONSULT,PARTNER,DESK,ACCOUNT
from coleta_demo import ADMIN,BETA
import plano_demo

class Transferencia(unittest.TestCase):
    expect=carteira_parceira_demo.Portfolio.expect
    cycle=plano_demo.Plano.cycle

    def test_pedido_formal_e_efeito_atomico(self):
        client=self.expect(201,DESK,MANAGER,'POST',{'partner':PARTNER,'name':'Transferência privada '+uuid.uuid4().hex[:8],'whiteLabel':True})
        org=client['id'];root='/organizations/'+org
        sql("""INSERT INTO rumo.access_grants(organization_id,account_id,role_code)
            VALUES(:'org','30000000-0000-4000-8000-000000000002','client_admin');""",org)
        self.addCleanup(sql,"UPDATE rumo.access_grants SET revoked_at=now() WHERE organization_id=:'org' AND revoked_at IS NULL;",org)
        self.expect(204,DESK+'/'+client['assignment'],MANAGER,'POST',{'revision':0,'account':ACCOUNT,'mode':'read','reason':'Leitura atribuída pela empresa.'})
        cy=self.cycle('Histórico da transferência',collection=root+'/cycles',owner=ADMIN)
        self.expect(204,cy+'/documents/pathway',ADMIN,'POST',{'pathway':'pgr','revision':0})
        doc=str(uuid.uuid4())
        self.expect(204,cy+'/documents/aep',ADMIN,'POST',{'id':doc,'title':'AEP existente','pathwayRevision':1,'file':{'name':'original.txt','data':'QUVQ'}})
        self.expect(200,root+'/cycles',CONSULT)
        self.expect(404,root,RUMO)
        desk=root+'/transfers'
        incoming='/portfolio/transfers'
        form={'id':str(uuid.uuid4()),'previous':[client['assignment']],'basis':'Pedido formal fictício da empresa e referência contratual.',
              'file':{'name':'autorização.txt','data':'QXV0b3JpemFjYW8='}}
        self.expect(404,desk,MANAGER,'POST',form)
        self.expect(404,desk,BETA,'POST',form)
        self.expect(404,desk,RUMO,'POST',form)
        self.expect(204,desk,ADMIN,'POST',form)
        self.expect(204,desk,ADMIN,'POST',form)
        path=incoming+'/'+form['id']
        request=next(x for x in self.expect(200,incoming,RUMO) if x['id']==form['id'])
        self.assertEqual(request['sha256'],hashlib.sha256(b'Autorizacao').hexdigest())
        self.assertEqual(download(path+'/authorization',RUMO),(200,b'Autorizacao'))
        self.assertEqual(download(path+'/authorization',CONSULT)[0],404)
        self.assertNotIn(form['id'],str(self.expect(200,incoming,MANAGER)))
        self.expect(200,root+'/cycles',CONSULT)
        decision={'decision':'completed','reason':'Conferida a autorização e o contrato fictícios.'}
        for actor in (ADMIN,MANAGER,BETA,CONSULT):
            self.expect(404,path+'/decision',actor,'POST',decision)
        self.expect(204,path+'/decision',RUMO,'POST',decision)
        self.expect(204,path+'/decision',RUMO,'POST',decision)
        self.expect(200,root,RUMO)
        self.expect(404,root+'/cycles',CONSULT)
        self.expect(404,root,MANAGER)
        self.assertEqual(download(cy+'/documents/'+doc+'/original',ADMIN),(200,b'AEP'))
        self.assertEqual(self.expect(200,desk,ADMIN)['current'],[])
        self.expect(409,'/portfolio',RUMO,'POST',{'clientId':org,'partnerId':PARTNER})
        # Same tenant and cycle return to the partner only after a second formal decision.
        again={**form,'id':str(uuid.uuid4()),'previous':[],'destination':PARTNER,'whiteLabel':True}
        self.expect(204,desk,ADMIN,'POST',again)
        path=incoming+'/'+again['id']
        self.assertNotIn(again['id'],str(self.expect(200,incoming,RUMO)))
        self.expect(204,path+'/decision',ADMIN,'POST',{'decision':'cancelled','reason':'Correção da autorização.'})
        self.expect(409,path+'/decision',MANAGER,'POST',decision)
        again['id']=str(uuid.uuid4())
        self.expect(204,desk,ADMIN,'POST',again)
        self.expect(204,incoming+'/'+again['id']+'/decision',MANAGER,'POST',decision)
        self.expect(404,root,RUMO)
        self.expect(404,root+'/cycles',CONSULT)
        current,=self.expect(200,desk,ADMIN)['current']
        self.assertNotEqual(current['id'],client['assignment'])
        self.expect(204,DESK+'/'+current['id'],MANAGER,'POST',{'revision':0,'account':ACCOUNT,'mode':'read','reason':'Nova designação.'})
        self.expect(200,root+'/cycles',CONSULT)
        self.assertEqual(download(cy+'/documents/'+doc+'/original',ADMIN),(200,b'AEP'))

if __name__=='__main__':
    unittest.main()
