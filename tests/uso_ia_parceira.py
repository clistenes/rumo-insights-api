"""Confere os dados de uso exibidos para uma empresa de carteira privada."""
import json
from datetime import date, timedelta

from apuracao_demo import TECH
from carteira_parceira_demo import CONSULT, MANAGER
from coleta_demo import ADMIN, ALFA, RH
from diretorio_demo import COMM
from escuta_demo import Escuta
from modulos_demo import RUMO
from navegador_escuta import model_service
from retorno_isolado import isolated_source


def main():
    with isolated_source(fieldwork_model="modelo-ficticio") as (_, psql), model_service(psql, None):
        f = Escuta()
        f.cycle("Ciclo reservado")
        f.write(5, "Autonomia.")
        f.close()
        f.expect(200, f.assessment+"/listening/draft", TECH, "POST",
                 {"revision": 0, "basis": "survey", "theme": "Autonomia"})

        today = date.today()
        start, end = today-timedelta(days=1), today+timedelta(days=1)
        path = "/commercial/model-usage"
        usage = f"{path}?start={start}&end={end}"
        for profile in (TECH, ADMIN, RH, CONSULT, COMM, MANAGER):
            f.expect(404, usage, profile)
        row, = f.expect(200, usage, RUMO)
        assert row["company"].startswith("Empresa parceira ")
        assert row["operations"] == 1 and row["inputs"] == 42 and row["outputs"] == 7
        for private in ["Alfa", ALFA.split("/")[2], "Autonomia", "Ciclo reservado"]:
            assert private not in json.dumps(row, ensure_ascii=False)
        assert f.expect(200, f"{path}?start={end}&end={end}", RUMO) == []
        f.expect(400, f"{path}?start={end}&end={start}", RUMO)
        print("Uso da IA · carteira protegida, permissões, tokens e período conferidos.")


if __name__ == "__main__":
    main()
