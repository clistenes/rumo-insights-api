"""Carteira privada, escopo individual e revogação na mesma sessão."""
import unittest
import uuid
from datetime import datetime,timedelta,timezone
from apuracao_demo import download
from capacidade_demo import RUMO,sql
from coleta_demo import ADMIN,BETA,http

MANAGER='Bearer rumo-demo-gestor-parceira'
CONSULT='Bearer rumo-demo-consultor'
DIRECTORY='Bearer rumo-demo-parceira'
PARTNER='10000000-0000-4000-8000-000000000004'
ACCOUNT='30000000-0000-4000-8000-000000000013'
DESK='/partner/portfolio'


class Portfolio(unittest.TestCase):
    def expect(self,status,*args):
        code,data=http(*args)
        self.assertEqual(code,status,data if code!=status else '')
        return data

    def test_marca_designacao_edicao_retirada(self):
        for auth in (RUMO,CONSULT,BETA,DIRECTORY):
            self.expect(404,DESK,auth)
        name='Carteira sigilosa '+uuid.uuid4().hex[:8]
        client=self.expect(201,DESK,MANAGER,'POST',{'partner':PARTNER,'name':name,'document':'Demonstração','whiteLabel':True})
        org=client['id'];root='/organizations/'+org;edge=DESK+'/'+client['assignment']
        def seat(mode,rev):
            return {'account':ACCOUNT,'mode':mode,'revision':rev,'reason':'Conferência A1.'}
        def brand(wl,rev):
            return {'whiteLabel':wl,'revision':rev,'reason':'Conferência de visibilidade por marca.'}
        self.expect(404,root,RUMO)
        self.assertNotIn(name,str(self.expect(200,'/organizations',RUMO)))
        self.expect(404,root+'/modules',CONSULT)
        self.expect(404,root,DIRECTORY)
        self.expect(404,edge,RUMO,'POST',seat('edit',0))
        self.expect(204,edge,MANAGER,'POST',brand(False,0))
        self.assertEqual(self.expect(200,root,RUMO)['name'],name)
        self.expect(404,root+'/cycles',RUMO)
        editor='/commercial/modules'
        initial=self.expect(200,editor,RUMO)
        previous=initial['published'][0]['revision']
        def restore():
            current=self.expect(200,editor,RUMO)['revision']
            self.expect(204,editor,RUMO,'POST',{'revision':current,'operation':'restore','restore':previous})
        rules={**initial['rules'],'notas':{'company':org,'label':name}}
        self.expect(204,editor,RUMO,'POST',{'operation':'draft','revision':initial['revision'],'rules':rules})
        self.addCleanup(restore)
        self.expect(204,edge,MANAGER,'POST',brand(True,1))
        masked=self.expect(200,editor,RUMO)
        self.assertNotIn(org,str(masked))
        self.assertNotIn(name,str(masked))
        self.expect(204,editor,RUMO,'POST',{'revision':masked['revision'],'operation':'draft','rules':masked['rules']})
        rev=masked['revision']+1
        self.expect(204,editor,RUMO,'POST',{'revision':rev,'operation':'publish'})
        self.assertEqual(next(m for m in self.expect(200,root+'/modules',MANAGER) if m['code']=='notas')['label'],name)
        self.expect(404,root,RUMO)
        self.expect(204,edge,MANAGER,'POST',seat('read',0))
        self.assertEqual(self.expect(200,root,CONSULT)['name'],name)
        self.expect(404,root+'/people',CONSULT)
        self.expect(409,edge,MANAGER,'POST',seat('edit',0))
        sql("""INSERT INTO rumo.access_grants(organization_id,account_id,role_code)
               VALUES(:'org','30000000-0000-4000-8000-000000000002','client_admin');""", org)
        self.addCleanup(sql,"UPDATE rumo.access_grants SET revoked_at=clock_timestamp() WHERE organization_id=:'org' AND revoked_at IS NULL;",org)
        cycle=self.expect(201,root+'/cycles',ADMIN,'POST',{'name':'Ciclo técnico','purpose':'Fictício','matrixSize':4,'eligible':5,
            'deadline':(datetime.now(timezone.utc)+timedelta(days=1)).isoformat()})['id']
        path=root+'/cycles/'+cycle
        self.assertIn(cycle,[c['id'] for c in self.expect(200,root+'/cycles',CONSULT)])
        self.expect(404,path+'/open',CONSULT,'POST')
        token='Survey '+self.expect(200,path+'/open',ADMIN,'POST')['token']
        questions=self.expect(200,'/survey',token)['instrument']['itens']
        answers={q['id']:0 for q in questions}
        answers.update({str(i):4 for i in range(20,24)})
        for _ in range(5):
            self.expect(204,'/survey/submissions',token,'POST',{'key':str(uuid.uuid4()),'consent':True,'answers':answers})
        self.expect(200,path+'/close',ADMIN,'POST')
        self.expect(200,path+'/plan',CONSULT)
        self.assertNotIn('scopes',self.expect(200,path+'/assessment',CONSULT))
        self.expect(204,edge,MANAGER,'POST',seat('edit',1))
        view=self.expect(200,path+'/assessment',CONSULT)
        self.assertTrue(view['partnerEditor'])
        risk=view['scopes'][0]['risks'][0]
        fields={k:'A1 fictício '+k for k in ('source','activities','circumstances','groups','controls','evidence','harm')}
        body={'fields':fields,'hazard':risk['name'],'sector':'','revision':0}
        self.expect(204,path+'/assessment/inventory',CONSULT,'POST',body)
        self.assertIn(fields['evidence'],download(path+'/assessment/export/tecnico',CONSULT)[1].decode())
        self.expect(404,path+'/assessment/release',CONSULT,'POST',{'kind':'risk_matrix','release':True})
        self.expect(404,path+'/documents',CONSULT)
        self.expect(404,path+'/documents',MANAGER)
        self.expect(204,edge,MANAGER,'POST',seat('read',2))
        self.expect(404,path+'/assessment/inventory',CONSULT,'POST',{**body,'revision':1})
        self.expect(204,edge,MANAGER,'POST',seat('revoked',3))
        for p in (root,root+'/modules',root+'/cycles',path+'/assessment',path+'/plan',path+'/journey'):
            self.expect(404,p,CONSULT)
        self.assertEqual(download(path+'/assessment/export/tecnico',CONSULT)[0],404)
        self.assertNotIn(org,str(self.expect(200,'/organizations',CONSULT)))

if __name__=='__main__':
    unittest.main(verbosity=2)
