"""DEC-17. Conteúdo congelado, parecer normativo e migração explícita do ciclo."""
import unittest
import uuid
from datetime import datetime,timedelta,timezone
from zoneinfo import ZoneInfo
from apuracao_demo import TECH
from capacidade_demo import RUMO
from coleta_demo import ADMIN,ALFA,BETA,http

DESK='/commercial/journey-editions'

class Edicoes(unittest.TestCase):
    def expect(self,status,*args):
        code,data=http(*args)
        self.assertEqual(code,status,data if code!=status else '')
        return data

    def create(self):
        return ALFA+'/'+self.expect(201,ALFA,ADMIN,'POST',{'name':'Aceite editorial '+uuid.uuid4().hex[:8],'eligible':5,
            'purpose':'Validação da edição fictícia','matrixSize':4,'deadline':(datetime.now(timezone.utc)+timedelta(days=1)).isoformat()})['id']

    def test_edicao_normativa(self):
        self.expect(404,DESK,ADMIN)
        desk=self.expect(200,DESK,RUMO)
        self.assertEqual(desk['active'],desk['latest'],'O aceite usa uma base de demonstração sem edição futura agendada.')
        rev=desk['active']
        before={k:desk['stages'][0][k] for k in ('purpose','basis','example','mistake')}
        text={**before,'example':'Exemplo editorial fictício '+uuid.uuid4().hex[:8]}
        today=datetime.now(ZoneInfo('America/Fortaleza')).date()
        publication={'revision':rev,'stage':1,'kind':'normative','reference':'Referência fictícia de aceite','effective':str(today),
                     'reason':'Conferência local da revisão do roteiro.','text':text}
        old=self.create()
        self.expect(204,old+'/journey/start',ADMIN,'POST')
        frozen=self.expect(200,old+'/journey',ADMIN)
        self.expect(409,DESK,RUMO,'POST',{**publication,'effective':str(today-timedelta(days=1))})
        self.expect(204,DESK,RUMO,'POST',publication)
        self.addCleanup(self.expect,204,DESK,RUMO,'POST',{**publication,'text':before,'revision':rev+1,'kind':'educational','reason':'Restabelecer os textos da referência após o aceite.'})
        self.expect(409,DESK,RUMO,'POST',publication)
        self.assertEqual(self.expect(200,old+'/journey',ADMIN)['stages'],frozen['stages'])
        newer=self.create()
        new=self.expect(200,newer+'/journey',ADMIN)
        self.assertEqual(new['edition'],rev+1)
        self.assertEqual(new['stages'][0]['example'],text['example'])
        self.assertEqual(new['stages'][0]['activities'],frozen['stages'][0]['activities'])
        route=old+'/journey/edition'
        change={'from':rev,'to':rev+1,'operation':'adopt','rationale':'Análise de aplicação deste ciclo fictício.'}
        self.expect(409,route,ADMIN,'POST',change)
        review={**change,'operation':'review','decision':'apply'}
        self.expect(404,route,ADMIN,'POST',review)
        self.expect(404,route,BETA,'POST',review)
        queue=ALFA.removesuffix('/cycles')+'/edition-reviews'
        self.expect(404,queue,ADMIN)
        cycle=old.split('/')[-1]
        original=next(v for v in self.expect(200,queue,TECH) if v['id']==cycle)
        self.assertTrue(original['changes'])
        self.expect(404,queue+'?view=index',ADMIN)
        self.expect(404,queue+'?cycle='+cycle,BETA)
        self.assertEqual(self.expect(200,queue+'?cycle='+cycle,TECH),[original])
        self.assertEqual(self.expect(200,queue+'?view=index&cycle='+cycle,TECH),[{**original,'changes':None}])
        self.expect(204,route,TECH,'POST',review)
        self.expect(204,route,ADMIN,'POST',change)
        self.assertEqual(self.expect(200,old+'/journey',ADMIN)['stages'],new['stages'])
        self.expect(409,route,ADMIN,'POST',change)
        history=self.expect(200,old+'/history',ADMIN)
        self.assertEqual([v['action'] for v in history if v['action'].startswith('journey.edition')],['journey.edition_reviewed','journey.edition_adopted'])

if __name__=='__main__':
    unittest.main(verbosity=2)
