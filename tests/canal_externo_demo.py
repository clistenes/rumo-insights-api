"""DEN-01. Somente o endereço externo é apresentado aos perfis autorizados."""
import unittest
import uuid
from datetime import date,timedelta
import capacidade_demo
from capacidade_demo import RUMO
from coleta_demo import ADMIN,BETA,RH

class CanalExterno(unittest.TestCase):
    expect=capacidade_demo.Capacity.expect
    setUp=capacidade_demo.Capacity.setUp
    cycle=capacidade_demo.Capacity.cycle

    def test_contratacao_e_canal_da_empresa(self):
        path=self.root+'/channel'
        cy=self.cycle(8)
        auth='Survey '+self.expect(200,cy+'/open',ADMIN,'POST')['token']
        self.assertIsNone(self.expect(200,'/survey',auth)['supportChannel'])
        cfg={'enabled':True,'service':'provider','label':'Canal externo fictício','url':'https://apoio.example.invalid/empresa',
             'revision':0,'entitlement':1}
        self.expect(404,path,ADMIN,'POST',cfg)
        term={'enabled':True,'reference':'Aditivo DEN-01','starts':(date.today()-timedelta(days=2)).isoformat(),
              'ends':(date.today()+timedelta(days=2)).isoformat(),'revision':0}
        self.expect(404,path+'/terms',ADMIN,'POST',term)
        self.expect(204,path+'/terms',RUMO,'POST',term)
        for actor in (BETA,RH,RUMO):
            self.expect(404,path,actor,'POST',cfg)
        for url in ('http://apoio.example.invalid','https://user:senha@apoio.example.invalid','javascript:void(0)'):
            self.expect(400,path,ADMIN,'POST',{**cfg,'url':url})
        self.expect(204,path,ADMIN,'POST',cfg)
        self.assertEqual(self.expect(200,'/survey',auth)['supportChannel'],
                         {k:cfg[k] for k in ('service','label','url')})
        instrument=self.expect(200,'/survey',auth)['instrument']
        answers={q['id']:0 for q in instrument['itens']}
        answers['1B']=1
        for _ in range(5):
            self.expect(204,'/survey/submissions',auth,'POST',{'key':str(uuid.uuid4()),'answers':answers,'consent':True})
        self.expect(200,cy+'/close',ADMIN,'POST')
        view=self.expect(200,cy+'/assessment',ADMIN)
        self.assertTrue(view['actions'])
        self.assertEqual(view['supportChannel']['url'],cfg['url'])
        self.expect(204,path+'/terms',RUMO,'POST',{**term,'revision':1,'enabled':False})
        self.assertNotIn('supportChannel',self.expect(200,cy+'/assessment',ADMIN))
        self.expect(404,path,BETA)
        self.assertIsNone(self.expect(200,path,RUMO)['channel'])

if __name__=='__main__':
    unittest.main()
