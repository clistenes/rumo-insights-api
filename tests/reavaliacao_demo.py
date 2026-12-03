"""Agendamento versionado, aviso de 90 dias e revogação do lembrete."""
from datetime import datetime,timedelta
import time
import unittest
import uuid
from urllib.parse import urlencode
from zoneinfo import ZoneInfo

import apuracao_demo
from carteira_parceira_demo import MANAGER
from coleta_demo import ADMIN,BETA,RH,ALFA
from convite_documental_demo import mailbox


class Reavaliacao(unittest.TestCase):
    expect=apuracao_demo.Apuracao.expect

    def test_agenda_e_entregas(self):
        marker=uuid.uuid4().hex
        fixture=apuracao_demo.Apuracao()
        fixture.cycle(marker)
        route=fixture.path+'/reevaluation'
        self.expect(404,route,ADMIN)
        fixture.close()
        for actor in [BETA,RH,MANAGER]:
            self.expect(404,route,actor)
        view=self.expect(200,route,ADMIN)
        self.assertEqual(view['history'],[])
        self.assertTrue(view['edit'])
        today=datetime.now(ZoneInfo('America/Fortaleza')).date()
        def save(days,rev,code=204):
            due=(today+timedelta(days=days)).isoformat() if days is not None else ''
            self.expect(code,route,ADMIN,'POST',{'due':due,'reason':'Programação de aceite','revision':rev})
        save(None,0,409)
        save(-2,0,409)
        save(91,0)
        save(90,0,409)
        company=ALFA.removesuffix('/cycles')+'/notifications/inbox'
        partner='/me/notifications/inbox'
        def notices(path,actor):
            return [x for x in self.expect(200,path,actor) if marker in x['message']]
        self.assertFalse(notices(company,ADMIN))
        save(90,1)
        for _ in range(85):
            if notices(company,ADMIN) and notices(partner,MANAGER):
                break
            time.sleep(.12)
        self.assertEqual(len(notices(company,ADMIN)),1)
        self.assertEqual(len(notices(partner,MANAGER)),1)
        self.assertFalse(notices(partner,BETA))
        query=urlencode({'query':'to:gestao-horizonte@example.invalid '+marker})
        for _ in range(70):
            messages=mailbox('search?'+query)['messages']
            if messages:break
            time.sleep(.12)
        self.assertEqual(len(messages),1)
        save(None,2)
        self.assertFalse(notices(company,ADMIN))
        self.assertFalse(notices(partner,MANAGER))
        history=self.expect(200,route,ADMIN)['history']
        self.assertEqual([v['revision'] for v in history],[3,2,1])
        self.assertIsNone(history[0]['due'])


if __name__=='__main__':
    unittest.main()
