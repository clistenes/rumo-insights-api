"""T28. Publicação, substituição, fallback e alcance do material por perfil e contrato."""
import unittest
import uuid
from datetime import datetime,timedelta,timezone
from capacidade_demo import PLAN,RUMO,sql
from coleta_demo import ADMIN,BETA,ALFA,RH,http

DESK='/commercial/help'
A=ALFA.removesuffix('/cycles')
B=A[:-1]+'3'

class Ajuda(unittest.TestCase):
    def expect(self,status,*args):
        code,data=http(*args)
        self.assertEqual(code,status,data if code!=status else '')
        return data

    def test_publicar_substituir_retirar(self):
        self.expect(404,DESK,RH)
        ident=str(uuid.uuid4())
        content={'title':'Orientação '+ident[:6],'description':'Preparação fictícia.','transcript':'Texto alternativo da primeira edição.',
                 'language':'pt-BR','version':'1','duration':'2 min','url':'https://youtu.be/TESTE000001'}
        body={'id':ident,'revision':0,'operation':'save','category':'operational','module':'ciclo','audience':'all','content':content}
        self.expect(404,DESK,ADMIN,'POST',body)
        self.expect(409,DESK,RUMO,'POST',{**body,'content':{**content,'url':'https://video.invalid/watch'}})
        self.expect(409,DESK,RUMO,'POST',{**body,'plan':PLAN})
        self.expect(204,DESK,RUMO,'POST',body)
        def get(org,auth):
            return next((v for v in self.expect(200,org+'/help',auth) if v['id']==ident),None)
        self.assertIsNone(get(B,BETA))
        self.expect(204,DESK,RUMO,'POST',{'operation':'publish','revision':1,'id':ident})
        self.assertEqual(get(B,BETA)['content']['embed'],'https://www.youtube-nocookie.com/embed/TESTE000001')
        self.assertEqual(get(A,RH)['content']['transcript'],content['transcript'])
        org=self.expect(201,'/organizations',RUMO,'POST',{'kind':'client','name':'Aceite ajuda '+ident[:6]})['id']
        sql("""INSERT INTO rumo.access_grants(organization_id,account_id,role_code)
               VALUES(:'org','30000000-0000-4000-8000-000000000002','client_admin');""", org)
        self.addCleanup(sql,"UPDATE rumo.access_grants SET revoked_at=clock_timestamp() WHERE organization_id=:'org' AND revoked_at IS NULL;",org)
        today=datetime.now(timezone.utc).date()
        root='/organizations/'+org
        self.expect(204,root+'/capacity',RUMO,'POST',{'id':str(uuid.uuid4()),'reference':'Materiais','plan':PLAN,'revision':0,
            'basis':'headcount','starts':str(today-timedelta(days=1)),'ends':str(today+timedelta(days=1)),'registered':1,'limit':5,'overage':'prepurchase','reason':'T28.'})
        tech={**body,'category':'technical','plan':PLAN,'revision':2,'audience':'client_admin','stage':1}
        self.expect(409,DESK,RUMO,'POST',tech)
        new={**content,'url':'','title':'Orientação exclusiva de teste','version':'2','transcript':'Transcrição técnica fictícia da segunda edição.'}
        self.expect(204,DESK,RUMO,'POST',{**tech,'content':new})
        self.assertEqual(get(B,BETA)['revision'],2)
        self.expect(204,DESK,RUMO,'POST',{'operation':'publish','revision':3,'id':ident})
        self.assertIsNone(get(B,BETA))
        self.assertIsNone(get(A,RH))
        self.assertEqual(get(root,ADMIN)['content']['transcript'],new['transcript'])
        self.assertEqual(get(root,ADMIN)['stage'],1)
        self.expect(409,DESK,RUMO,'POST',{'operation':'retire','revision':2,'id':ident})
        self.expect(204,DESK,RUMO,'POST',{'operation':'retire','revision':4,'id':ident})
        self.assertIsNone(get(root,ADMIN))
        item=next(v for v in self.expect(200,DESK,RUMO) if v['id']==ident)
        self.assertEqual([r['state'] for r in item['history']],['retired','published','draft','published','draft'])

if __name__=='__main__':
    unittest.main(verbosity=2)
