"""RH acompanha apenas a adesão oficial autorizada, inclusive após revogação."""
import csv
import io
import uuid
import unittest
import plano_demo
from apuracao_demo import download
from coleta_demo import ADMIN,ALFA,BETA,RH,MONITOR

class Adesao(unittest.TestCase):
    expect=plano_demo.Plano.expect
    cycle=plano_demo.Plano.cycle

    def test_adesao_e_csv(self):
        a,b=self.expect(200,ALFA.replace('/cycles','/sectors'),ADMIN)[:2]
        path=self.cycle('Adesão setorial protegida',[{'id':s['id'],'eligible':10} for s in (a,b)])
        view=path+'/participation'
        self.expect(404,view,ADMIN)
        self.expect(400,path+'/configure',ADMIN,'POST',{'revision':1,'participationTarget':101})
        self.expect(204,path+'/configure',ADMIN,'POST',{'revision':1,'participationTarget':70})
        token='Survey '+self.expect(200,path+'/open',ADMIN,'POST')['token']
        self.expect(404,view,RH)
        self.expect(200,view,ADMIN)
        self.expect(204,path+'/monitor',ADMIN,'POST',MONITOR)
        survey=self.expect(200,'/survey',token)
        answers={q['id']:0 for q in survey['instrument']['itens']}
        def submit(s):
            self.expect(204,'/survey/submissions',token,'POST',{'consent':True,'key':str(uuid.uuid4()),'answers':answers,'sectorId':s['id']})
        start=self.expect(200,view,RH)
        self.assertTrue(start['company']['low'])
        self.assertEqual(start['target'],70)
        self.assertEqual([(v['completed'],v['low']) for v in start['sectors']],[(0,True),(0,True)])
        for _ in range(5):submit(a)
        for _ in range(4):submit(b)
        protected=self.expect(200,view,RH)
        self.assertEqual(protected['company']['percent'],45)
        self.assertEqual(protected['sectors'],[])
        self.assertTrue(protected['protectedSectors'])
        code,data=download(view+'/export',RH)
        self.assertEqual(code,200)
        csvdata=list(csv.DictReader(io.StringIO(data.decode())))
        self.assertFalse(any(r['Abrangência']=='Setor' for r in csvdata))
        submit(b)
        shown=self.expect(200,view,RH)
        self.assertEqual({(r['label'],r['percent']) for r in shown['sectors']},{(a['name'],50),(b['name'],50)})
        self.assertEqual(shown['dates'][0]['completed'],10)
        self.assertFalse(set(shown).intersection({'scopes','answers','indicators','risks','people','submissions'}))
        for auth in (BETA,'Bearer rumo-demo-consultor','Bearer rumo-demo-review-alfa'):
            self.expect(404,view,auth)
        self.expect(204,path+'/monitor',ADMIN,'POST',{**MONITOR,'revoke':True})
        self.assertEqual(download(view+'/export',RH)[0],404)

if __name__=='__main__':
    unittest.main()
