"""A1. Escopo vigente, valores históricos e concordância entre consulta, PDF e CSV."""
import csv
import io
import json
import subprocess
import unittest
import uuid
from datetime import datetime,timedelta
from urllib.parse import urlencode
from zoneinfo import ZoneInfo

from apuracao_demo import download
from capacidade_demo import PLAN,RUMO
from carteira_parceira_demo import MANAGER,CONSULT,PARTNER
from coleta_demo import BETA,http

COMM='Bearer rumo-demo-comercial'

class Auditoria(unittest.TestCase):
    def expect(self,status,*args):
        code,data=http(*args)
        self.assertEqual(code,status,data if code!=status else '')
        return data

    def test_eventos_filtrados_e_originais(self):
        path='/organizations/'+PARTNER+'/audit'
        today=datetime.now(ZoneInfo('America/Fortaleza')).date()
        filters={'actor':'gestao da horizonte','action':'brand_changed','from':str(today),'through':str(today)}
        marker=uuid.uuid4().hex[:10]
        result=self.expect(201,'/partner/portfolio',MANAGER,'POST',{'partner':PARTNER,'name':'Sigilosa '+marker,'whiteLabel':True})
        for i in range(26):
            why=('=Texto fictício ' if i==0 else 'Alteração da demonstração ')+marker+' '+str(i)
            self.expect(204,'/partner/portfolio/'+result['assignment'],MANAGER,'POST',{'revision':i,'whiteLabel':bool(i%2),'reason':why})
        qs='?'+urlencode(filters)
        first=self.expect(200,path+qs,MANAGER)
        self.assertEqual(len(first['items']),25)
        all_rows=first['items'][:]
        for page in range(2,(first['total']+24)//25+1):
            all_rows.extend(self.expect(200,path+qs+'&page='+str(page),MANAGER)['items'])
        self.assertEqual(len(all_rows),first['total'])
        rows=[e for e in all_rows if e['resource']==result['assignment']]
        self.assertEqual(len(rows),26)
        self.assertEqual((rows[-1]['previous'],rows[-1]['current']),(True,False))
        self.assertEqual((rows[0]['previous'],rows[0]['current']),(False,True))
        code,content=download(path+'/export/csv'+qs,MANAGER)
        self.assertEqual(code,200)
        exported=list(csv.DictReader(io.StringIO(content.decode())))
        self.assertEqual([r['Evento'] for r in exported],[e['key'] for e in all_rows])
        self.assertTrue(any(e['Motivo'].startswith("'=Texto fictício "+marker) for e in exported))
        status,pdf=download(path+'/export/pdf'+qs,MANAGER)
        self.assertEqual(status,200)
        text=subprocess.check_output(['pdftotext','-','-'],input=pdf).decode()
        self.assertIn(marker,text)
        self.assertIn('Anterior · true',text)
        self.assertIn('Novo · false',text)
        for actor in (COMM,RUMO,BETA,CONSULT):
            self.expect(404,path+qs,actor)
            self.assertEqual(download(path+'/export/csv'+qs,actor)[0],404)
        yesterday=str(today-timedelta(days=1))
        self.assertNotIn(marker,str(self.expect(200,path+'?through='+yesterday,MANAGER)))
        self.expect(400,path+'?from='+str(today)+'&through='+yesterday,MANAGER)
        self.expect(200,path+'?actor=sem-essa-pessoa',MANAGER)
        self.assertEqual(self.expect(200,path+'?actor=sem-essa-pessoa',MANAGER)['total'],0)

    def test_aditivo_contratual(self):
        org=self.expect(201,'/organizations',RUMO,'POST',{'kind':'client','name':'Auditoria de termos '+uuid.uuid4().hex[:8]})['id']
        root='/organizations/'+org
        today=datetime.now(ZoneInfo('America/Fortaleza')).date()
        term={'id':str(uuid.uuid4()),'reference':'Assinatura auditada','plan':PLAN,'basis':'headcount','registered':8,'limit':10,
              'starts':str(today),'ends':str(today+timedelta(days=10)),'revision':0,'overage':'prepurchase','reason':'Contrato inicial.'}
        self.expect(204,root+'/capacity',COMM,'POST',term)
        self.expect(204,root+'/capacity',COMM,'POST',{**term,'revision':1,'limit':15,'reason':'Aditivo autorizado.'})
        params='?actor=comercial&action=capacity'
        rows=self.expect(200,root+'/audit'+params,COMM)['items']
        self.assertEqual([(r['previous'] or {}).get('eligibleLimit') for r in rows],[10,None])
        self.assertEqual([r['current']['eligibleLimit'] for r in rows],[15,10])
        status,raw=download(root+'/audit/export/csv'+params,COMM)
        self.assertEqual(status,200)
        exported=list(csv.DictReader(io.StringIO(raw.decode())))
        self.assertEqual(json.loads(exported[0]['Anterior'])['eligibleLimit'],10)
        self.assertEqual(json.loads(exported[0]['Novo'])['eligibleLimit'],15)
        self.expect(404,root+'/audit',MANAGER)

if __name__=='__main__':
    unittest.main(verbosity=2)
