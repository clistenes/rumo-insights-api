"""T23 com empresas fictícias próprias e aberturas concorrentes pela API."""
import concurrent.futures
import subprocess
import time
import unittest
import uuid
from datetime import datetime, timedelta, timezone
from pathlib import Path

from coleta_demo import ADMIN, BETA, RH, http

RUMO = 'Bearer rumo-demo-admin'
BD = Path(__file__).resolve().parents[2] / 'bd'
PLAN = '70000000-0000-4000-8000-000000000001'


def sql(statement, org):
    subprocess.run(['docker', 'compose', 'exec', '-T', 'postgres', 'psql', '-X',
                    '-v', 'ON_ERROR_STOP=1', '-v', 'org=' + str(uuid.UUID(org)),
                    '-U', 'rumo_dev', '-d', 'rumo'], cwd=BD, input=statement,
                   text=True, check=True, capture_output=True)


class Capacity(unittest.TestCase):
    def expect(self, status, *args):
        code, data = http(*args)
        self.assertEqual(code, status, data if code != status else '')
        return data

    def setUp(self):
        org = self.expect(201, '/organizations', RUMO, 'POST',
                          {'name': 'Aceite capacidade ' + uuid.uuid4().hex[:8], 'kind': 'client'})['id']
        sql("""INSERT INTO rumo.access_grants(organization_id,account_id,role_code)
               VALUES(:'org','30000000-0000-4000-8000-000000000002','client_admin');""", org)
        self.addCleanup(sql, """UPDATE rumo.access_grants SET revoked_at=clock_timestamp()
                             WHERE organization_id=:'org' AND revoked_at IS NULL;""", org)
        self.root = '/organizations/' + org
        self.capacity = self.root + '/capacity'
        self.now = datetime.now(timezone.utc)
        self.term = {'id': str(uuid.uuid4()), 'plan': PLAN, 'basis': 'per_opening',
                     'reference': 'Fictício T23', 'revision': 0, 'limit': 100, 'registered': 0,
                     'starts': (self.now.date()-timedelta(days=1)).isoformat(),
                     'ends': (self.now.date()+timedelta(days=30)).isoformat(),
                     'overage': 'prepurchase', 'reason': 'Aceite de capacidade.'}

    def cycle(self, eligible):
        cycle = self.expect(201, self.root + '/cycles', ADMIN, 'POST',
            {'name': 'T23', 'purpose': 'Homologação', 'eligible': eligible,
             'matrixSize': 4, 'deadline': (self.now+timedelta(days=1)).isoformat()})
        return self.root + '/cycles/' + cycle['id']

    def view(self):
        return self.expect(200, self.capacity, ADMIN)[0]

    def test_aplicacao(self):
        self.expect(404, self.capacity, BETA)
        self.expect(404, self.capacity, RH)
        self.expect(404, self.capacity, ADMIN, 'POST', self.term)
        self.expect(204, self.capacity, RUMO, 'POST', self.term)
        self.expect(409, self.capacity, RUMO, 'POST', {**self.term, 'id': str(uuid.uuid4())})
        first = self.cycle(79)
        self.expect(200, first+'/test', ADMIN, 'POST')
        self.assertEqual(self.view()['used'], 0)
        opened = self.expect(200, first+'/open', ADMIN, 'POST')
        self.assertEqual(self.view()['alerts'], [])
        for size,thresholds in [(1,[80]), (10,[80,90])]:
            self.expect(200, self.cycle(size)+'/open', ADMIN, 'POST')
            self.assertEqual([a['threshold'] for a in self.view()['alerts']],thresholds)
        paths = [self.cycle(10), self.cycle(10)]
        with concurrent.futures.ThreadPoolExecutor(2) as pool:
            statuses = list(pool.map(lambda path: http(path+'/open', ADMIN, 'POST')[0],paths))
        self.assertEqual(sorted(statuses),[200,409])
        blocked = paths[statuses.index(409)]
        self.assertEqual(self.view()['used'],100)
        self.assertEqual([a['threshold'] for a in self.view()['alerts']],[80,90,100])
        # A previously issued survey remains usable while new openings are restricted.
        survey = 'Survey ' + opened['token']
        items = self.expect(200, '/survey', survey)['instrument']['itens']
        self.expect(204, '/survey/submissions', survey, 'POST',
                    {'key': str(uuid.uuid4()), 'consent':True,'answers':{item['id']:0 for item in items}})
        self.expect(200, blocked + '/schedule', ADMIN, 'POST',
                    {'start':(datetime.now(timezone.utc)+timedelta(seconds=2)).isoformat()})
        for _ in range(15):
            history = self.expect(200,blocked+'/history',ADMIN)
            if any(event['action']=='capacity-declined' for event in history): break
            time.sleep(.5)
        self.assertTrue(any(event['action']=='capacity-declined' for event in history))
        self.expect(204,self.capacity,RUMO,'POST',{**self.term,'revision':1,'overage':'authorized'})
        self.expect(409,self.capacity,RUMO,'POST',{**self.term,'revision':1,'limit':101})
        self.expect(200, blocked+'/open',ADMIN,'POST')
        self.assertEqual(self.view()['used'],110)
        self.assertEqual(len(self.view()['alerts']),3)

    def test_populacao_ativa(self):
        term = {**self.term, 'basis':'headcount','registered':80}
        self.expect(204,self.capacity,RUMO,'POST',term)
        for _ in range(2):
            self.expect(200,self.cycle(75)+'/open',ADMIN,'POST')
        self.assertEqual(self.view()['used'],80)
        large = self.cycle(101)
        self.expect(409,large+'/open',ADMIN,'POST')
        self.expect(204,self.capacity,RUMO,'POST',{**term,'revision':1,'limit':120,'registered':105,'overage':'upgrade'})
        self.expect(200,large+'/open',ADMIN,'POST')
        self.assertEqual(self.view()['used'],105)
        self.assertEqual(len(self.view()['terms']),2)


if __name__ == '__main__':
    unittest.main(verbosity=2)
