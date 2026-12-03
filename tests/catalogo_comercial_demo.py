"""Preços em centavos, propostas sob consulta e independência das revendas."""
import concurrent.futures
from datetime import datetime,timedelta
import unittest
import uuid
from zoneinfo import ZoneInfo

import capacidade_demo
from capacidade_demo import PLAN,RUMO
from carteira_parceira_demo import MANAGER,CONSULT
from coleta_demo import ADMIN,http

class Catalogo(unittest.TestCase):
    expect=capacidade_demo.Capacity.expect

    def test_vigencia_revisoes_e_revenda_privada(self):
        root='/commercial/sellers'
        direct=self.expect(200,root,RUMO)[0]
        partner=self.expect(200,root,MANAGER)[0]
        a=root+'/'+direct['id']+'/offers'
        b=root+'/'+partner['id']+'/offers'
        for actor,path in [(MANAGER,a),(RUMO,b),(CONSULT,b),(ADMIN,a)]:
            self.expect(404,path,actor)
        today=datetime.now(ZoneInfo('America/Fortaleza')).date()
        body={'id':str(uuid.uuid4()),'revision':0,'label':'Exemplo fictício '+uuid.uuid4().hex[:8],
            'description':'Avaliação com entrega contratada.','kind':'evaluation','unit':'eligible','plan':PLAN,
            'cents':None,'starts':today.isoformat(),'ends':'','available':True}
        self.expect(204,a,RUMO,'POST',body)
        private={**body,'id':str(uuid.uuid4()),'plan':None,'kind':'service','unit':'service','cents':32549}
        self.expect(404,b,RUMO,'POST',private)
        self.expect(409,b,MANAGER,'POST',{**private,'plan':PLAN})
        self.expect(204,b,MANAGER,'POST',private)
        self.expect(400,b,MANAGER,'POST',{**private,'cents':123.4,'revision':1})
        self.expect(400,b,MANAGER,'POST',{**private,'cents':-1,'revision':1})
        self.expect(400,b,MANAGER,'POST',{**private,'ends':(today-timedelta(days=1)).isoformat(),'revision':1})
        def offer(path,actor,ident):
            return next(r for r in self.expect(200,path,actor)['offers'] if r['id']==ident)
        self.assertIsNone(offer(a,RUMO,body['id'])['history'][0]['cents'])
        self.assertEqual(offer(b,MANAGER,private['id'])['history'][0]['cents'],32549)
        change={**private,'revision':1,'starts':(today+timedelta(days=1)).isoformat(),'cents':39400}
        with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
            results=list(pool.map(lambda price:http(b,MANAGER,'POST',{**change,'cents':price})[0],[39400,40000]))
        self.assertCountEqual(results,[204,409])
        private_offer=offer(b,MANAGER,private['id'])
        self.assertEqual(private_offer['current'],1)
        self.assertEqual([r['revision'] for r in private_offer['history']],[2,1])
        self.expect(204,b,MANAGER,'POST',{**private,'revision':2,'available':False})
        self.assertIsNone(offer(b,MANAGER,private['id'])['current'])
        self.assertTrue(offer(a,RUMO,body['id'])['current'])
        self.assertFalse(any(o['id']==private['id'] for o in self.expect(200,a,RUMO)['offers']))


if __name__=='__main__':
    unittest.main()
