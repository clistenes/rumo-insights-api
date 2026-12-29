# Ensaios locais e evidências

[Voltar à revisão](README.md) · [Matriz de aceite](aceite.md) · [Rotas e telas](telas.md)

## Referência e ambiente

Revisão de 29/12/2026, horário de Fortaleza. API `e850189`, frontend `4a25e3c`, banco `99829b4`. Os artefatos da revisão são posteriores a essas versões. Prototipação e aplicação foram examinadas separadamente.

- [Plano de execução, seções 1 a 9](../plano-execucao.md) e [escopo Rev5.1](../Rumo_Insights_V8_1_12_Desenvolvedor-6/documentacao/RUMO_INSIGHTS_REV5_1_ESCOPO_V8.md). As revisões vigentes substituem critérios históricos incompatíveis, especialmente T18, T21 e T32. Para os quatro tipos de relato, prevalece a seção 4 do plano.
- [Pacote V8.1.12](../Rumo_Insights_V8_1_12_Desenvolvedor-6/LEIA-ME.md), [pendências](../Rumo_Insights_V8_1_12_Desenvolvedor-6/PENDENCIAS.md), [decisões](../Rumo_Insights_V8_1_12_Desenvolvedor-6/documentacao/Rumo_Insights_Decisoes_Pacote_Unico.md), [Jornada](../Rumo_Insights_V8_1_12_Desenvolvedor-6/documentacao/Rumo_Insights_Melhorias_da_Jornada.md), [primeiro acesso](../Rumo_Insights_V8_1_12_Desenvolvedor-6/documentacao/Rumo_Insights_Tabela_Revisao_Primeiro_Acesso.md), [mudanças](../Rumo_Insights_V8_1_12_Desenvolvedor-6/Rumo_Insights_Planilha_de_Mudancas.xlsx) e [auditoria](../Rumo_Insights_V8_1_12_Desenvolvedor-6/auditoria/Auditoria_Rumo_Insights_V8_1_5.xlsx). “Ajustado na V8.1.11” descreve o protótipo daquela época.
- [HTML de referência](../Rumo_Insights_V8_1_12_Desenvolvedor-6/dist/index.html) com SHA-256 conferido `2a2688bd4f00dc0e2c639ff6ddd9a4c7972d661a8e1b7868539624509e188ca3`. A cópia anterior de `app/docs` tem outro hash. No Firefox servi o HTML em loopback, com fontes locais, sem dependências externas. Os dados permanecem fictícios.
- **DEV persistente**. Frontend respondeu HTTP 200, API pronta em `/readyz` com 204 e consulta de sessão em `/auth/session` com 404. Zero contas no momento da consulta. Os quatro serviços estavam saudáveis. A conferência final repetiu os códigos 200 e 204 e confirmou zero contas no DEV. Para testar login nesse DEV, ainda é preciso configurar o provedor conforme [README da API](../../README.md). Saúde do container não comprova acesso individual.
- **Ensaios de escrita**. Containers locais, bancos PostgreSQL temporários, build estático do frontend com login individual e provedor OIDC local de teste. As credenciais e os dados de produção não foram usados. Em um primeiro ensaio houve tempo limite na abertura de outra sessão do Firefox. As execuções repetidas separadamente concluíram.

## O que rodou

