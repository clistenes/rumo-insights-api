"""T13 em contratos fictícios isolados, com limites por data local."""
import unittest
from datetime import datetime,timedelta
from zoneinfo import ZoneInfo

import capacidade_demo
from coleta_demo import ADMIN,BETA
from capacidade_demo import RUMO

class Encerramento(unittest.TestCase):
    expect=capacidade_demo.Capacity.expect
    setUp=capacidade_demo.Capacity.setUp
    cycle=capacidade_demo.Capacity.cycle

    def initialize(self):
        self.expect(204,self.capacity,RUMO,'POST',self.term)
        self.access=self.root+'/contract-access'
        self.today=datetime.now(ZoneInfo('America/Fortaleza')).date()
        self.assertEqual(self.expect(200,self.access,ADMIN)['access'],'active')
        self.expect(404,self.access,BETA)
        self.official=self.cycle(10)
        self.survey='Survey '+self.expect(200,self.official+'/open',ADMIN,'POST')['token']
        self.ticket=self.expect(201,self.root+'/portability',ADMIN,'POST',{'all':True})['id']

    def record(self,state,days,revision,**extra):
        value={'state':state,'effective':(self.today-timedelta(days=days)).isoformat(),
               'reason':'Ocorrência contratual fictícia','contract':self.term['id'],'revision':revision,**extra}
        self.expect(404,self.access,ADMIN,'POST',value)
        self.expect(204,self.access,RUMO,'POST',value)
        self.expect(409,self.access,RUMO,'POST',value)
        return self.expect(200,self.access,ADMIN)

    def test_encerramento_e_extensao(self):
        self.initialize()
        view=self.record('ended',15,0)
        self.assertEqual(view['access'],'expired')
        self.expect(404,self.root+'/cycles',ADMIN)
        self.expect(404,self.root+'/portability/'+self.ticket+'/archive',ADMIN)
        self.expect(404,'/survey',self.survey)
        self.assertEqual(self.record('ended',15,1,through=self.today.isoformat())['access'],'export')
        self.expect(200,self.root+'/cycles',ADMIN)
        self.expect(201,self.root+'/portability',ADMIN,'POST',{'all':True})
        self.expect(404,self.root+'/people',ADMIN,'POST',{'name':'Editar','email':'a@example.invalid'})
        self.expect(404,self.official+'/close',ADMIN,'POST')
        self.assertEqual(self.record('active',0,2)['access'],'active')
        self.expect(200,'/survey',self.survey)
        self.expect(201,self.root+'/people',ADMIN,'POST',{'name':'Contato após reativação'})

    def test_mora_e_regularizacao(self):
        self.initialize()
        self.assertEqual(self.record('arrears',15,0)['access'],'signed_only')
        self.expect(404,self.root+'/cycles',ADMIN)
        self.expect(404,'/survey',self.survey)
        self.expect(200,self.root+'/signed-documents',ADMIN)
        self.expect(404,self.root+'/signed-documents',BETA)
        self.assertEqual(self.record('active',10,1)['access'],'active')
        self.assertEqual(self.record('arrears',5,2)['access'],'read_only')
        self.expect(200,self.root+'/cycles',ADMIN)
        self.expect(404,self.official+'/close',ADMIN,'POST')
        self.assertEqual(self.record('active',4,3)['access'],'active')
        self.assertEqual(self.record('arrears',4,4)['access'],'warning')
        self.expect(200,'/survey',self.survey)
        self.expect(201,self.root+'/people',ADMIN,'POST',{'name':'Contato no aviso'})

if __name__=='__main__':
    unittest.main()
