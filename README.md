# Rumo Insights | API

API Go em Docker para o ambiente de desenvolvimento. Os comandos abaixo partem da raiz de `api/`, com `bd/` e `app/` como diretórios irmãos. É preciso ter Docker com Compose ativo.

## Iniciar o banco e a API

Crie a rede compartilhada uma vez por computador. Se ela já existir, pule este comando.

```sh
docker network create rumo-insights-dev
```

Suba o PostgreSQL, aplique as migrações pendentes e então construa e inicie a API.

```sh
docker compose -f ../bd/compose.yml up -d --wait postgres
docker compose -f ../bd/compose.yml exec -T postgres sh /usr/local/bin/rumo-migrate
docker compose up -d --build --wait api
```

O Compose publica a API em `http://localhost:8080`. Confira os dois endpoints.

```sh
curl -i http://localhost:8080/healthz
curl -i http://localhost:8080/readyz
```

`/healthz` confirma que o processo HTTP está ativo. `/readyz` confirma a conexão com o PostgreSQL. Os dois retornam HTTP 204 quando saudáveis. Se o banco estiver indisponível, `/readyz` retorna HTTP 503.

## Acompanhar e atualizar

| Tarefa | Comando |
| --- | --- |
| Consultar o status | `docker compose ps api` |
| Acompanhar os logs | `docker compose logs -f api` |
| Recarregar alterações em `cmd/` | `docker compose restart api` |
| Reconstruir após alterar dependências ou o Dockerfile | `docker compose up -d --build --wait api` |
| Parar a API | `docker compose stop api` |

O Compose conecta a API a `postgres:5432` pela rede compartilhada. Use o mesmo `RUMO_DB_PASSWORD` na API e no banco se substituir a senha local padrão. Se alterar `RUMO_API_PORT`, ajuste também `NEXT_PUBLIC_API_BASE_URL` no frontend. Se mudar a origem do frontend, ajuste `RUMO_FRONTEND_ORIGIN` na API. A origem padrão é `http://localhost:3000`.

Veja o [guia do banco](../bd/README.md), o [guia do frontend](../app/README.md) e o [plano de execução](docs/plano-execucao.md).

## Etapa 1 em desenvolvimento

A [carga de dados fictícios](../bd/README.md#dados-fictícios-da-etapa-1) habilita o recorte inicial de organizações, pessoas e carteira na interface local. O Dockerfile de desenvolvimento inclui o identificador de build `rumo_demo`. O estágio de produção compila sem esse identificador. Os perfis fictícios usam credenciais de desenvolvimento e consultam as concessões e atribuições no banco a cada requisição.

| Operação | Escopo da demonstração |
| --- | --- |
| Listar ou consultar organizações em `/v1/organizations` | Administração Rumo consulta o cadastro visível. Cada administradora cliente consulta sua própria organização. A consultora consulta as clientes com atribuição vigente à parceira. |
| Cadastrar cliente ou parceira em `POST /v1/organizations` | Administração Rumo. |
| Listar ou cadastrar contatos em `/v1/organizations/{id}/people` | Administração da própria cliente. |
| Listar, criar e revogar vínculos em `/v1/portfolio` e `POST /v1/portfolio/{id}/revoke` | Administração Rumo, para a carteira sem marca própria visível nesse perfil. |

As gravações desse recorte registram autoria e ação na mesma operação de banco. Os casos de aceite restantes da etapa 1 incluem convites e autenticação real com MFA, contratos e módulos, a gestão dos demais papéis e a administração completa de marca própria.
