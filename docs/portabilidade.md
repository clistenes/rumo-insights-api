# Portabilidade da empresa

Na área da administradora da empresa, **Exportar documentação e histórico** prepara o download para os ciclos oficiais selecionados. A mesma conta tem 15 minutos para abrir o pedido. Cada download consulta as permissões e as liberações vigentes. Um novo download pode refletir uma alteração feita após o anterior. A trilha registra quem pediu e quem obteve autorização para baixar.

Para distinguir ciclos com o mesmo nome, confira o ano de criação e os oito primeiros caracteres do identificador do ciclo. A seleção, a prévia e o histórico usam o código da origem. Se dois códigos abreviados coincidirem em uma lista, ela mostra os identificadores completos desses ciclos. Ao abrir o histórico de um ciclo, confira o identificador completo em **Ciclo de origem**.

Ao vencer o pedido, a tela mantém os ciclos marcados. Use **Preparar exportação** para obter mais 15 minutos. Se você estiver no botão de download, o foco volta para **Preparar exportação**. Isso também vale quando o servidor informa o vencimento depois do clique. Se você mover o foco durante a espera, ele permanece no controle escolhido.

Em **Plano de ação na exportação**, confira as contagens de medidas, execuções, conclusões, atrasos e pendências de evidência registradas no pacote. Esses totais correspondem ao momento da exportação.

Em **Originais recuperados**, confira o nome, a versão, a autoria, a data e o tamanho. As atas da Jornada indicam as atividades vinculadas. Para um comprovante de execução, o botão mostra o setor ou a abrangência **Empresa toda** quando o pacote contém a revisão correspondente. Se os botões ainda tiverem o mesmo texto, o código ou o caminho do arquivo diferencia as opções. Abra **Dados do original** para consultar o caminho no ZIP e o SHA-256 registrado.

Fechar a seção de exportação ou de recuperação cancela a transferência em andamento. Trocar de ciclo recuperado também cancela o download do original anterior. Arquivos que o navegador já recebeu permanecem no dispositivo.

## Formato do pacote

O ZIP contém `manifesto.json` em UTF-8 e `assinatura.ed25519`, assinatura binária dos bytes exatos do manifesto. Os originais estão em pastas por ano de criação, identificador de ciclo e tipo. Nomes fornecidos pelos usuários ficam no manifesto.

| Campo do esquema 1 | Conteúdo |
| --- | --- |
| `organization`, `name`, `at` | Identidade estável da empresa, nome e instante da exportação |
| `keyId` | SHA-256 hexadecimal dos 32 bytes da chave pública Ed25519 do emissor |
| `cycles[].id`, `name`, `year` | Identificador de origem e identificação legível do ciclo |
| `snapshot` | Instrumento e versão, abrangência, participação oficial em totais, matriz, método registrado, edição da Jornada, plano, monitoramento e eficácia |
| `assessment` | Projeção quantitativa autorizada para a empresa na data do download, quando disponível |
| `files[]` | Identificador, tipo, título, versão, autor, data, vínculos, nome original, tipo de mídia, caminho, número de bytes e SHA-256 de cada original |

A demonstração aceita até 24 mil originais, 240 MiB de conteúdo total e 12 MiB de manifesto por pacote. Os arquivos originais são armazenados e baixados como anexos. Conecte a varredura antimalware do ambiente de destino antes do uso com documentos reais. O ZIP contém dados empresariais legíveis. Na produção, usar transporte autenticado por TLS e armazenamento e entrega criptografados segundo as condições contratadas.

## Retorno em outra instalação

No acesso individual, a administração usa as rotas de portabilidade sob `/auth/organizations/{id}/portability`. Para habilitar a emissão na instalação privada, combine `compose.portability.yml` com os arquivos de produção e de login. Aponte `RUMO_PORTABILITY_SIGNING_KEY_FILE` para a semente Ed25519 binária de 32 bytes da instalação, legível pelo usuário do contêiner. O Compose monta esse segredo para leitura e reserva espaço temporário para processar os pacotes. Preserve uma cópia protegida da identidade fora da máquina. Para aceitar arquivos de uma instalação anterior, monte também o diretório de chaves públicas confiáveis no contêiner e indique o caminho interno em `RUMO_PORTABILITY_TRUST_DIR`.

A empresa de destino usa o mesmo identificador organizacional. O emissor expõe sua **chave pública** em `GET /v1/organizations/{id}/portability/issuer` para a administração da empresa. Para confiar em uma instalação anterior, confira a impressão digital por um canal administrativo independente. Disponibilize os 32 bytes da chave pública como `<impressão-digital>.pub` em um diretório somente leitura e configure `RUMO_PORTABILITY_TRUST_DIR` na API de destino. A demonstração mantém a identidade privada da instalação em um volume Docker dedicado. A recuperação desse volume e a custódia das chaves de produção exigem cópia protegida própria.

Em **Recuperar histórico da empresa**, envie o ZIP e confira a prévia. A confirmação verifica o mesmo manifesto, a assinatura e todos os originais antes da gravação transacional. Um ciclo que já existe, inclusive em produção local da coleta, é preservado e contado como duplicado. Se outro pedido recuperar o ciclo entre a prévia e a confirmação, a confirmação o contabiliza como existente e preserva as versões já gravadas. O histórico recuperado recebe um identificador local e mantém o identificador de origem. A consulta exibe a participação, o plano, a apuração disponível e os arquivos recuperados. A coleta segue separada e não recebe submissões individuais pela importação.

