"""Cadastro com ID estável e união de grupos sem duplicar o denominador da coleta."""
import io
import json
import unittest
import uuid
import zipfile
import capacidade_demo
from apuracao_demo import download
from coleta_demo import ADMIN,BETA

class Estrutura(unittest.TestCase):
    expect=capacidade_demo.Capacity.expect
    setUp=capacidade_demo.Capacity.setUp
    cycle=capacidade_demo.Capacity.cycle

    def test_grupos_sobrepostos_e_historico(self):
        catalog=self.root+'/structure'
        def create(kind,name,**kw):
            item={'kind':kind,'name':name,'id':str(uuid.uuid4()),'revision':0,**kw}
            self.expect(204,catalog,ADMIN,'POST',item)
            return {**item,'revision':1}
        self.expect(404,catalog,BETA)
        unit=create('unit','Matriz')
        job=create('job','Operações')
        a=create('sector','Setor A',unit=unit['id'],eligible=3)
        b=create('sector','Setor B',unit=unit['id'],eligible=4)
        c=create('sector','Setor C',eligible=2)
        g=create('group','Bancada',conditions='Trabalho compartilhado na bancada',sectors=[a['id'],b['id']])
        h=create('group','Atendimento',conditions='Condições do plantão',sectors=[b['id'],c['id']])
        self.expect(404,catalog,ADMIN,'POST',{**g,'sectors':[str(uuid.uuid4())]})
        overlap,=self.expect(200,catalog,ADMIN)['overlaps']
        self.assertEqual(overlap['sectors'],[b['id']])
        cy=self.cycle(9)
        sectors=[{'id':s['id'],'eligible':s['eligible']} for s in (a,b,c)]
        request={'revision':1,'eligible':9,'kind':'groups','ids':[g['id'],h['id']],'sectors':sectors}
        self.expect(400,cy+'/scope',ADMIN,'POST',{**request,'sectors':sectors+[sectors[1]],'eligible':13})
        self.expect(409,cy+'/scope',ADMIN,'POST',{**request,'sectors':sectors[:2],'eligible':7})
        self.expect(204,cy+'/scope',ADMIN,'POST',request)
        self.expect(409,cy+'/scope',ADMIN,'POST',request)
        token='Survey '+self.expect(200,cy+'/open',ADMIN,'POST')['token']
        survey=self.expect(200,'/survey',token)
        self.assertEqual({s['name'] for s in survey['sectors']},{s['name'] for s in (a,b,c)})
        self.expect(204,'/survey/submissions',token,'POST',{'consent':True,'key':str(uuid.uuid4()),'sectorId':b['id'],
            'answers':{i['id']:0 for i in survey['instrument']['itens']}})
        self.expect(204,catalog,ADMIN,'POST',{**b,'name':'Setor renomeado'})
        self.expect(204,catalog,ADMIN,'POST',{**job,'archived':True})
        history=self.expect(200,catalog+'/'+b['id'],ADMIN)
        self.assertEqual([v['record']['name'] for v in history],['Setor renomeado','Setor B'])
        self.expect(409,cy+'/scope',ADMIN,'POST',{**request,'revision':2})
        self.assertIn('Setor B',{s['name'] for s in self.expect(200,'/survey',token)['sectors']})
        ticket=self.expect(201,self.root+'/portability',ADMIN,'POST',{'cycles':[cy.rsplit('/',1)[1]]})
        code,z=download(self.root+'/portability/'+ticket['id']+'/archive',ADMIN)
        self.assertEqual(code,200)
        with zipfile.ZipFile(io.BytesIO(z)) as archive:
            snapshot=json.loads(archive.read('manifesto.json'))['cycles'][0]['snapshot']
            self.assertEqual(snapshot['participation'],{'completed':1,'eligible':9})
            self.assertEqual(snapshot['selection']['ids'],request['ids'])
            self.assertTrue(any(row['id']==job['id'] and not row['archived'] for row in snapshot['structure']))
            self.assertTrue(any(row['id']==b['id'] and row['name']=='Setor B' for row in snapshot['structure']))

if __name__=='__main__':
    unittest.main()
