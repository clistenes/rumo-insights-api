"""O nome do método depende da contratação e fica congelado no PDF emitido."""
import subprocess
import unittest
import uuid
from datetime import datetime,timedelta
from zoneinfo import ZoneInfo

import capacidade_demo
from capacidade_demo import RUMO,sql
from carteira_parceira_demo import MANAGER
from coleta_demo import ADMIN,BETA
from apuracao_demo import download

class Farol(unittest.TestCase):
    expect=capacidade_demo.Capacity.expect

    def test_marca_propria_vigencia_e_emissao(self):
        root='/commercial/method-brand'
        partner=self.expect(201,'/organizations',RUMO,'POST',{'kind':'partner','name':'Parceira FAROL '+uuid.uuid4().hex[:8]})['id']
        manager='30000000-0000-4000-8000-000000000012'
        def grant(org,account,role):
            sql(f"INSERT INTO rumo.access_grants(organization_id,account_id,role_code) VALUES(:'org','{account}','{role}')",org)
            self.addCleanup(sql,f"UPDATE rumo.access_grants SET revoked_at=clock_timestamp() WHERE organization_id=:'org' AND account_id='{account}' AND revoked_at IS NULL",org)
        grant(partner,manager,'partner_admin')
        client=self.expect(201,'/partner/portfolio',MANAGER,'POST',{'partner':partner,'name':'Cliente FAROL '+uuid.uuid4().hex[:8],'whiteLabel':True})
        org=client['id']
        grant(org,'30000000-0000-4000-8000-000000000002','client_admin')
        companies=self.expect(200,root,RUMO)
        self.assertIn(partner,[v['id'] for v in companies])
        self.assertNotIn(org,[v['id'] for v in companies])
        for role in [ADMIN,BETA,MANAGER,'Bearer rumo-demo-comercial']:
            self.expect(404,root,role)
        now=datetime.now(ZoneInfo('America/Fortaleza')).date()
        term={'reference':'Contrato fictício','starts':now.isoformat(),'ends':(now+timedelta(days=100)).isoformat(),
              'revision':0,'showPrivate':False,'showRumo':True}
        self.expect(404,root+'/'+org,RUMO,'POST',term)
        self.expect(404,root+'/'+partner,MANAGER,'POST',term)
        self.expect(204,root+'/'+partner,RUMO,'POST',term)
        cy='/organizations/'+org+'/cycles'
        ident=self.expect(201,cy,ADMIN,'POST',{'name':'Jornada de demonstração','purpose':'Programa fictício','eligible':10,'matrixSize':4,
            'deadline':(datetime.now(ZoneInfo('America/Fortaleza'))+timedelta(days=1)).isoformat()})['id']
        journey=cy+'/'+ident+'/journey'
        self.expect(204,journey+'/start',ADMIN,'POST')
        before=self.expect(200,journey,ADMIN)
        self.assertFalse(before['showFarol'])
        self.expect(409,root+'/'+partner,RUMO,'POST',term)
        self.expect(204,root+'/'+partner,RUMO,'POST',{**term,'revision':1,'showPrivate':True})
        self.assertTrue(self.expect(200,journey,ADMIN)['showFarol'])
        doc=self.expect(200,journey+'/summary',ADMIN,'POST',{'id':str(uuid.uuid4())})
        self.assertTrue(doc['showFarol'])
        pdf=journey+'/summary/'+doc['id']+'/pdf'
        code,original=download(pdf,ADMIN)
        self.assertEqual(code,200)
        words=subprocess.run(['pdftotext','-','-'],input=original,capture_output=True,check=True).stdout.decode()
        self.assertIn('Método FAROL',words)
        self.expect(204,root+'/'+partner,RUMO,'POST',{**term,'revision':2,'starts':(now+timedelta(days=2)).isoformat()})
        self.assertTrue(self.expect(200,journey,ADMIN)['showFarol'])
        self.expect(204,root+'/'+partner,RUMO,'POST',{**term,'revision':3})
        after=self.expect(200,journey,ADMIN)
        self.assertFalse(after['showFarol'])
        self.assertEqual(before['stages'],after['stages'])
        self.assertEqual(download(pdf,ADMIN),(200,original))


if __name__=='__main__':
    unittest.main()
