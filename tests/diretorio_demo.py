"""A1 e T32. Totais e pesquisa por perfil em um conjunto próprio de empresas fictícias."""
import unittest
import uuid
from datetime import datetime,timedelta,timezone
from urllib.parse import urlencode
from apuracao_demo import TECH
from capacidade_demo import PLAN,RUMO,sql
from carteira_parceira_demo import MANAGER,CONSULT,ACCOUNT,PARTNER
from coleta_demo import ADMIN,BETA,http

COMM='Bearer rumo-demo-comercial'
SUPPORT='Bearer rumo-demo-suporte'
METHOD='Bearer rumo-demo-method'


class Diretorio(unittest.TestCase):
    def expect(self,status,*args):
        code,data=http(*args)
        self.assertEqual(code,status,data if code!=status else '')
        return data

    def get(self,actor,**filters):
        return self.expect(200,'/directory?'+urlencode(filters),actor)

    def grants(self,org,values):
        sql("INSERT INTO rumo.access_grants(organization_id,account_id,role_code) VALUES "+','.join(
            "(:'org','30000000-0000-4000-8000-"+f'{account:012d}'+"','"+role+"')" for account,role in values)+';',org)
        self.addCleanup(sql,"UPDATE rumo.access_grants SET revoked_at=clock_timestamp() WHERE organization_id=:'org' AND revoked_at IS NULL;",org)

    def response(self,org,owner):
        root='/organizations/'+org+'/cycles'
        body={'name':'Coleta oficial da carteira','eligible':10,'purpose':'Conferência A1','matrixSize':4,
              'deadline':(datetime.now(timezone.utc)+timedelta(days=1)).isoformat()}
        cycle=root+'/'+self.expect(201,root,owner,'POST',body)['id']
        for opening in ['test','open']:
            auth='Survey '+self.expect(200,cycle+'/'+opening,owner,'POST')['token']
            qs=self.expect(200,'/survey',auth)['instrument']['itens']
            self.expect(204,'/survey/submissions',auth,'POST',{'key':str(uuid.uuid4()),'answers':{q['id']:0 for q in qs},'consent':True})
        self.expect(200,cycle+'/close',owner,'POST')

    def test_sete_perfis_busca_marca_e_paginacao(self):
        marker=uuid.uuid4().hex[:12]
        digits=f'{uuid.uuid4().int % 10**8:08d}'
        document=digits[:2]+'.'+digits[2:5]+'.'+digits[5:]+'/0000-00'
        prefix='Avaliação '+marker
        search='avaliacao '+marker.upper()
        baseline=self.get(COMM)['protected']
        direct=self.expect(201,'/organizations',RUMO,'POST',{'kind':'client','name':prefix+' Direta'})['id']
        private=self.expect(201,'/partner/portfolio',MANAGER,'POST',{'name':prefix+' Marca','document':document,
            'partner':PARTNER,'whiteLabel':True})
        org=private['id'];seat='/partner/portfolio/'+private['assignment']
        self.grants(direct,[(3,'client_admin'),(6,'cycle_reviewer'),(15,'support_directory'),(11,'method_directory')])
        self.grants(org,[(2,'client_admin')])
        self.expect(204,seat,MANAGER,'POST',{'account':ACCOUNT,'revision':0,'mode':'read','reason':'Conferir a própria carteira.'})
        self.addCleanup(self.expect,204,seat,MANAGER,'POST',{'account':ACCOUNT,'revision':1,'mode':'revoked','reason':'Encerrar o aceite.'})
        today=datetime.now(timezone.utc).date()
        self.expect(204,'/organizations/'+direct+'/capacity',COMM,'POST',{'id':str(uuid.uuid4()),'reference':'Assinatura A1','plan':PLAN,'revision':0,
            'basis':'headcount','limit':10,'registered':10,'starts':str(today-timedelta(days=1)),'ends':str(today+timedelta(days=2)),
            'overage':'prepurchase','reason':'Aceite de assinatura.'})
        self.response(direct,BETA)
        self.response(org,ADMIN)
        for actor,expected,completed,subscriptions in [
            (RUMO,direct,1,1),(TECH,direct,1,None),(COMM,direct,None,1),(SUPPORT,direct,None,None),
            (METHOD,direct,None,None),(CONSULT,org,1,None),(BETA,direct,1,1)
        ]:
            with self.subTest(actor=actor):
                view=self.get(actor,q=search,state='closed')
                self.assertEqual(view['total'],1)
                self.assertEqual([i['id'] for i in view['items']],[expected])
                self.assertEqual(view['completed'],completed)
                self.assertEqual(view['activeSubscriptions'],subscriptions)
                self.assertEqual(view['protected'],0)
        self.assertEqual(self.get(COMM)['protected'],baseline+1)
        self.assertEqual(self.get(COMM,q=org)['companies'],0)
        self.assertNotIn(org,str(self.get(RUMO,q=prefix)))
        self.expect(404,'/organizations/'+org,COMM)
        self.expect(404,'/organizations/'+direct+'/cycles',COMM)
        self.expect(404,'/organizations/'+direct+'/people',SUPPORT)
        self.expect(204,seat,MANAGER,'POST',{'whiteLabel':False,'revision':0,'reason':'Validar os campos permitidos da marca Rumo.'})
        self.assertEqual(self.get(COMM)['protected'],baseline)
        pages=[self.get(RUMO,q=search,size=1,page=n,sort='name_desc') for n in (1,2)]
        self.assertEqual([p['total'] for p in pages],[2,2])
        self.assertEqual([p['items'][0]['id'] for p in pages],[org,direct])
        self.assertEqual(set(pages[0]['items'][0]),{'id','name','kind','state','document'})
        self.assertEqual(self.get(COMM,q=search,kind='partner')['partners'],1)
        self.assertEqual(self.get(COMM,q=digits+'000000',kind='partner')['items'][0]['document'],document)
        self.expect(400,'/directory?size=101',COMM)
        self.expect(400,'/directory?page=0',COMM)

if __name__=='__main__':
    unittest.main(verbosity=2)