Ao voltar à aba, a tela atualiza a lista de históricos e indica os ciclos recuperados por outra sessão desde a prévia. O ZIP selecionado permanece no formulário. Se todos os ciclos já existirem, a confirmação fica indisponível.

Quando duas confirmações chegam juntas, a API repete uma vez a transação que encontrou conflito. A nova tentativa confere o acesso, a validade da prévia e o ZIP recebido. Confirmar a mesma prévia novamente dentro do prazo devolve as contagens da primeira confirmação. Em prévias diferentes, a segunda contabiliza como existentes os ciclos já recuperados. Se houver novo conflito, confira o pacote outra vez.

Se a resposta da confirmação não chegar, use **Repetir confirmação** enquanto a mesma prévia estiver aberta e válida. Se a primeira tentativa tiver sido gravada, a tela mostra as quantidades dessa tentativa. Se o envio não tiver chegado, a API processa o pacote ao receber a repetição. Ao reabrir o painel, você pode consultar os ciclos já recuperados no histórico.

Ao confirmar pelo teclado, o foco vai para a mensagem com as quantidades de ciclos recuperados e já existentes. Pressione Tab para chegar à lista de ciclos recuperados. Se a prévia tiver ficado indisponível, o foco volta a **Conferir pacote**. Mover o foco para outro controle durante o envio preserva essa escolha.

A prévia mostra o horário limite informado pela API. Depois dos 15 minutos, **Conferir pacote** abre outra prévia usando o ZIP já selecionado. Se o foco estiver em **Confirmar recuperação**, ele volta para **Conferir pacote**. Em contratos com acesso de consulta ou exportação, a administração pode consultar o histórico recuperado e baixar os originais.

O aceite cria um banco e uma API descartáveis, autoriza exclusivamente a chave pública da origem e compara os dados recuperados e o PDF com o ciclo de referência. Também verifica o vencimento e a renovação da prévia, a reprovação de um ZIP adulterado, a repetição do pedido e a reversão de uma falha de armazenamento. Execute com o ambiente fictício ativo e os seeds aplicados. [Aceite de retorno isolado](../tests/retorno_isolado.py)

Para testar também a origem em um banco descartável, execute os comandos abaixo na raiz da API, com o repositório `bd` ao lado. O teste aplica as migrações nas duas instalações e carrega os seis conjuntos de dados fictícios na origem. Não é preciso iniciar o banco de desenvolvimento.

```sh
docker compose build api
python3 -B tests/retorno_isolado.py --origem-isolada
```

Para testar um emissor anterior, execute `python3 -B tests/portabilidade_entre_versoes.py`. O roteiro lê as revisões locais `abad3ba` da API e `8253f1e` do banco pelo Git e cria uma instalação descartável da versão de 3 de dezembro. A versão atual recebe o ZIP com dois ciclos, duas atas e o relatório técnico assinado em Word e PDF. O teste compara o manifesto, a consulta ao histórico e os quatro arquivos baixados com os originais da versão anterior.

O mesmo roteiro restaura uma cópia da base antiga antes de aplicar as migrações atuais. Nessa instalação, a prévia e a confirmação devem reconhecer ambos os ciclos existentes. Em seguida, a empresa exporta um novo ZIP para conferir os arquivos e as contagens após a atualização.

### Recuperação em duas abas do Firefox

Com o Firefox e o geckodriver disponíveis, mantenha os repositórios `app` e `bd` ao lado da API. Prepare as imagens e execute o [teste de navegador](../tests/navegador_retorno.py) a partir da raiz da API.

```sh
docker compose build api
docker compose -f ../app/compose.yml build frontend
python3 -B tests/navegador_retorno.py
```

Na origem, o teste cria dois ciclos de mesmo nome com atas chamadas `ata.txt`. Pelo teclado, a empresa renova dois pedidos vencidos no servidor e baixa um ZIP com o primeiro ciclo e outro com ambos. No destino, a primeira aba confere o pacote completo. A segunda recupera apenas um ciclo. A primeira confirma o ciclo restante e o teste interrompe a leitura da resposta. Ao repetir a confirmação, a empresa recebe as quantidades da primeira tentativa. Durante o download de uma ata, o teste troca de ciclo e confere os bytes do arquivo salvo. Os bancos e as interfaces de demonstração são temporários.

O roteiro verifica o foco após a confirmação e após o vencimento antecipado de uma prévia no servidor descartável. Com os dados do original abertos, mede o painel em 320, 360, 390, 500 e 1.200 pixels no Firefox. Use `python3 -B tests/navegador_retorno.py --prazo` para aguardar também os 15 minutos da prévia parcial, conferir o retorno do foco e validar novamente o mesmo ZIP.

Para conferir uma cópia do destino enquanto ele ainda está em execução, use `python3 -B ../bd/tests/restauracao_documental.py --container-origem NOME_OU_ID --historicos-recuperados`. Indique o PostgreSQL descartável que recebeu o ZIP. A comparação usa uma fotografia consistente, mesmo que uma nova confirmação chegue durante a cópia.

Para verificar também a entrega pela API, execute `python3 -B tests/retorno_apos_copia.py --container-origem NOME_OU_ID` na pasta da API. Esse aceite usa o destino fictício da Alfa, com pelo menos um histórico e um original recuperado. O teste restaura uma fotografia em outra instalação, confere os grupos de dados e abre cada histórico da Alfa. Para cada arquivo, compara o tamanho e o SHA-256 do download com o manifesto. O teste também tenta consultar os mesmos identificadores pela empresa Beta e verifica a recusa. [Aceite pela API após a restauração](../tests/retorno_apos_copia.py)
