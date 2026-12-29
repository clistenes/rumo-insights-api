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

## Conferir o layout com dados fictícios

O [relatório de conferência da V8.1.12](docs/aceite-layout-v8.md) registra o mapa de telas, as diferenças e as condições de acesso. Prepare as imagens de desenvolvimento da API e do frontend com Docker Compose antes do teste. O roteiro cria sua própria instalação local com banco temporário.

```sh
python3 -B tests/layout_containers.py --saida /tmp/rumo-layout
```

Para percorrer a instalação de desenvolvimento que já está em execução, use o Firefox e o geckodriver da máquina. O [roteiro de navegação](docs/aceite-firefox-local.md) usa um perfil temporário e a demonstração em `http://localhost:3000`.

```sh
python3 -B tests/navegador_sistema.py
python3 -B tests/navegador_sistema.py --largura 320
```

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

## Coleta da etapa 2 em desenvolvimento

Aplique as [migrações e cargas fictícias](../bd/README.md#dados-fictícios-da-etapa-2) e use o [roteiro de coleta](../app/README.md#conferir-a-coleta-e-a-adesão). As rotas abaixo usam o build `rumo_demo`.

| Fluxo | Operação |
| --- | --- |
| Preparação | `GET/POST /v1/organizations/{id}/cycles`. A cliente define finalidade, elegíveis, distribuição opcional por setor, matriz, prazo, mensagem final e perguntas complementares. |
| Operação pela cliente | `POST /v1/organizations/{id}/cycles/{cycleID}/{ação}`. Ações de preparação: `configure`, `test`, `schedule`, `cancel-schedule`, `open`. Ações da coleta: `rotate-invite`, `sector-invite`, `revoke-invites`, `extend`, `suspend`, `resume`, `close`. |
| RH de acompanhamento | `GET /v1/organizations/{id}/monitors` lista as contas aptas para a administradora. `POST .../cycles/{cycleID}/monitor` recebe `accountId` e, para retirar o acesso, `revoke: true`. O RH consulta os contadores em `GET .../cycles`. |
| Trabalhador | `GET /v1/survey` apresenta o instrumento congelado daquele convite. `POST /v1/survey/submissions` recebe consentimento, chave UUID da tentativa, setor quando aplicável, posições das opções a partir de zero, origens e respostas abertas opcionais. A credencial do convite segue no cabeçalho `Authorization: Survey <token>`. |

O PostgreSQL guarda o resumo SHA-256 do token e registra o setor e o ciclo de cada submissão. A abertura, a troca de convite e as mudanças de estado usam o bloqueio do ciclo. Uma abertura agendada fica registrada no banco e é processada pela API de desenvolvimento, inclusive ao voltar de uma interrupção. O encerramento preserva os dados para a apuração da etapa 3.

Com os três serviços ativos nos endereços locais padrão, execute o aceite HTTP e os testes Go. O aceite cria ciclos identificados como conferências com dados fictícios da Alfa e termina com esses ciclos encerrados.

```sh
python3 tests/instrumento_coleta.py
python3 tests/coleta_demo.py
docker compose exec -T api go test -tags rumo_demo ./...
```

Em `GET /v1/organizations/{id}/cycles/{cycleID}/history`, a administradora consulta a sequência de eventos, autoria e alterações de prazo. O questionário público e o perfil de acompanhamento recebem apenas os campos próprios de seus fluxos.

## Apuração da etapa 3 em desenvolvimento

Carregue o [perfil fictício de revisão técnica](../bd/README.md#apuração-da-etapa-3) e siga o [roteiro da interface](../app/README.md#conferir-a-apuração). No fechamento de um ciclo oficial, a API separa participação, base de pontuação e detecção de relatos. A gravação dos resultados agregados e das ações integra a transação do encerramento.

As rotas abaixo partem de `/v1/organizations/{id}/cycles/{cycleID}/assessment` no build `rumo_demo`.

| Operação | Acesso e efeito |
| --- | --- |
| `GET` | Revisão técnica atribuída consulta agregados protegidos. Administração da própria cliente recebe aviso e ações cabíveis e os produtos liberados. |
| `POST /release` e `POST /reviews` | Revisão técnica libera ou retira cada produto e registra revisões com justificativa e evidência. |
| `POST /reprocess` | Revisão técnica recalcula e confere a igualdade com a avaliação gravada, preservando revisões, ações e evidências. |
| `POST /actions/{actionID}` e `GET /actions/{actionID}/evidence` | Administração cliente registra a medida ou conclui com arquivo. O download exige autorização para o ciclo. |
| `GET /export/executivo` e `GET /export/tecnico` | Extratos HTML passam pela mesma projeção de autorização, liberação e confidencialidade da consulta. |

Para verificar nos serviços locais com os três seeds fictícios aplicados, execute na raiz da API. O teste de transação usa ciclos criados pelo aceite HTTP e reverte sua própria massa de teste.

```sh
python3 -B tests/metodo_apuracao.py
python3 -B tests/apuracao_demo.py
docker compose exec -T -e RUMO_ACCEPTANCE_DB=1 api go test -count=1 -tags rumo_demo ./...
```

### Escuta qualitativa em desenvolvimento

A rota `/assessment/listening` do ciclo encerrado considera as respostas abertas e complementares da coleta, inclusive as de questionários excluídos da pontuação. Os temas automáticos são categorias neutras. Contagens distintas por pessoa, denominadores e complementos passam por proteção antes de sair da API. O perfil técnico salva uma síntese própria e registra quais fontes consultou. A cliente recebe somente a revisão atual liberada. O agrupamento é local e determinístico.

Para reproduzir com credenciais e conteúdo fictícios, aplique as migrações disponíveis, carregue as sementes das etapas 1 a 3 e execute `python3 -B tests/escuta_demo.py` com a API de desenvolvimento em execução.

No caderno de campo da demonstração, a revisão técnica pode pedir uma sugestão de tema para a nota que está digitando. Para habilitar o botão, configure `RUMO_ESCUTA_MODELO_LOCAL` na API de demonstração e execute o Ollama com o modelo instalado em `127.0.0.1:11434`, no mesmo espaço de rede da API. Use dados fictícios e configure `OLLAMA_NO_CLOUD=1` no serviço. O pedido leva o texto da nota e o catálogo de temas. A pessoa revisora pode usar a sugestão, editar o tema ou escrever outro antes de salvar. A API verifica no catálogo se o modelo está instalado localmente e confere sua versão novamente após a resposta. O registro de uso contém provedor, nome e digest do modelo, versão das instruções e contagens de tokens. [Catálogo de modelos](https://docs.ollama.com/api/tags) · [Geração com saída estruturada](https://docs.ollama.com/api/generate) · [Configuração local do Ollama](https://docs.ollama.com/faq#how-do-i-disable-ollamas-cloud-features)

O teste no Firefox verifica edição concorrente, consulta das notas pelo teclado, sugestão de tema, liberação e preenchimento manual. Com o Firefox, o geckodriver e as imagens locais de desenvolvimento, execute `python3 -B tests/navegador_escuta.py` para usar o serviço de teste. A opção `--modelo-local qwen2.5:1.5b` percorre as mesmas telas com inferência local e compara as sugestões para seis notas fictícias. Acrescente `--amostra-completa` para conferir as 22 notas. Para repetir com o PC desconectado, use o mesmo volume Docker nas duas execuções. O volume usado no aceite de 28/12 é `--volume-modelos rumo-escuta-aceite-20261228`. [Teste de escuta no Firefox](tests/navegador_escuta.py)

Para experimentar a comparação por significado, configure `RUMO_ESCUTA_METODO_LOCAL=embed` e `RUMO_ESCUTA_MODELO_LOCAL=qwen3-embedding:0.6b`. A API compara a representação numérica da nota com as descrições dos 13 temas e com uma descrição de “Sem tema”. Quando a descrição mais próxima é “Sem tema” ou há empate, o campo fica para preenchimento manual. A API guarda em memória apenas as representações das descrições fixas e as recalcula quando muda a versão do modelo. No teste do Firefox, use `--metodo embed --modelo-local qwen3-embedding:0.6b`. [Representação de texto no Ollama](https://docs.ollama.com/api/embed)

Na revisão da empresa toda, **Preparar rascunho com IA local** analisa as respostas ou notas do tema selecionado. O servidor envia cada texto distinto da seleção ao modelo local. Expressões comuns de e-mail, telefone, documentos e identificadores são mascaradas. Essa filtragem pode deixar passar nomes e detalhes indiretos. Use apenas dados fictícios e sem identificadores. Cada pessoa conta uma vez por tema sugerido. O servidor aplica o limiar e a proteção do complemento e monta perguntas de aprofundamento usando o catálogo. Uma ata fornece contexto à revisão humana. A análise automática do caderno usa registros com participantes.

A prévia aparece ao lado da referência por palavras-chave ou do tema de campo. **Inserir no fim da síntese** acrescenta o rascunho ao texto em edição. Para entregar o texto à cliente, a equipe precisa salvar a revisão e liberar a síntese. Uma alteração nas fontes ou na revisão durante a consulta invalida a sugestão. A análise local tem três minutos por pedido. A edição manual permanece disponível quando o modelo está desligado ou o tempo se esgota.

### Importação assistida e uso da IA na demonstração

Defina `RUMO_INSTRUMENTO_MODELO_LOCAL` com um modelo gerador instalado no mesmo serviço local, como `qwen2.5:1.5b`. Em **Administração metodológica**, crie uma proposta com o questionário e o manual fictícios em TXT UTF-8. Coloque cada pergunta, opção, dimensão ou critério em uma linha. Nos valores explícitos, use por exemplo `Sempre = 2`. A análise recebe até 16 linhas e 1.300 bytes por trecho. Uma linha maior exige preenchimento manual. A administração confere os rótulos sugeridos, corrige ou ignora linhas e acrescenta cada trecho ao formulário. Confira os identificadores, vínculos, fórmulas, direitos e gabaritos antes de salvar. A revisão independente continua obrigatória para publicar. [Percurso no Firefox](tests/navegador_instrumento.py)

Em **Administração Rumo**, abra **Uso e simulação de custos da IA local** e informe o período. O relatório agrupa operações concluídas por empresa, contrato, função, modelo e versão. A empresa atendida por parceira recebe um identificador opaco no relatório. As referências fixas preparadas em memória para o modelo vetorial ficam fora da contagem de tokens das notas. Os preços em reais por milhão de tokens, a receita e o limite informados são usados apenas na simulação no navegador. A conciliação de faturas e o custeio de infraestrutura dependem da implantação.

O levantamento preliminar pode começar no ciclo oficial em preparação. A administração registra local e atividade, situação, fonte e providência. Após o encerramento, a revisão técnica pode vincular a observação à caracterização de um perigo do mesmo ciclo. Execute `python3 -B tests/preliminar_demo.py` para reproduzir esse percurso.

A Jornada usa a carga fictícia da etapa 4 para exercitar Carlos e Joana. A API confere, em cada gravação, o papel vigente, o modo de edição do ciclo e a designação da atividade. Consulte `python3 -B tests/jornada_demo.py` para o aceite dos três modos.

O resumo do programa conserva no banco a prévia e o PDF da mesma geração, com o responsável geral, datas, situações e responsáveis das atividades. Para o teste que abre o PDF e confere o texto e as páginas, disponibilize `pdftotext` (Poppler) no computador que executa `tests/jornada_demo.py`.

O roteiro do ciclo aceita atividades complementares e alteração de sequência. As versões da síntese já geradas conservam seu conteúdo. A visita à Jornada retorna até três eventos posteriores à visita anterior da mesma pessoa no mesmo ciclo. A preferência por atualizações é individual.

### Conferir o convite documental em desenvolvimento

Com as três aplicações e as cargas fictícias em execução, suba a caixa local com `docker compose up -d mailpit`. Na administração da empresa, abra os documentos de um ciclo oficial, salve a seleção de versões e crie um convite com destinatário fictício e validade futura. Abra o e-mail na [caixa de desenvolvimento](http://localhost:8025), siga o link e solicite o código. A segunda mensagem contém o código de uso único. A caixa recebe as mensagens deste ambiente. O convite e a seleção ficam no PostgreSQL.

A partir deste repositório, `python3 -B tests/convite_documental_demo.py` verifica envio, código incorreto, expiração, consulta de versões, acesso direto ao original, saída, troca de seleção e revogação. **Sair da consulta** encerra a sessão no servidor. O convite continua válido até o vencimento, a revogação ou a troca de seleção. O painel do visitante usa a origem da interface configurada em `RUMO_FRONTEND_ORIGIN`.

Com Firefox e geckodriver disponíveis, execute `python3 -B tests/navegador_visitante_demo.py`. O teste retira a liberação da matriz antes do download do inventário e, em outra sessão, durante a transferência. Ao receber a lista atualizada, a página cancela a gravação pendente do Word. A pasta deve preservar a AEP independente e permitir o download de seu original. A revogação do convite encerra também esse acesso. Os arquivos já salvos pelo visitante permanecem no dispositivo.

### Conferir a publicação de tutoriais

Com as seis cargas fictícias aplicadas, a Administração Rumo edita o acervo em **Gestão de tutoriais e vídeos**. O rascunho conserva a edição já publicada para os leitores até que a nova versão seja publicada. A empresa encontra a transcrição em **Ajuda** e, quando há etapa associada, na Jornada. O aceite local é `python3 -B tests/ajuda_demo.py`.

O player dos tutoriais operacionais carrega a referência externa do YouTube por escolha do leitor. Para material técnico, a configuração inicial permite publicar a transcrição protegida pelo contrato. O campo opcional `RUMO_PRIVATE_MEDIA_HOST` admite um hostname HTTPS de mídia privada. O operador precisa conferir que o provedor exige autenticação e controla cada acesso ao vídeo antes de configurar o hostname. A homologação com esse provedor permanece pendente.
