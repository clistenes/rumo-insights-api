# Rumo Insights | API

API Go em Docker para o ambiente de desenvolvimento. Os comandos abaixo partem da raiz de `api/`, com `bd/` e `app/` como diretórios irmãos. É preciso ter Docker com Compose ativo.

[Desenvolvimento](#iniciar-o-banco-e-a-api) · [Produção no Lightsail](#produção-no-lightsail)

## Iniciar o banco e a API

Crie a rede compartilhada uma vez por computador. Se ela já existir, pule este comando.

```sh
docker network create rumo-insights-dev
```

Suba o PostgreSQL, aplique as migrações pendentes e então construa e inicie a API.

```sh
docker compose -f ../bd/compose.yml up -d --wait postgres
docker compose -f ../bd/compose.yml exec -T postgres sh /usr/local/bin/rumo-migrate
docker compose up -d --build --wait api mailpit
```

Em desenvolvimento, o Mailpit recebe mensagens fictícias em `http://localhost:8025`. O Compose publica a API em `http://localhost:8080`. Confira os dois endpoints.

```sh
curl -i http://localhost:8080/healthz
curl -i http://localhost:8080/readyz
```

`/healthz` confirma que o processo HTTP está ativo. `/readyz` confirma a conexão com o PostgreSQL. Os dois retornam HTTP 204 quando saudáveis. Se o banco estiver indisponível, `/readyz` retorna HTTP 503.

## Login individual em DEV

A imagem de desenvolvimento inicia a API sem contas ou rotas de demonstração. O Compose básico permite conferir a saúde dos serviços. Para entrar, configure um provedor OpenID Connect com MFA e o [acesso individual](docs/acesso-individual.md). Use um cliente de desenvolvimento separado e registre o retorno exato `https://localhost:8443/auth/callback` no exemplo abaixo.

Configure um proxy HTTPS local com certificado confiável pelo navegador. Este exemplo usa o [HTTPS local do Caddy](https://caddyserver.com/docs/automatic-https#local-https) com [escuta restrita ao host](https://caddyserver.com/docs/caddyfile/directives/bind).

```caddyfile
https://localhost:3443 {
    bind 127.0.0.1
    tls internal
    reverse_proxy 127.0.0.1:3000
}
https://localhost:8443 {
    bind 127.0.0.1
    tls internal
    reverse_proxy 127.0.0.1:8080
}
```

Ajuste as origens se usar outros domínios ou portas. Com o provedor configurado, exporte os dados do cliente. Guarde o segredo em arquivo protegido fora do repositório. A partir de `api/`, execute em Bash

```bash
export RUMO_OIDC_ISSUER=https://identidade-dev.exemplo.com
export RUMO_OIDC_CLIENT_ID=rumo-dev
export RUMO_OIDC_CLIENT_SECRET_FILE="$HOME/.config/rumo/oidc-client-secret"
export RUMO_API_ORIGIN=https://localhost:8443
export RUMO_FRONTEND_ORIGIN=https://localhost:3443
export NEXT_PUBLIC_API_BASE_URL="$RUMO_API_ORIGIN"
docker compose -f compose.yml -f compose.oidc.yml up -d --build --wait api
docker compose -f ../app/compose.yml up -d --build --wait frontend
../bd/create-first-admin.sh --dev --first-admin
../bd/create-first-admin.sh --dev --company
```

Os dois últimos comandos são cadastros independentes. Use uma conta OIDC com MFA para você e outra para Rosalina. Para uma conta adicional, execute `../bd/create-first-admin.sh --dev --company-user` e informe o UUID da cliente. Consulte o [guia de cadastro](../bd/README.md#primeiro-acesso-e-empresas). Abra a origem HTTPS do frontend e escolha **Entrar com minha conta**. Mantenha os dois arquivos de Compose nas próximas recriações da API com OIDC.

## Produção no Lightsail

Use uma instância Linux com Docker Engine, Compose v2 ou superior com suporte a `--wait-timeout`, Bash, Git e `flock`. Execute os comandos na raiz de `api/` em um terminal administrativo. O banco e a API compartilham o mesmo host e o mesmo daemon Docker. A publicação do frontend fica no [Amplify Hosting](../app/README.md#produção-no-amplify-hosting).

### 1. Preparar o host e a rede

1. Associe um [IPv4 estático à instância](https://docs.aws.amazon.com/lightsail/latest/userguide/understanding-static-ip-addresses-in-amazon-lightsail.html) e aponte o DNS de `api.exemplo.com` para ele. Substitua todos os domínios de exemplo pelos seus.
2. No [firewall do Lightsail](https://docs.aws.amazon.com/lightsail/latest/userguide/amazon-lightsail-editing-firewall-rules.html), publique HTTPS em 443, restrinja SSH às origens administrativas e libere 80 quando necessário para redirecionamento ou validação do certificado. Confira também o IPv6, se estiver ativo. Mantenha 5432 e 8080 fechadas ao público.
3. Execute primeiro o [deploy do banco](../bd/README.md#produção), incluindo as migrações, o papel de serviço e a DSN. O BD cria a rede interna `rumo-insights-prod`. Se personalizar `RUMO_PROD_NETWORK`, exporte o mesmo valor nos dois projetos.
4. Configure um proxy reverso com TLS no host, apontado para `127.0.0.1:8080`. O Compose expõe a API somente em loopback. Ajuste o destino se mudar `RUMO_API_PORT`. Encaminhe os caminhos sem acrescentar prefixo, preserve `Origin`, `Host` e cookies e dimensione limites de envio para os documentos e arquivos ZIP aceitos. A API precisa de saída para o provedor OIDC e, quando configurado, para o SMTP.

Exemplo para o [proxy reverso do Caddy](https://caddyserver.com/docs/quick-starts/reverse-proxy) instalado no host com DNS e portas configurados.

```caddyfile
api.exemplo.com {
    reverse_proxy 127.0.0.1:8080
}
```

### 2. Configurar o acesso individual

Use dois subdomínios HTTPS do mesmo site, por exemplo `app.exemplo.com` no Amplify e `api.exemplo.com` no Lightsail, para o cookie `SameSite=Lax`. No provedor OpenID Connect, registre o cliente web com retorno em `https://api.exemplo.com/auth/callback`. Configure MFA para os perfis que a exigem e vincule a primeira conta ao emissor e ao identificador do usuário conforme o [guia de acesso individual](docs/acesso-individual.md). As migrações de produção não criam usuários fictícios.

Os [segredos do Compose](https://docs.docker.com/compose/how-tos/use-secrets/) são arquivos no host. Mantenha-os fora do Git em `/etc/rumo` com diretório protegido. O processo da imagem usa UID e GID 65532. A DSN preparada pelo BD já usa o login de serviço e o host interno `postgres:5432`. Para copiar o segredo fornecido pelo provedor, ajuste o caminho de origem e execute

```bash
install -d -m 0700 /etc/rumo
install -o 65532 -g 65532 -m 0400 /caminho/protegido/segredo-oidc /etc/rumo/oidc-client-secret
```

Exporte os valores no terminal que executará o script. Para reutilizá-los, guarde as linhas de `export` em `/etc/rumo/api.env` com permissão 0600 e execute `source /etc/rumo/api.env` em cada nova sessão. O script ignora o `.env` de desenvolvimento.

```bash
export RUMO_API_DATABASE_URL_FILE=/etc/rumo/api-database-url
export RUMO_FRONTEND_ORIGIN=https://app.exemplo.com
export RUMO_API_ORIGIN=https://api.exemplo.com
export RUMO_OIDC_ISSUER=https://identidade.exemplo.com
export RUMO_OIDC_CLIENT_ID=rumo-insights
export RUMO_OIDC_CLIENT_SECRET_FILE=/etc/rumo/oidc-client-secret
```

As origens da API e do frontend são exatas, sem caminho ou barra final. O emissor deve coincidir com o valor do provedor. Se necessário, configure `RUMO_OIDC_MFA_ACR` e `RUMO_PRIVATE_MEDIA_HOST` segundo o guia de acesso.

### Primeiro acesso no Lightsail

Após aplicar as migrações e definir as variáveis do provedor, execute em um terminal administrativo no Lightsail, a partir de `api/`

```bash
export RUMO_POSTGRES_PASSWORD_FILE=/etc/rumo/postgres-password
../bd/create-first-admin.sh --production --first-admin
../bd/create-first-admin.sh --production --company
```

A primeira operação cadastra a administração central. A segunda cria a empresa e o acesso individual da administradora cliente. Para outra pessoa da mesma empresa, use `--production --company-user`. Consulte as [opções e verificações do assistente](../bd/README.md#primeiro-acesso-e-empresas). O deploy não precisa repetir esses cadastros. Publicar a API com `--health-only` deixa o login desabilitado.

### 3. Serviços opcionais

Para e-mails de convite, defina o grupo SMTP completo. Para emitir pacotes de portabilidade, aponte para a identidade binária de 32 bytes da instalação. Aplique aos arquivos as mesmas permissões do segredo OIDC. Mantenha uma cópia protegida da chave de portabilidade fora do servidor e preserve-a nas atualizações. Consulte o [guia de portabilidade](docs/portabilidade.md) para a confiança em arquivos de outras instalações.

```bash
# SMTP autenticado
export RUMO_SMTP_ADDRESS=smtp.exemplo.com:587
export RUMO_SMTP_FROM=convites@exemplo.com
export RUMO_SMTP_USER=convites@exemplo.com
export RUMO_SMTP_TLS=starttls
export RUMO_SMTP_PASSWORD_FILE=/etc/rumo/smtp-password

# Portabilidade
export RUMO_PORTABILITY_SIGNING_KEY_FILE=/etc/rumo/portability-seed
```

### 4. Publicar e validar

```bash
./deploy-production.sh
docker ps --filter label=com.docker.compose.project=rumo-api-prod
docker logs --tail 100 rumo-api-prod-api-1
curl -i "http://127.0.0.1:${RUMO_API_PORT:-8080}/readyz"
curl -i "$RUMO_API_ORIGIN/healthz"
curl -i -H "Origin: $RUMO_FRONTEND_ORIGIN" "$RUMO_API_ORIGIN/readyz"
```

O script compila o estágio `production` do Dockerfile a partir do checkout atual, sem os perfis de desenvolvimento. Ele combina `compose.prod.yml` e `compose.oidc.yml` com os complementos de SMTP e portabilidade configurados, verifica a leitura dos segredos pelo usuário da imagem, recria apenas a API e aguarda o estado saudável. Uma substituição em instância única pode interromper o atendimento por alguns segundos.

Os dois endpoints de saúde devem responder HTTP 204. A consulta com a origem correta deve trazer `Access-Control-Allow-Origin` com o domínio da interface. Confira também o login real no frontend e os convites se habilitou SMTP.

Para validar infraestrutura antes de ter um provedor, exporte somente `RUMO_API_DATABASE_URL_FILE` e `RUMO_FRONTEND_ORIGIN` e use `./deploy-production.sh --health-only`. Esse modo substitui a API por uma versão com apenas as rotas de saúde. Execute o deploy normal antes de liberar o acesso aos usuários.

### Atualização e retorno

Faça backup e aplique as migrações do BD antes de publicar a API dependente. Com o checkout atualizado e as variáveis exportadas, execute novamente `./deploy-production.sh`. Para usar uma imagem pronta do mesmo Dockerfile, exporte `RUMO_API_IMAGE` com uma tag versionada ou digest. O script usa a imagem local ou faz o download se ausente. Use `unset RUMO_API_IMAGE` para voltar à compilação local.

Para retornar à versão anterior, use a imagem anterior registrada na saída do deploy, desde que seja compatível com as migrações aplicadas. O deploy da API preserva o container e o volume do PostgreSQL. Em caso de falha, confira os logs e a compatibilidade das versões antes de repetir.

## Conferir o acesso individual

Com a imagem de desenvolvimento da API construída, execute `python3 -B tests/oidc_isolado.py`. Para o aceite em Firefox, execute `python3 -B tests/navegador_individual.py`. Os dois usam PostgreSQL temporário e descartam os usuários criados pelo teste. Veja os [pré-requisitos do navegador](docs/acesso-individual.md#aceite-em-navegador).

## Conferir o layout com dados fictícios

O [relatório de conferência da V8.1.12](docs/aceite-layout-v8.md) registra o mapa de telas, as diferenças e as condições de acesso. Prepare as imagens de desenvolvimento da API e do frontend com Docker Compose antes do teste. O roteiro cria sua própria instalação local com banco temporário.

```sh
python3 -B tests/layout_containers.py --saida /tmp/rumo-layout
```

As identidades fictícias ficam restritas aos testes isolados. Veja os [cenários históricos de referência](tests/cenarios-historicos.md).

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
