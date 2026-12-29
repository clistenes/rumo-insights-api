# Rumo Insights | API

API Go em Docker para o ambiente de desenvolvimento. Os comandos abaixo partem da raiz de `api/`, com `bd/` e `app/` como diretórios irmãos. É preciso ter Docker com Compose ativo.

[Desenvolvimento](#iniciar-o-banco-e-a-api) · [Configurar login em DEV](#login-individual-em-dev) · [Produção no Lightsail](#produção-no-lightsail) · [Build com Auth0](#preparação-automática-com-auth0)

## Manual da Rumo Insights

O [manual de uso para Rosalina (PDF)](docs/Manual-Rumo-Insights-Rosalina.pdf) traz um índice clicável, telas com dados fictícios e instruções para gerenciar as empresas e acompanhar as avaliações. Salve uma cópia da [ficha de reunião preenchível (PDF)](docs/Ficha-de-reuniao-Rumo-Insights.pdf) para cada encontro com uma cliente.

O exemplo de primeiro acesso em DEV dá a Rosalina o perfil **Administração da cliente** para uma empresa. Para gerenciar a carteira geral, ela precisa de **Administração Rumo** (`rumo_admin`). A atuação técnica depende de permissões específicas em cada cliente. Consulte o [assistente de perfis e credenciais](../bd/README.md#perfis-e-credenciais).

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

**O login em DEV também exige um provedor OpenID Connect (OIDC).** A API valida a identidade e o MFA. O script `create-first-admin.sh` vincula essa identidade às permissões no banco local. O Compose básico da seção anterior permite verificar a saúde dos serviços antes de configurar o login. Para rodar apenas os [testes automatizados de acesso](#conferir-o-acesso-individual), o próprio teste fornece um provedor temporário.

Este roteiro usa **Auth0** como exemplo de provedor externo. O frontend, a API e o PostgreSQL rodam localmente. O login precisa de internet para acessar o provedor. Se já tiver outro provedor OIDC, use os parâmetros equivalentes, com um cliente exclusivo de DEV. Mantenha usuários, segredos e URLs de retorno de produção separados.

Antes de começar, siga [Iniciar o banco e a API](#iniciar-o-banco-e-a-api). Execute os comandos em Bash na pasta `api/`, com `curl`, `jq` e [Caddy 2](https://caddyserver.com/docs/install) disponíveis no host. Para o exemplo, use um ambiente Auth0 com suporte a MFA por aplicativo autenticador.

### 1. Registrar o cliente no provedor

1. No [painel do Auth0](https://manage.auth0.com/), abra o seletor de ambientes e crie ou escolha um *tenant* exclusivo de desenvolvimento. Na criação, escolha domínio, região e a classificação **Development**.
2. Em **Applications → Applications → Create Application**, crie `Rumo Insights DEV` do tipo **Regular Web Application**. É a API Go que recebe o código e o troca pelos tokens usando um [cliente confidencial](https://auth0.com/docs/get-started/applications/confidential-and-public-applications).
3. Em **Settings → Allowed Callback URLs**, cadastre exatamente `https://localhost:8443/auth/callback`. Salve em **Save Changes**. O retorno vai para a API. Depois de validar a sessão, ela redireciona o navegador para `https://localhost:3443/`. [Configurações do cliente](https://auth0.com/docs/get-started/applications/application-settings).
4. Confira se **Authorization Code** está habilitado em **Advanced Settings → Grant Types**. A API usa PKCE S256. Em **Credentials**, use autenticação por segredo do cliente, por exemplo **Client Secret Basic**. Localize **Domain**, **Client ID** e **Client Secret** da aplicação para o passo 3. [Fluxos do Auth0](https://auth0.com/docs/get-started/applications/application-grant-types).
5. Na aba **Connections** da aplicação, habilite uma conexão de banco de usuários do Auth0, por exemplo `Username-Password-Authentication`. Se precisar criá-la, use [Authentication → Database](https://auth0.com/docs/connections/database). Essa conexão guarda as identidades no provedor e independe do PostgreSQL da Rumo.

### 2. Ativar o MFA e identificar cada pessoa

1. Em **Security → Multi-factor Auth**, habilite **One-time Password (OTP)** e selecione **Always** como política de MFA. Salve. Essa política abrange o *tenant* de DEV inteiro. [Configurar o MFA](https://auth0.com/docs/secure/multi-factor-authentication/enable-mfa).
2. Em **User Management → Users → Create User**, crie uma conta individual para a administração Rumo e outra para a administração da empresa. Escolha a mesma conexão habilitada no passo 1 e use e-mails distintos. Cada pessoa deve controlar sua própria senha e seu autenticador. [Criar usuários no Auth0](https://auth0.com/docs/manage-users/user-accounts/create-users).
3. Abra o perfil de cada pessoa e copie o **User ID** completo, inclusive o prefixo, por exemplo `auth0|...`. No Auth0, esse valor corresponde ao [campo `sub` do ID token](https://support.auth0.com/center/s/article/Documentation-regard-ID-Token-sub-claim-is-unclear). Guarde a correspondência entre cada e-mail e seu `sub`. O **Client ID** identifica o aplicativo e é comum às duas pessoas.

O primeiro login de cada pessoa inclui o [cadastro do autenticador](https://auth0.com/docs/secure/multi-factor-authentication/multi-factor-authentication-factors/configure-otp-notifications-for-mfa). A API exige que o ID token assinado comprove MFA para os dois perfis. Neste exemplo, o Auth0 envia [`mfa` em `amr`](https://auth0.com/docs/secure/multi-factor-authentication/step-up-authentication/configure-step-up-authentication-for-web-apps) após o desafio. Deixe `RUMO_OIDC_MFA_ACR` vazio. Em outro provedor, só configure classes `acr` que ele garanta representar múltiplos fatores.

### 3. Guardar as configurações fora do Git

Execute o bloco uma vez. Cole o **Domain** sem `https://` nem barra final, por exemplo `dev-abc.us.auth0.com`. O comando consulta o documento público do provedor para obter o emissor exato, preservando a barra final de `issuer` quando presente. O segredo é digitado sem eco e gravado em arquivo separado. O bloco recusa sobrescrever arquivos existentes.

```bash
(
  set -euo pipefail
  umask 077
  dir="$HOME/.config/rumo/dev"
  install -d -m 0700 "$dir"
  if [[ -e "$dir/login.env" || -e "$dir/oidc-client-secret" ]]; then
    echo "Configuração já existente. Confira os arquivos em $dir." >&2
    exit 1
  fi
  read -rp 'Domain do Auth0: ' domain
  [[ $domain =~ ^[A-Za-z0-9.-]+$ ]]
  issuer=$(curl -fsS "https://$domain/.well-known/openid-configuration" |
    jq -er '.issuer | select(startswith("https://"))')
  printf 'Confira o emissor de DEV: %s\n' "$issuer"
  read -rp 'Client ID: ' client
  read -rsp 'Client Secret: ' secret
  printf '\n'
  [[ -n $client && -n $secret ]]
  set -C
  printf '%s' "$secret" > "$dir/oidc-client-secret"
  {
    printf 'export RUMO_OIDC_ISSUER=%q\n' "$issuer"
    printf 'export RUMO_OIDC_CLIENT_ID=%q\n' "$client"
    printf 'export RUMO_OIDC_CLIENT_SECRET_FILE=%q\n' "$dir/oidc-client-secret"
    echo 'export RUMO_OIDC_MFA_ACR='
    echo 'export RUMO_API_ORIGIN=https://localhost:8443'
    echo 'export RUMO_FRONTEND_ORIGIN=https://localhost:3443'
    echo 'export NEXT_PUBLIC_API_BASE_URL="$RUMO_API_ORIGIN"'
    echo 'export NEXT_PUBLIC_RUMO_LOGIN=true'
  } > "$dir/login.env"
)
```

Para outro provedor, informe os valores equivalentes em `$HOME/.config/rumo/dev/login.env` e salve o segredo em `oidc-client-secret` com permissão `0600`. O emissor HTTPS e seus endpoints precisam ser acessíveis e confiáveis também de dentro do container da API. Dentro desse container, `localhost` aponta para a própria API. Mantenha o segredo fora das variáveis `NEXT_PUBLIC_*`.

### 4. Servir a interface e a API em HTTPS

No primeiro terminal, salve o Caddyfile abaixo em `$HOME/.config/rumo/dev/Caddyfile`. O exemplo usa as portas padrão dos containers e restringe a escuta ao computador local. [HTTPS local](https://caddyserver.com/docs/automatic-https#local-https) e [diretiva de escuta do Caddy](https://caddyserver.com/docs/caddyfile/directives/bind).

```caddyfile
{
    auto_https disable_redirects
}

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

Valide e mantenha o proxy em execução. Se já usa o Caddy como serviço, integre os dois blocos de site à configuração existente e recarregue o serviço. Use uma única instância.

```bash
caddy validate --config "$HOME/.config/rumo/dev/Caddyfile"
caddy run --config "$HOME/.config/rumo/dev/Caddyfile"
```

Na primeira execução, o Caddy pode solicitar autorização para confiar na autoridade certificadora local. Se o navegador ainda alertar sobre o certificado, confira a [instalação da autoridade local](https://caddyserver.com/docs/command-line#caddy-trust) e a confiança do Firefox nessa autoridade antes de prosseguir. Mantenha a validação TLS ativa.

### 5. Iniciar os containers com login e verificar a conexão

Em outro terminal na pasta `api/`, carregue o ambiente e suba os serviços. Repita este bloco ao reiniciar o ambiente com o proxy ativo. Use sempre os dois arquivos Compose da API para que a recriação mantenha o OIDC habilitado.

```bash
source "$HOME/.config/rumo/dev/login.env"
docker compose -f ../bd/compose.yml up -d --wait postgres
docker compose -f ../bd/compose.yml exec -T postgres sh /usr/local/bin/rumo-migrate
docker compose -f compose.yml -f compose.oidc.yml up -d --build --wait api
docker compose -f ../app/compose.yml up -d --build --wait frontend
curl -i "$RUMO_API_ORIGIN/readyz"
curl -i -H "Origin: $RUMO_FRONTEND_ORIGIN" "$RUMO_API_ORIGIN/auth/session"
```

Espere **204** em `/readyz` e **401** em `/auth/session` sem cookie. A segunda resposta deve trazer `Access-Control-Allow-Origin: https://localhost:3443`. O 401 confirma que a rota de sessão está disponível. A verificação das credenciais e do MFA acontece no próximo passo.

### 6. Conceder acesso e entrar

No mesmo terminal do passo 5, execute cada cadastro uma única vez. Em outro terminal, carregue `source "$HOME/.config/rumo/dev/login.env"` antes de executar o assistente.

| Operação | Comando a partir de `api/` | O que informar |
| --- | --- | --- |
| Primeiro administrador Rumo | `../bd/create-first-admin.sh --dev --first-admin` | Seu nome, e-mail e o seu `sub`. |
| Empresa da Rosalina | `../bd/create-first-admin.sh --dev --company` | Nome da empresa, nome, e-mail e `sub` da Rosalina. Guarde o UUID da empresa. |
| Outra pessoa na mesma empresa | `../bd/create-first-admin.sh --dev --company-user` | UUID da empresa e dados da nova pessoa, com seu próprio `sub`. |

Confira o emissor e a identidade antes de digitar `CRIAR`. O acesso depende da combinação de `issuer` e `sub`. Veja as [regras do assistente](../bd/README.md#primeiro-acesso-e-empresas).

Abra [a interface local](https://localhost:3443/), clique em **Entrar com minha conta** e conclua o login no provedor. Se for o primeiro uso do OTP, leia o QR Code com o autenticador, digite o código e guarde o código de recuperação em local seguro. Em **Acessos ativos**, confirme **Administração Rumo** na sua conta e **Administração da cliente** na conta da Rosalina. Use perfis de navegador separados para conferir as duas identidades, pois a sessão do provedor pode continuar ativa após sair da Rumo.

### Preparar o primeiro ciclo e habilitar a equipe

Os passos valem para DEV e produção. O bootstrap configura a identidade inicial da Rumo. Cada profissional usa sua própria conta no mesmo emissor. Execute o [assistente de perfis e credenciais](../bd/README.md#perfis-e-credenciais) no host do banco. Use `--production` no Lightsail em lugar de `--dev`.

1. Use `../bd/create-first-admin.sh --dev --grant-role` para habilitar a autoria com `method_admin` e repita para uma **segunda pessoa** com `method_reviewer`. Entre novamente depois de alterar permissões.
2. Em **Governança e importação de instrumentos → Revisão do COPSOQ II-Br da plataforma**, a autoria confere o pacote, informa os direitos e envia o manual. A revisora registra o parecer e o gabarito de conferência. Publique a edição revisada com o perfil de autoria. Não publique documentos fictícios no ambiente real.
3. Configure plano, vigência e capacidade da cliente. Na conta da empresa, confira **Empresa e campos**, cadastre os setores em **Estrutura e população da empresa** e abra **Preparar novo ciclo**. A conta da Rosalina pode permanecer apenas com a administração da cliente.
4. Para liberação e redação, conceda `cycle_reviewer` à pessoa designada no UUID da cliente. Para assinatura, cadastre também a credencial profissional com `--grant-credential`. Confira com `--list-access`. Use `--revoke-credential` e `--revoke-role` para retirar permissões. Para consultorias use `--partner` e os papéis da parceira.
5. Em **Gerenciar coleta**, use o teste descartável antes de abrir a coleta oficial. A mesma aba recupera o convite vigente após recarregar a página. Ao sair da conta, fechar a aba ou vencer a recuperação, a empresa pode emitir outro convite. A substituição invalida o anterior. A pessoa convidada para acompanhar a adesão pelo RH não recebe permissão de revisão.
6. Para uma consulta técnica pela Rumo, solicite acesso à cliente direta com justificativa. A administração da empresa escolhe o ciclo e o prazo, pode recusar ou revogar. A concessão cobre a consulta indicada e não libera o download de anexos.

**Atualização do instrumento.** Esta entrega mudou o texto de participação e o pacote de revisão. Confira o identificador da edição atual, refaça a revisão independente e publique o novo pacote antes de preparar ciclos. Verifique rascunhos e agendamentos da edição anterior antes do deploy. Uma edição de conteúdo diferente não habilita a abertura deles. Os ciclos já abertos conservam o questionário congelado. As propostas avulsas do catálogo aceitam JSON estruturado e classificação assistida por regras locais do texto principal de TXT ou DOCX. Confira cada linha e salve os critérios. A publicação do catálogo é separada da liberação do COPSOQ II-Br.

Consulte o [reteste das pendências do plano e do protótipo](docs/revisao-rosalina/reteste.md) e o [ensaio de restauração do banco](../bd/testes-restauracao.md).

### Diagnóstico do login em DEV

| Sintoma | O que conferir |
| --- | --- |
| `/readyz` retorna 204 e `/auth/session` retorna 404 | A API está sem OIDC. Refaça o passo 5 com o arquivo `compose.oidc.yml`. |
| A API não inicia | Execute `docker compose -f compose.yml -f compose.oidc.yml logs --tail 80 api`. Confira caminho do segredo, emissor, DNS e certificado do provedor. |
| O provedor recusa o retorno | Compare a URL autorizada com `https://localhost:8443/auth/callback`, incluindo porta e caminho. |
| O retorno da API dá 401 após o login | Confira `issuer`, `sub`, permissões ativas e MFA. Tente uma janela privada e conclua um novo desafio sem lembrar o dispositivo. |
| A interface perde a sessão ou acusa erro de origem | Abra a URL HTTPS do passo 6. Use `localhost` nas duas origens e mantenha os endereços de API e frontend sem barra final nas variáveis. |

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

Escolha um dos dois caminhos. Use a [preparação automática](#preparação-automática-com-auth0) para uma instalação nova no Auth0 ou a [configuração manual](#configuração-manual-de-oidc) se o cliente já existe ou usa outro provedor. Use origens HTTPS do mesmo site, como `app.exemplo.com` e `api.exemplo.com`, para o cookie `SameSite=Lax`.

#### Preparação automática com Auth0

No host do Lightsail, a opção `--bootstrap` cria o cliente web da API, configura seu retorno, habilita a conexão de usuários e cadastra o primeiro administrador da Rumo no PostgreSQL. Execute como root, com Python 3.9 ou superior, e os repositórios `api/` e `bd/` atualizados em diretórios irmãos. O provisionamento ocorre no host depois de preparar a imagem. As credenciais administrativas ficam fora do Dockerfile e do Amplify.

| Comando em `api/` | Resultado |
| --- | --- |
| `./build-production.sh` | Prepara somente a imagem. |
| `./build-production.sh --bootstrap` | Prepara a imagem, o cliente Auth0 e o primeiro administrador, sem substituir a API em execução. **Grava no Auth0 e no BD de produção.** |
| `./deploy-production.sh --bootstrap` | Faz a mesma preparação e publica o container da API. Pode ser o único comando do primeiro deploy. |
| `./deploy-production.sh` | Preserva o fluxo com variáveis OIDC manuais. |

**Pré-requisitos da primeira execução**

1. Conclua o [deploy do banco e a criação da DSN](../bd/README.md#produção). A API precisa da migração `0067` e do assistente atualizado. O build não inicializa o volume nem executa migrações.
2. No [Auth0](https://manage.auth0.com/), use um *tenant* de produção com uma conexão de banco de usuários do Auth0. Anote o domínio padrão do *tenant* e o ID da conexão (`con_...`). Revise as conexões habilitadas automaticamente para clientes novos. A automação só habilita a conexão indicada no novo cliente.
3. Ative o [MFA](https://auth0.com/docs/secure/multi-factor-authentication/enable-mfa) com uma política que exija o segundo fator para os administradores. A API exige `mfa` em `amr` no ID token para o fluxo automático. A política global do *tenant* fica sob controle do operador.
4. [Crie ou selecione a identidade](https://auth0.com/docs/manage-users/user-accounts/create-users) do titular na conexão escolhida. O titular precisa confirmar o endereço de e-mail. Copie o **User ID** completo (`auth0|...`). A automação [confere a identidade](https://auth0.com/docs/api/management/v2/users/get-users-by-id), incluindo e-mail verificado e conexão, e cria a organização Rumo Insights, a pessoa, a conta e a permissão `rumo_admin` da aplicação. A senha e o segundo fator permanecem no provedor.
5. Obtenha um [token de curta duração da Management API](https://auth0.com/docs/secure/tokens/access-tokens/management-api-access-tokens/get-management-api-access-tokens-for-production) de uma aplicação administrativa Machine to Machine do mesmo *tenant*. Use a audiência `https://SEU_DOMINIO_AUTH0/api/v2/` e autorize `read:users`, `read:connections`, `read:clients`, `create:clients` e `update:connections`. O token permite [criar o cliente](https://auth0.com/docs/api/management/v2/clients/post-clients) e [habilitar a conexão para esse cliente](https://auth0.com/docs/api/management/v2/connections/patch-clients). Use o token de acesso da Management API, mantendo o segredo da aplicação Machine to Machine no provedor de segredos.

**Configuração persistente**

Em um terminal de produção separado de DEV, salve as linhas seguintes em `/etc/rumo/api.env`, com proprietário root e modo `0600`. Substitua os três domínios. O domínio Auth0 é o padrão do *tenant*, sem protocolo e sem barra final. Para usar um domínio personalizado de identidade, siga a opção manual. Mantenha as variáveis `RUMO_OIDC_*` manuais fora deste fluxo.

```bash
export RUMO_API_DATABASE_URL_FILE=/etc/rumo/api-database-url
export RUMO_FRONTEND_ORIGIN=https://app.exemplo.com
export RUMO_API_ORIGIN=https://api.exemplo.com
export RUMO_AUTH0_DOMAIN=seu-tenant.us.auth0.com
```

**Primeira execução**

A partir de `api/`, ajuste a conexão e os dados do titular. Mantenha as aspas no `sub` por causa do caractere `|`. O exemplo lê o token com a digitação oculta e remove o arquivo temporário ao sair. Em automação, injete `RUMO_AUTH0_TOKEN_FILE` como caminho absoluto de um arquivo exclusivo do root em diretório protegido fora dos repositórios.

```bash
source /etc/rumo/api.env
(
  set -eu
  umask 077
  export RUMO_POSTGRES_PASSWORD_FILE=/etc/rumo/postgres-password
  export RUMO_AUTH0_CONNECTION_ID='con_SUBSTITUA'
  export RUMO_FIRST_ADMIN_NAME='Nome do titular'
  export RUMO_FIRST_ADMIN_EMAIL='titular@exemplo.com'
  export RUMO_FIRST_ADMIN_SUB='auth0|SUBSTITUA'
  RUMO_AUTH0_TOKEN_FILE=$(mktemp /run/rumo-auth0.XXXXXXXX)
  export RUMO_AUTH0_TOKEN_FILE
  trap 'rm -f -- "$RUMO_AUTH0_TOKEN_FILE"' EXIT
  read -rsp 'Access token da Management API: ' token
  printf '\n'
  printf '%s' "$token" > "$RUMO_AUTH0_TOKEN_FILE"
  unset token
  ./build-production.sh --bootstrap
)
```

Antes de publicar, confirme o sucesso do bloco. Se quiser fazer tudo em uma execução, substitua o último comando do bloco por `./deploy-production.sh --bootstrap`. Para publicar após o build ou fazer atualizações posteriores, execute

```bash
source /etc/rumo/api.env
./deploy-production.sh --bootstrap
```

O cliente usa o fluxo Authorization Code, assinatura RS256 e callback `$RUMO_API_ORIGIN/auth/callback`. Confira a saúde e a sessão conforme a [validação da publicação](#4-publicar-e-validar) e use **Entrar com minha conta** no frontend. Após autenticar com MFA, confirme **Administração Rumo**. Para criar a empresa da Rosalina, execute separadamente

```bash
source /etc/rumo/api.env
export RUMO_OIDC_ISSUER="https://$RUMO_AUTH0_DOMAIN/"
export RUMO_POSTGRES_PASSWORD_FILE=/etc/rumo/postgres-password
../bd/create-first-admin.sh --production --company
```

Use um novo terminal para o próximo deploy com `--bootstrap`, sem o emissor manual do comando acima.

**Reexecução e recuperação**

- Guarde uma cópia protegida de `/etc/rumo/auth0/` junto da configuração da instalação. A pasta tem modo `0700` e contém metadados do cliente (`client.json`), o segredo (`oidc-client-secret`, UID 65532 e modo `0400`) e o marcador `complete`. Restaure esses arquivos junto do banco correspondente ao migrar de host.
- Após a conclusão, repita `--bootstrap` sem o token, os dados do administrador e a senha administrativa do banco. O script reutiliza a configuração gravada. Não renova o segredo, não altera a identidade e não restaura acessos revogados. Para trocar domínios ou usar outro cliente, revise o cadastro no provedor e passe à configuração manual.
- Se falhar após salvar o cliente, corrija a causa e repita o primeiro bloco com as mesmas informações e um token válido. A preparação retoma a habilitação da conexão e a concessão. O banco aceita a repetição para a mesma identidade ativa, sem duplicar registros ou permissões.
- Se houver um cliente de mesmo nome ou callback, arquivos incompletos ou resposta incerta durante a criação, a execução para. Confira o painel do Auth0 antes de repetir. Se o cliente já foi criado, restaure a cópia dos arquivos ou configure-o manualmente. Remova o marcador `creating` apenas se confirmou que a solicitação falhou sem criar o cliente e que nenhum outro processo está preparando a instalação.
- Confira os testes sem credenciais reais com `python3 -B tests/production_auth0.py` e `python3 -B ../bd/tests/first_admin.py`. O primeiro simula a API do Auth0 e o segundo usa bancos descartáveis.

#### Configuração manual de OIDC

No provedor OpenID Connect, registre o cliente web com retorno em `https://api.exemplo.com/auth/callback`. Configure MFA para os perfis que a exigem e vincule a primeira conta ao emissor e ao identificador do usuário conforme o [guia de acesso individual](docs/acesso-individual.md). As migrações de produção não criam usuários fictícios.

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

#### Primeiro acesso com configuração manual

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

Na configuração manual, publique com `./deploy-production.sh`. Para o cliente automático, publique com `./deploy-production.sh --bootstrap`. Depois execute as verificações.

```bash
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

Faça backup e aplique as migrações do BD antes de publicar a API dependente. Com o checkout atualizado e as variáveis exportadas, repita o comando de publicação escolhido, incluindo `--bootstrap` no modo automático. Para usar uma imagem pronta do mesmo Dockerfile, exporte `RUMO_API_IMAGE` com uma tag versionada ou digest. O script usa a imagem local ou faz o download se ausente. Use `unset RUMO_API_IMAGE` para voltar à compilação local.

Para retornar à versão anterior, use a imagem anterior registrada na saída do deploy, desde que seja compatível com as migrações aplicadas. O deploy da API preserva o container e o volume do PostgreSQL. Em caso de falha, confira os logs e a compatibilidade das versões antes de repetir.

## Escuta qualitativa com IA local opcional

Em DEV e em produção com OIDC, a escuta funciona manualmente por padrão. Para ensaiar com dados fictícios, use um servidor Ollama isolado, com modelo local já instalado e saída para a internet bloqueada. Configure as seis variáveis no ambiente da API antes de recriar o container com `compose.oidc.yml`. A configuração de demonstração é independente.

| Variável | Valor a definir |
|---|---|
| `RUMO_ESCUTA_PRIVADA_URL` | Origem HTTP ou HTTPS com IP literal privado ou de loopback acessível pelo container. Prefira HTTPS e mantenha o serviço em rede isolada. |
| `RUMO_ESCUTA_PRIVADA_MODELO` | Nome e tag do modelo local, sem usar modelo de nuvem. |
| `RUMO_ESCUTA_PRIVADA_SHA256` | Digest do modelo instalado em 64 dígitos hexadecimais, sem prefixo. |
| `RUMO_ESCUTA_PRIVADA_OPERACOES_MES` | Teto inteiro positivo por contrato e mês, no horário de Fortaleza, somando sugestões e rascunhos. |
| `RUMO_ESCUTA_PRIVADA_ENTRADA_CENTAVOS_MILHAO` | Estimativa inteira de centavos de real por milhão de tokens de entrada. |
| `RUMO_ESCUTA_PRIVADA_SAIDA_CENTAVOS_MILHAO` | Estimativa inteira de centavos de real por milhão de tokens de saída. |

Sem configuração completa, as opções de IA ficam ocultas. A pessoa revisora pode pedir uma sugestão de tema no caderno ou um rascunho para a empresa toda. A API envia somente categorias de um vocabulário fixo, sem texto livre, códigos, nomes ou contagens. No rascunho, cada pessoa conta uma vez por assunto e tanto a base mínima quanto o complemento precisam estar protegidos. O modelo escolhe um dos temas detectados e a API compõe uma pergunta para revisão. Cabe à equipe validar o contexto, divergências e sugestões, revisar e liberar a síntese. A IA não modifica os escores.

Cada tentativa de inferência reserva uma operação antes da chamada, mesmo em caso de falha. A auditoria registra `listening.ai_reserved` e `listening.ai_finished` por contrato e função, sem o conteúdo da consulta. A estimativa em milionésimos de centavo usa os tokens informados e as tarifas da reserva. Uma reserva sem conclusão exige conferência. Essa estimativa não substitui a conciliação de faturas. Em caso de indisponibilidade ou limite atingido, continue manualmente. Antes de qualquer uso real, valide a qualidade do modelo, o isolamento do serviço e as condições de privacidade com os responsáveis.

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