| Ensaio | Resultado e alcance | Evidência |
|---|---|---|
| Protótipo no Firefox | Sete perfis de cliente e três da equipe. No menu das clientes foram acionados 22 destinos para Marina, 18 para Paulo, 15 para Juliana, 10 para Carlos, 9 para Rafael e 22 e 18 para os perfis da turma. Nos três internos foi aberto o diretório de entrada. Contagem de destinos não equivale a testes de todas as ações. | [Títulos da administradora](evidencias/prototipo.txt) e [mapa dos dez perfis](evidencias/perfis.json) |
| Cadastro e entrada reais com identidade de teste | O script de primeiro acesso executou em instalação vazia. Duas contas com papéis distintos, saída e nova entrada. Acionados 6 atalhos de administração e 16 de empresa. A publicação do método não está disponível. | [Rumo](evidencias/admin.png), [empresa](evidencias/cliente.png) e [texto observado](evidencias/preparar-ciclo.txt) |
| API padrão em Go | 8 testes principais aprovados, 15 registros de aprovação com subtestes. Verifica cálculo, privacidade e exclusão das rotas de demonstração. | [Saída](evidencias/go.txt) |
| API com `rumo_oidc_test` | 9 testes principais aprovados, 49 registros de aprovação com subtestes. Inclui testes da suíte anterior. O teste que depende do navegador foi pulado nesta chamada e passou em execução própria. | [Saída](evidencias/oidc.txt) |
| Firefox com ciclo preparado | Jornada, reabertura de rascunho, ata em duas atividades, link de teste invalidado, coleta em dois perfis, retomada em aparelho compartilhado, matriz, teclado, documentos, contato, convite revogado, ZIP e visitante com código em caixa local. Matriz e dez execuções em áreas de conteúdo de 390 e 1200 px. A janela principal teve largura interna mínima de 500 px. | [Saída](evidencias/firefox.txt) e `tests/navegador_individual.py` |
| Aviso e convite após atualização | O aviso apareceu na avaliação e faltou no Painel. O link deixou de ser exibido ao atualizar a coleta. | [Registro](evidencias/alerta.txt) e capturas abaixo |
| Troca de ciclo em componentes reais | Três combinações de revisão no Chromium sem rede. Respostas HTTP simuladas e pedidos interceptados. Erro de contexto confirmado. | [Experimento e reprodução](g1.md) |
| Motor de relatos | 23 subcasos adicionais, todos aprovados. Três de base, doze de setor e oito de origens e repetição. | [Teste](evidencias/revisao_test.go.txt) e [resultado](evidencias/relatos.txt) |
| Arquivos gerados pela API | Leitura de PDFs, extração de texto e verificação de integridade e XML de arquivos Office. Repetição com distribuições de origens distintas. | [Contagens de texto e slides](evidencias/origens.txt) |
| Frontend, cadastro e configuração | 6 testes Node passaram. Cadastro validado nos dois modos em banco descartável. 11 testes com Auth0 simulado passaram. | [Node](evidencias/node.txt), [cadastro](evidencias/accounts.txt) e [Auth0](evidencias/auth0.txt) |
| Referência de cálculo | 21 de 21 casos de `docs/verificar_calculo.py` passaram. O próprio verificador ainda menciona a decisão do mínimo de cinco. O plano vigente já define o limiar. É uma referência separada do produto. | [Verificador](../verificar_calculo.py) e [casos](../casos_de_teste.json) |
| Demonstração antiga | 75 testes Python passaram em rede temporária, com build `rumo_demo`, dados fictícios e caixa de correio local. As rotas dessa compilação estão desativadas na normal. | [Saída](evidencias/demonstracao.txt) |

Os registros de erro de banco na saída de Go pertencem ao caso de falhas simuladas `TestCanceledRequestIsNotADatabaseFailure`, que passou. Os totais de suítes se sobrepõem. A aprovação de um teste automatizado atesta suas afirmações específicas. A matriz não atribui uma porcentagem de conclusão ao sistema.

## Reprodução dos achados no Firefox

### Primeiro acesso

Usar o fluxo `bd/create-first-admin.sh` em duas operações, primeiro administrador Rumo e administradora de uma empresa nova. No ensaio, as chamadas SQL foram direcionadas a um banco descartável com migrações, sem dados prévios. O provedor local de teste forneceu duas identidades distintas. Após entrar como cliente, abrir **Preparar novo ciclo**. Aguardar a mensagem de edição ausente. Como Rumo, abrir **Operação comercial** e verificar os destinos. Os únicos papéis do cadastro inicial são `rumo_admin` e `client_admin`. Ver [dependências](gestao.md).

### Painel, relato e link da coleta

O teste de navegador padrão prepara uma instalação mais avançada em `cmd/api/individual_browser_test.go:73–103`. Para o ensaio adicional, iniciar a Jornada, gerar o convite de teste e abrir a coleta oficial. Na emissão, o link e o QR ficam visíveis. Atualizar e abrir Gerenciar coleta. A emissão anterior não reaparece. Há uma ação para substituir o convite coletivo. Este resultado não significa que o link anterior tenha sido revogado pela atualização.

Registrar cinco respostas válidas em cada um de dois setores, com relatos D20 a D23. Encerrar e atualizar o Painel antes da liberação. Foram exibidos 10 concluídos de 17 elegíveis, adesão de 58,8% e 8 medidas com 8 execuções. A frase “Empresa toda · relato sob apuração” apareceu apenas ao abrir **Resultados e matriz de riscos**. A conferência usou o texto visível completo, inclusive abaixo da dobra. Não se deve copiar para o Painel o detalhe reservado ao revisor.

| Painel após fechamento | Ao abrir a avaliação do mesmo ciclo |
|---|---|
| [![Painel com a coleta encerrada](evidencias/encerrado.png)](evidencias/encerrado.png) | [![Avaliação com o aviso geral](evidencias/avaliacao.png)](evidencias/avaliacao.png) |
| [Texto do Painel](evidencias/painel-encerrado.txt) | [Texto da avaliação](evidencias/avaliacao.txt) |

### Relatos e proteção das origens

Aplicar os 40 itens do instrumento vigente. Em R1 a mesma posição em todos os itens também marca os quatro tipos de relato simultaneamente quando há exposição. A amostra excluída é a única com relato. R2 e R3 exercitam cada um dos quatro tipos separadamente. Em R4 a repetição do cálculo em memória não substitui um teste de falha e recuperação transacional.

