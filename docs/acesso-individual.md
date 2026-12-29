# Acesso individual com OpenID Connect

A API oferece login por código de autorização com PKCE S256. O navegador retorna à API, que verifica a assinatura, o emissor, o público, a validade e o nonce do ID token. A associação da conta usa o emissor e o identificador estável da pessoa no provedor. A API gera um identificador aleatório para a sessão local. O cookie é protegido por HTTPS e inacessível ao JavaScript. O PostgreSQL guarda o hash do identificador. A consulta de sessão retorna os vínculos ativos da conta. [Verificação do ID token](https://pkg.go.dev/github.com/coreos/go-oidc/v3/oidc) e [fluxo OAuth 2.0 e PKCE](https://pkg.go.dev/golang.org/x/oauth2).

Para configurar o provedor, HTTPS, MFA e as duas primeiras contas em desenvolvimento, siga o [passo a passo de login em DEV](../README.md#login-individual-em-dev).

## Configuração da instalação privada

1. Registrar um cliente de aplicação web no provedor de identidade. O endereço de retorno é a origem HTTPS pública da API seguida de `/auth/callback`. Configurar a recuperação de conta e os fatores de autenticação no provedor.
2. Configurar o emissor em `RUMO_OIDC_ISSUER`, o identificador do cliente em `RUMO_OIDC_CLIENT_ID`, a origem da API em `RUMO_API_ORIGIN` e a interface em `RUMO_FRONTEND_ORIGIN`. Usar origens HTTPS sem barra final. Para o fluxo com cookie SameSite=Lax, servir a interface e a API no mesmo site, por exemplo em dois subdomínios próprios da instituição.
3. Montar o segredo do cliente a partir do arquivo protegido indicado por `RUMO_OIDC_CLIENT_SECRET_FILE`. Aplicar as migrações e combinar `compose.prod.yml` com `compose.oidc.yml` para habilitar o login na instalação privada. Confirmar a política do emissor antes de incluir em `RUMO_OIDC_MFA_ACR` as classes que comprovam múltiplos fatores, separadas por espaço. A API também reconhece a indicação explícita `mfa` em `amr` no token assinado.
4. Execute o [assistente de cadastro](../../bd/README.md#primeiro-acesso-e-empresas) em `bd/`. Selecione o ambiente e use `--first-admin` para a primeira administração central, `--company` para uma nova cliente ou `--company-user` para uma administradora adicional pelo UUID da cliente. Confira o `sub` individual do provedor e o `RUMO_OIDC_ISSUER` da API. Ativar `NEXT_PUBLIC_RUMO_LOGIN=true` junto de `NEXT_PUBLIC_API_BASE_URL` na compilação da interface.
5. Na interface, usar **Entrar com minha conta**. A própria pessoa digita as credenciais no provedor. Os papéis de administração, revisão, consultoria e operação comercial requerem MFA. Os três papéis básicos são acompanhamento da coleta, integrante da Jornada e integrante do plano. A API confere permissões novamente ao consultar a sessão, inclusive quando o perfil passa a exigir MFA.

## Ciclo de vida

Para publicar tutoriais técnicos em vídeo, configure `RUMO_PRIVATE_MEDIA_HOST` com o nome do servidor HTTPS que controla o acesso aos arquivos. A ajuda também aceita transcrições. Na carteira, o acesso cadastral permite consultar as orientações operacionais. A consulta ao conteúdo técnico requer leitura ou edição técnica e um plano que inclua o material.

O pedido de login expira em cinco minutos e vale uma vez, no navegador que iniciou o fluxo. A sessão local expira após oito horas ou trinta minutos sem atividade autenticada. Os botões de saída permitem encerrar o acesso neste dispositivo ou em todos os dispositivos da conta. A desativação ou troca de identidade da conta também invalida as sessões existentes. Login e saídas explícitas têm registro de auditoria.

A concessão de administração de um projeto do Plano a um integrante também exige autenticação com MFA. A conta básica acompanha os projetos aos quais foi vinculada ou em que responde por execuções.

A administração da cliente pode escolher sua empresa e ciclo oficial, conferir a próxima atividade e os totais do plano, consultar as orientações e baixar o PDF do resumo já emitido. A API valida o contrato, os módulos, a permissão atual e a empresa da versão a cada consulta. A atualização automática da tela não renova o prazo de inatividade. O teste usa um emissor HTTPS local, chaves efêmeras e contas fictícias. A validação com o provedor e os domínios da implantação depende de sua configuração. Os comandos abaixo exercitam o aceite de identidade e a compilação sem os perfis da demonstração.

```sh
docker compose build api
python3 -B tests/oidc_isolado.py
docker compose exec -T api go test -count=1 ./...
```

## Convite para a equipe da cliente

Na sessão da administração, escolha a empresa e abra **Convidar pessoas para a empresa**. Informe nome, e-mail individual e papel. O painel mostra o link, a situação e a validade de sete dias. A administração pode revogar um convite pendente. No aceite, o provedor precisa confirmar o endereço convidado. A API confere novamente o contrato e a permissão de quem convidou antes de associar a identidade e conceder o vínculo. Para o papel de administração, o aceite exige MFA.

Para enviar o link por e-mail, inclua também `compose.smtp.yml` na configuração da instalação. Configure o endereço e a porta em `RUMO_SMTP_ADDRESS`, o remetente em `RUMO_SMTP_FROM`, o usuário em `RUMO_SMTP_USER` e o caminho protegido da senha em `RUMO_SMTP_PASSWORD_FILE`. O modo `RUMO_SMTP_TLS` admite `starttls` e `implicit`. A fila verifica as condições do convite antes do envio. O estado de entrega registra o aceite pelo servidor SMTP. A Jornada usa o mesmo relay para avisos de designação e resumos em PDF. A administração seleciona os contatos e confirma a versão do resumo. O servidor confere o endereço e a autorização novamente na entrega. O teste automatizado usa um servidor TLS local.

## Perfis depois do aceite

Abra **Usuários e permissões** com a administração da cliente. Busque pelo nome ou e-mail. Cada conta aparece uma vez, mesmo que tenha vários perfis na empresa. Em **Editar perfis**, marque ou desmarque administração, acompanhamento da coleta, equipe da Jornada e equipe do Plano. Para remover os quatro perfis, use **Retirar todos os perfis da lista**. Registre o motivo, salve e confirme. Para alterar os perfis da sua própria conta, peça a outra pessoa administradora que faça a alteração.

O sistema registra a autoria, a justificativa e os perfis anteriores e atuais. Ao efetivar a alteração, encerra as sessões da pessoa, preservando o cadastro e as permissões de outras empresas. A remoção do acompanhamento também revoga os vínculos de RH dos ciclos da empresa. Para voltar a conceder acesso após a retirada de todos os perfis dessa lista, emita um novo convite. Confira as atribuições de atividades e projetos quando houver reingresso. Para habilitação técnica, credencial de assinatura ou administração Rumo, consulte o [assistente de perfis e credenciais](../../bd/README.md#perfis-e-credenciais).

## Convite para documentos

No Painel da empresa, abra **Documentos do ciclo**, salve a seleção com o acesso permitido em cada versão e informe o e-mail e a validade em **Convites individuais**. A fila usa o mesmo servidor SMTP com TLS configurado para a instalação. O estado de entrega aparece junto ao convite.

Se outra sessão salvar uma revisão entre a conferência e a apresentação, o painel atualiza os campos e volta o foco para **Documentos compartilhados — acesso externo**. Confira as permissões e abra a apresentação novamente. Uma mudança durante a apresentação fecha a prévia na próxima consulta. Se a mudança ocorrer antes do envio de um convite, o formulário preserva o endereço e a validade. Confira a revisão atual e use **Enviar convite** para confirmar.

Se precisar ajustar permissões enquanto preenche um convite, use **Salvar seleção**. Ao confirmar a revisão, o painel preserva o e-mail e a validade e devolve o foco à seção de documentos compartilhados. O envio ainda depende de **Enviar convite**. Salvar uma nova revisão encerra os convites da revisão anterior.

Com **Convites individuais** aberto, o painel atualiza a lista a cada 15 segundos e ao voltar para a janela. Quando o prazo termina, **Revogar convite** sai da tela. Se o botão estava com o foco, o teclado passa para a situação do convite.

O link recebido abre a página de documentos. O visitante solicita um código, recebe-o no endereço convidado e o informa na página. O código vale dez minutos e permite até cinco tentativas. A consulta dura até trinta minutos, limitada também pela validade do convite. Revogar o convite ou salvar outra revisão da seleção encerra o acesso à versão anterior. Uma liberação de origem retirada também impede o acesso ao documento correspondente.

Ao solicitar o código, o foco vai para o campo de verificação. A página exibe a hora de vencimento e informa quando será possível pedir outro código. Durante o primeiro minuto, repetir o pedido em outra aba mantém o prazo original. Se o convite terminar antes do próximo envio, a opção de reenvio sai da tela.

Depois da verificação, o foco vai para a hora limite da consulta. Ao vencer o prazo ou sair da pasta, o visitante recebe o foco no aviso de encerramento. Enquanto o convite estiver válido, o visitante pode solicitar outro código para voltar a consultar os documentos.

## Aceite em navegador

A partir de `api/`, com as imagens Compose de desenvolvimento, Firefox e geckodriver instalados, execute `python3 -B tests/navegador_individual.py`. O teste usa um banco descartável, compila a aplicação estática e abre portas locais temporárias. Ele percorre login, Jornada, coleta e retorno por designação. Na Jornada, anexa uma ata, vincula o original a outra atividade e segue o atalho pelo teclado. Confere também a edição ao cancelar a navegação, o foco ao confirmar a troca e os bytes do download. O percurso inclui filtros do inventário, execuções do Plano, prévia de documentos e contatos. O emissor TLS e a chave de teste duram apenas durante o aceite.

Na coleta, o servidor de teste simula um erro de gateway depois de gravar a primeira participação. O Firefox repete o envio pelo teclado e confere o foco na confirmação. Ao iniciar para outra pessoa, verifica o setor, as oito páginas de itens e as perguntas abertas em branco. Essa segunda pessoa permanece na última página enquanto a administração encerra a coleta. Ao tentar enviar, recebe o foco no aviso de convite indisponível. O formulário sai da tela e a administração confere o total de participações.

Para conferir a pasta externa, o mesmo teste envia um convite e um código a uma caixa SMTP temporária dentro da instalação fictícia. O navegador segue o endereço recebido, verifica a espera para reenvio, digita o código e abre o Plano selecionado para leitura. O teste confere o foco no campo, no prazo da consulta e na saída. Também percorre os comandos Voltar e Avançar na mesma aba.

O percurso de portabilidade também baixa o ZIP de um ciclo, confere o total de participações e os bytes da ata e identifica o ciclo existente na prévia. Para acompanhar os 15 minutos de validade do pedido e da prévia, execute `python3 -B tests/navegador_individual.py --prazo-portabilidade`. O teste renova as duas operações pelo teclado com o mesmo ciclo e o mesmo arquivo.

Para conferir o prazo real da sessão, execute `python3 -B tests/navegador_individual.py --inatividade`. O primeiro perfil fica com a Jornada aberta. Um segundo perfil entra vinte minutos depois. O teste confere os dois painéis antes do vencimento e aguarda a interface retirar o painel da primeira sessão. Em seguida, verifica os comandos **Sair deste dispositivo** e **Sair de todos os dispositivos** em dois perfis autenticados. Reserve cerca de 35 minutos para o ensaio.
