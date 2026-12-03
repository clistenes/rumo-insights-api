"""Configuração de menus em desenvolvimento. Restaura a publicação em vigor no início."""
import unittest
import uuid
from datetime import datetime, timedelta, timezone

from capacidade_demo import PLAN, RUMO
from coleta_demo import ADMIN, ALFA, BETA, http

A = ALFA.removesuffix('/cycles')
B = A[:-1] + '3'
DESK = '/commercial/modules'


class Modules(unittest.TestCase):
    def expect(self, status, *args):
        code, body = http(*args)
        self.assertEqual(code, status, body if code != status else '')
        return body

    def test_previa_publicacao_e_restauracao(self):
        self.expect(404, DESK, ADMIN)
        self.expect(404, A + '/modules', BETA)
        initial = self.expect(200, DESK, RUMO)
        self.assertEqual(initial['state'], 'published', 'O aceite requer uma configuração já publicada.')
        initial_revision = initial['revision']
        self.assertEqual(len(initial['modules']),26)
        def change(operation,revision,**fields):
            return http(DESK,RUMO,'POST',{'operation':operation,'revision':revision,**fields})
        def restore():
            rev=self.expect(200,DESK,RUMO)['revision']
            if rev>initial_revision: self.assertEqual(change('restore',rev,restore=initial_revision)[0],204)
        self.addCleanup(restore)
        self.assertEqual(change('draft',initial_revision,rules={'fiscal':{'hidden':True}})[0],409)
        org=self.expect(201,'/organizations',RUMO,'POST',{'name':'Plano módulos '+uuid.uuid4().hex[:8],'kind':'client'})['id']
        now=datetime.now(timezone.utc).date()
        self.expect(204,'/organizations/'+org+'/capacity',RUMO,'POST',{
            'id':str(uuid.uuid4()),'plan':PLAN,'basis':'headcount','reference':'Módulos','revision':0,'limit':10,'registered':5,
            'starts':(now-timedelta(days=1)).isoformat(),'ends':(now+timedelta(days=1)).isoformat(),'overage':'prepurchase','reason':'Aceite.'})
        rules={**initial['rules'],'v8library':{'company':B.split('/')[-1],'label':'Acervo publicado','position':0},
              'v7monitor':{'hidden':True},'v8comparar':{'plan':PLAN},'v7journey':{'hidden':True}}
        self.assertEqual(change('draft',initial_revision,rules=rules)[0],204)
        rev=initial_revision+1
        self.assertEqual(change('publish',initial_revision)[0],409)
        self.expect(200,A+'/monitoring',ADMIN)
        for company,expected in [(B.split('/')[-1],False),(org,True)]:
            status,preview=change('preview',rev,company=company)
            self.assertEqual(status,200,preview)
            modules={m['code']:m for m in preview}
            self.assertEqual(modules['v8comparar']['available'],expected)
            self.assertFalse(modules['v8pulso']['available'])
        self.assertEqual(change('publish',rev)[0],204)
        self.expect(404,A+'/monitoring',ADMIN)
        self.expect(404,A+'/library/catalog',ADMIN)
        self.expect(404,'/library/catalog',ADMIN)
        self.expect(200,B+'/library/catalog',BETA)
        menu=self.expect(200,B+'/modules',BETA)
        self.assertEqual(next(m for m in menu if m['section']=='Gestão de riscos')['label'],'Acervo publicado')
        self.assertNotIn('v8pulso',{m['code'] for m in menu})
        self.assertTrue(all(c['journey'] is None for c in self.expect(200,ALFA,ADMIN)))
        self.assertEqual(change('restore',rev+1,restore=initial_revision)[0],204)
        self.expect(200,A+'/monitoring',ADMIN)
        self.expect(200,A+'/library/catalog',ADMIN)
        self.assertEqual(self.expect(200,DESK,RUMO)['published'][0]['restoredFrom'],initial_revision)


if __name__=='__main__':
    unittest.main(verbosity=2)