Em dois ensaios adicionais do fluxo OIDC, alterei apenas os dados de teste e a captura dos arquivos em uma cópia temporária dos testes Go. Para cada um dos quatro itens, cinco pessoas escolheram Colegas. Entre essas cinco, três ou cinco escolheram também Subordinados. A amostra tinha seis respostas válidas e uma excluída. A contagem de ocorrências nos documentos pode repetir o mesmo tipo por recorte e seção.

- **5 e 3**. Nenhum dos dois nomes apareceu nos dez arquivos. A mensagem de proteção estava presente. No PPTX, uma ocorrência foi separada entre os slides 11 e 12, deixando a continuação sem contexto no início do slide. O gerador divide as linhas em `cmd/api/feedback_slides.go:79–94`.
- **5 e 5**. As duas origens apareceram nos recortes permitidos nos dez arquivos. Testados PDF e Word dos dois relatórios, Word e Excel do Inventário e TXT, Word, PDF e PowerPoint da devolutiva. Ainda falta a conferência equivalente de tela, prévia, pasta acessada por visitante e de outras combinações de recortes.

## Apresentação dos documentos

As colunas mostram a primeira página dos PDFs. À esquerda está a referência da turma. À direita, o relatório emitido no ensaio individual com revisão e credencial fictícias. Os dados de origem são diferentes. A comparação avalia a organização das informações e a apresentação. A diferença de número de páginas não é, isoladamente, um defeito.

| Modelo da Rosalina | PDF gerado no ensaio local |
|---|---|
| [![Executivo de referência](evidencias/executivo.png)](../Rumo_Insights_V8_1_12_Desenvolvedor-6/dist/relatorios/relatorio-executivo-turma26.pdf) | ![Executivo gerado](evidencias/executive_report.png) |
| [![Técnico de referência](evidencias/tecnico.png)](../Rumo_Insights_V8_1_12_Desenvolvedor-6/dist/relatorios/relatorio-tecnico-turma26.pdf) | ![Técnico gerado](evidencias/technical_report.png) |

- **Executivo**. Ambos têm duas páginas. A referência destaca indicadores, aviso e uma tabela com perigo, medida, responsável e prazo. O gerado organiza o conteúdo em listas, exibe códigos D20–D23 e repete três pendências indistinguíveis. Preservar a regra de sigilo atual ao adaptar o modelo.
- **Técnico**. A referência tem 25 páginas, capa e sumário. O ensaio gerou seis páginas e começou na introdução, sem capa e sumário equivalentes. Com texto de escuta vazio, o arquivo passou da seção 8 à 10. Verificar indicação explícita de ausência ou numeração contínua. Ver `cmd/api/report_content.go:36–65,139–174`.
- **Inventário e devolutiva**. O XML do Word do Inventário contém orientação horizontal e dois marcadores de cabeçalho de tabela. O PowerPoint inicial tem 14 slides. Os pacotes abriram estruturalmente. Não foi conferida a paginação no Word de desktop nem a apresentação completa no PowerPoint. Não há gráficos nativos nos arquivos de relatório e apresentação dessa amostra.

## Como repetir os testes centrais

A partir de `api/` com os repositórios irmãos, as imagens locais de desenvolvimento já construídas, Firefox e geckodriver disponíveis. A execução do navegador usa portas temporárias e um banco descartável. O ensaio G1 usa a imagem local indicada no script. O resultado G1 deve ser interpretado pelas requisições capturadas, pois o script valida a execução de três casos, não a correção do produto.

```bash
python3 -B tests/oidc_isolado.py
python3 -B tests/navegador_individual.py
python3 -B ../bd/tests/first_admin.py
python3 -B tests/production_auth0.py
(cd docs && python3 -B verificar_calculo.py)
bash docs/revisao-rosalina/evidencias/g1/test.sh
```

Para o motor, o teste adicional entra por sobreposição de arquivos do Go, sem alterar o pacote original.

```bash
docker run --rm --network none \
  -v "$PWD/cmd:/app/cmd:ro" \
  -v "$PWD/docs/revisao-rosalina/evidencias/revisao_test.go.txt:/tmp/revisao_test.go:ro" \
  -v rumo-api-dev_go-build-cache:/root/.cache/go-build \
  rumo-api-dev-api sh -ec '
    echo "{\"Replace\":{\"/app/cmd/api/revisao_test.go\":\"/tmp/revisao_test.go\"}}" > /tmp/overlay.json
    go test -overlay /tmp/overlay.json -v -count=1 -run "^TestRevisaoRelatos$" ./cmd/api'
```

Não houve ensaio da infraestrutura AWS, do link privado autenticado, de Auth0 real, de SMTP externo ou de Safari em iPhone físico. A conferência deve ser repetida nesses ambientes antes da liberação correspondente.
