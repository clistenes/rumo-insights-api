"""A marca da revisão aprovada acompanha os dois originais emitidos."""
import base64
import io
from pathlib import Path
import struct
import subprocess
import unittest
import zipfile
import zlib

from apuracao_demo import TECH, download
from carteira_parceira_demo import DESK, MANAGER, PARTNER
from coleta_demo import ADMIN, ALFA, BETA
import relatorios_demo


def png(color):
    def chunk(kind, data):
        return struct.pack('>I', len(data)) + kind + data + struct.pack('>I', zlib.crc32(kind + data))
    header = struct.pack('>IIBBBBB', 4, 3, 8, 2, 0, 0, 0)
    pixels = (b'\x00' + bytes(color) * 4) * 3
    return base64.b64encode(b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', header) +
                            chunk(b'IDAT', zlib.compress(pixels)) + chunk(b'IEND', b'')).decode()


class Marcas(unittest.TestCase):
    expect = relatorios_demo.Relatorios.expect
    cycle = relatorios_demo.Relatorios.cycle

    def test_marca_aprovada_persiste_em_pdf_e_word(self):
        org = ALFA.split('/')[2]
        company = '/organizations/' + org + '/report-logo'
        partner = '/organizations/' + PARTNER + '/report-logo'
        def logo(path, actor, image):
            rev = self.expect(200, path, actor)['revision']
            self.expect(204, path, actor, 'POST', {'revision': rev, 'image': image, 'remove': not image})
            return self.expect(200, path, actor)
        def client():
            return next(c for p in self.expect(200, DESK, MANAGER) for c in p['clients'] if c['id'] == org)
        def brand(private):
            c = client()
            if c['whiteLabel'] != private:
                self.expect(204, DESK+'/'+c['assignment'], MANAGER, 'POST', {
                    'revision':c['brandRevision'], 'whiteLabel':private, 'reason':'Aceite fictício de identidade visual.'})
        for path, actor in [(company,BETA),(partner,ADMIN),(company,MANAGER)]:
            self.expect(404,path,actor)
            self.expect(404,path,actor,'POST',{'image':png([1,2,3]),'revision':0})
        self.expect(400,company,ADMIN,'POST',{'image':'bG9nbw==','revision':0})
        for path,actor in [(company,ADMIN),(partner,MANAGER)]:
            previous=self.expect(200,path,actor)['image']
            self.addCleanup(logo,path,actor,previous.replace('\n','') if previous else None)
        self.addCleanup(brand,client()['whiteLabel'])
        co=logo(company,ADMIN,png([10,110,20]))
        pa=logo(partner,MANAGER,png([160,80,20]))
        self.expect(409,partner,MANAGER,'POST',{'image':png([1,2,3]),'revision':pa['revision']-1})
        f=self.cycle(3)
        for private,kind in [(True,'technical_report'),(False,'executive_report')]:
            with self.subTest(private=private):
                brand(private)
                path=f.path+'/reports'
                cmd=path+'/'+kind
                self.expect(204,cmd,TECH,'POST',{'revision':0,'operation':'save','narrative':{'analysis':'Análise fictícia.'}})
                self.expect(204,cmd,TECH,'POST',{'revision':1,'operation':'review'})
                self.expect(204,cmd,TECH,'POST',{'revision':2,'operation':'approve'})
                if private:
                    logo(partner,MANAGER,png([5,0,100]))
                    brand(False)
                self.expect(204,cmd,relatorios_demo.SIGNER,'POST',{'revision':3,'operation':'sign'})
                record=next(r for r in self.expect(200,path,TECH)['reports'] if r['kind']==kind and r['state']=='signed')
                self.expect(204,path+'/publication',TECH,'POST',{'document':record['document'],'revision':0,'publish':True})
                orig=f.path+'/documents/'+record['document']+'/'
                code,pdf=download(orig+'pdf',ADMIN)
                self.assertEqual(code,200)
                words=subprocess.run(['pdftotext','-','-'],input=pdf,capture_output=True,check=True).stdout.decode()
                credit='Tecnologia Rumo Insights' if private else 'Elaborado com a plataforma Rumo Insights'
                self.assertIn(credit,words)
                for label in ("Responsabilidade técnica pelos dados e resultados","Redação ·","Análise e aprovação ·","Assinatura ·"):
                    self.assertIn(label,words)
                images=subprocess.run(['pdfimages','-list','-'],input=pdf,capture_output=True,check=True).stdout.decode()
                self.assertGreaterEqual(sum(' image ' in row for row in images.splitlines()),2)
                code,docx=download(orig+'docx',ADMIN)
                self.assertEqual(code,200)
                first=base64.b64decode(pa['image']) if private else (Path(__file__).resolve().parents[1]/'cmd/api/rumo-report-v1.png').read_bytes()
                with zipfile.ZipFile(io.BytesIO(docx)) as z:
                    self.assertIn(credit,z.read('word/document.xml').decode())
                    self.assertEqual(z.read('word/media/logo1.png'),first)
                    self.assertEqual(z.read('word/media/logo2.png'),base64.b64decode(co['image']))
                self.assertEqual(download(orig+'pdf',ADMIN),(200,pdf))


if __name__=='__main__':
    unittest.main()
