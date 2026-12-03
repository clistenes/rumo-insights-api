"""Proposta assistida guarda a versão de cada item e o desconto combinado."""
import concurrent.futures
from datetime import datetime,timedelta
import unittest
import uuid
from zoneinfo import ZoneInfo

import capacidade_demo
from capacidade_demo import RUMO,sql
from carteira_parceira_demo import MANAGER,PARTNER
from coleta_demo import ADMIN,BETA,http


class Propostas(unittest.TestCase):
    expect=capacidade_demo.Capacity.expect

    def test_composicao_decisao_e_sigilo(self):
        now=datetime.now(ZoneInfo('America/Fortaleza')).date()
        client=self.expect(201,'/partner/portfolio',MANAGER,'POST',{'partner':PARTNER,'name':'Cliente de proposta privada '+uuid.uuid4().hex[:8],'whiteLabel':True})
        org=client['id'];desk='/organizations/'+org+'/quotes'
        sql("INSERT INTO rumo.access_grants(organization_id,account_id,role_code) VALUES(:'org','30000000-0000-4000-8000-000000000002','client_admin')",org)
        self.addCleanup(sql,"UPDATE rumo.access_grants SET revoked_at=clock_timestamp() WHERE organization_id=:'org' AND revoked_at IS NULL",org)
        seller=self.expect(200,'/commercial/sellers',MANAGER)[0]['id']
        catalog='/commercial/sellers/'+seller+'/offers'
        named={'id':str(uuid.uuid4()),'revision':0,'label':'Serviço local '+uuid.uuid4().hex[:8],'description':'Teste de condições.',
               'kind':'service','unit':'service','cents':4517,'starts':now.isoformat(),'available':True}
        open_price={**named,'id':str(uuid.uuid4()),'cents':None}
        for item in [named,open_price]:self.expect(204,catalog,MANAGER,'POST',item)
        l1={'offer':named['id'],'revision':1,'quantity':3,'cents':4517,'discount':551}
        l2={'offer':open_price['id'],'revision':1,'quantity':1,'cents':23000,'discount':1000}
        quote={'id':str(uuid.uuid4()),'seller':seller,'reference':'Proposta fictícia','valid':(now+timedelta(days=2)).isoformat(),'lines':[l1,l2]}
        for other in [RUMO,BETA]:
            self.expect(404,desk,other)
            self.expect(404,desk,other,'POST',quote)
        self.assertEqual(self.expect(200,desk,ADMIN)['offers'],[])
        self.expect(404,desk,ADMIN,'POST',quote)
        self.expect(409,desk,MANAGER,'POST',{**quote,'lines':[l1,{**l2,'offer':str(uuid.uuid4())}]})
        self.assertFalse(self.expect(200,desk,MANAGER)['quotes'])
        self.expect(400,desk,MANAGER,'POST',{**quote,'lines':[l1,{**l2,'discount':23001}]})
        self.expect(409,desk,MANAGER,'POST',{**quote,'lines':[{**l1,'cents':4515}]})
        self.expect(409,desk,MANAGER,'POST',{**quote,'valid':(now-timedelta(days=1)).isoformat()})
        self.expect(201,desk,MANAGER,'POST',quote)
        self.expect(201,desk,MANAGER,'POST',quote)
        self.expect(409,desk,MANAGER,'POST',{**quote,'lines':[l2]})
        self.expect(204,catalog,MANAGER,'POST',{**named,'revision':1,'label':'Nova descrição','cents':6500})
        row=self.expect(200,desk,ADMIN)['quotes'][0]
        self.assertEqual([l['total'] for l in row['lines']],[13000,22000])
        self.assertEqual(row['lines'][0]['label'],named['label'])
        self.assertEqual(row['lines'][0]['revision'],1)
        path=desk+'/'+quote['id']
        self.expect(404,path,MANAGER,'POST',{'state':'accepted'})
        self.expect(404,path,ADMIN,'POST',{'state':'withdrawn'})
        with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
            out=list(pool.map(lambda v:http(path,ADMIN,'POST',{'state':v})[0],['accepted','declined']))
        self.assertCountEqual(out,[204,409])
        decided=self.expect(200,desk,MANAGER)['quotes'][0]
        self.assertIn(decided['state'],['accepted','declined'])
        self.assertFalse(decided['canDecide'])
        self.expect(204,path,ADMIN,'POST',{'state':decided['state']})
        self.expect(409,path,MANAGER,'POST',{'state':'withdrawn'})
        self.assertEqual(self.expect(200,'/organizations/'+org+'/cycles',ADMIN),[])


if __name__=='__main__':
    unittest.main()
