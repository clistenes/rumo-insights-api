# Rumo Insights — Melhorias da Jornada

## Nesta fase

1. No topo da Jornada, mostrar data efetiva de início, responsável geral, progresso e próxima atividade pendente. O botão **Continuar jornada** abre essa atividade no ciclo selecionado.
2. Em **Definir responsáveis**, selecionar a pessoa cadastrada ou informar seu contato institucional. Preparar o aviso de designação com atividade, prazo e link. Permitir copiar a mensagem e registrar a preferência por receber atualizações.
3. Em **Levantar perigos evidentes**, abrir diretamente o **Levantamento preliminar** do Inventário, inclusive em ciclo sem respostas. Registrar local e atividade, situação observada, fonte e providência.
4. Em **Registrar andamento e referência**, guardar situação, responsável, prazo e datas efetivas de início e conclusão. Permitir vincular uma evidência existente ou anexar um arquivo ao módulo **Evidências e atas**, com acesso pelo vínculo da atividade.
5. Manter nome, descrição breve, base normativa, exemplo prático e erro a evitar visíveis em cada etapa. Usar o Guia do MTE como referência principal para as orientações e o **Saiba mais** para detalhamento e fontes.
6. No topo da Jornada, incluir **Gerar resumo para o comitê**. A prévia reúne empresa, ciclo, data de início, responsável geral, data de referência, etapas concluídas ou em andamento e próximos passos com responsáveis e prazos. O RH revisa e baixa o PDF para compartilhar pelo canal do comitê. Gerar a partir dos registros do ciclo selecionado, sem respostas individuais nem anexos restritos.

## Painel executivo e acesso de gestão

- Manter o Painel executivo como tela inicial do perfil de administração. Abaixo de **Visão geral**, mostrar **Atualizações desde seu último acesso**, com até três mudanças do ciclo selecionado, data e autoria.
- Exibir a próxima atividade do ciclo selecionado no primeiro bloco do Painel Executivo após o login, abaixo do cabeçalho e antes dos indicadores e atualizações. **Continuar Jornada** abre diretamente essa atividade. Usar **Abrir Jornada** quando o ciclo ainda não tiver sido iniciado. Destacar tarefas pessoais apenas quando estiverem atribuídas à pessoa conectada.
- Incluir **Gerar resumo do programa** no Painel, com a mesma prévia e o mesmo PDF disponíveis na Jornada. Exibir data de início, datas de conclusão, atividades em andamento, próximos passos com responsáveis e prazos e data de geração. O RH revisa e compartilha o PDF com o comitê.
- Prever contas individuais para pessoas autorizadas a trabalhar no mesmo cliente. Aplicar permissões no servidor e testar edições simultâneas, com aviso de conflito ao alterar a mesma atividade.

## Revisão do passo a passo

Revisar o conteúdo de todas as atividades com o Guia do MTE como referência principal. Distinguir exigência normativa de orientação prática e tornar explícitos o propósito, o resultado esperado e os exemplos de registro.

### Comunicar e mobilizar → Sensibilizar direção

- **Por que fazer.** Alinhar com a direção o objetivo da avaliação e obter apoio para mobilizar as equipes e viabilizar os recursos necessários.
- **Resultado esperado.** Direção ciente do escopo e dos próximos passos, com responsáveis e recursos acordados. Se houver decisões pendentes, registrar quem decide e até quando.
- **Exemplo de evidência.** Ata breve, e-mail de confirmação ou registro de alinhamento com data, participantes e decisões.
- **Registrar andamento e referência.** Permitir selecionar **Em andamento**, registrar responsável e prazo e usar **Anexar evidência** ou **Vincular evidência existente** na própria atividade. O arquivo fica em **Evidências e atas** e permanece acessível pelo vínculo da atividade. Anexar um arquivo não muda a situação para **Realizada**.
- **Aceite.** Salvar uma atividade em andamento com responsável, prazo e anexo. Reabrir a tela e verificar que a situação permanece em andamento e o arquivo pode ser encontrado tanto na atividade quanto em **Evidências e atas**.

## Formulário de andamento da Jornada

- Usar o campo **Situação** como referência visual para **Responsável**, **Prazo** e **Referência**. Aplicar o mesmo raio dos cantos, borda, tipografia e espaçamento, respeitando a altura do campo de referência.
- Exibir **Salvar andamento** e confirmar **Andamento salvo** após gravar. Salvar a situação selecionada junto com os demais campos e os vínculos de evidência.
- Ao tentar sair da atividade com alterações pendentes, oferecer **Salvar e sair**, **Descartar alterações** ou **Continuar editando**.
- Conferir a consistência visual em computador e celular. Testar as três opções de saída e verificar que o registro anterior é preservado ao descartar.

## Próxima fase

Integrar o envio real por e-mail ao servidor. Começar pelo aviso individual de designação e pelo resumo revisado, com destinatários selecionados. Registrar resultado do envio. Na demonstração, identificar claramente qualquer disparo simulado.

## Aceite do resumo

Em um ciclo com atividades em situações diferentes, conferir se a prévia e o PDF coincidem com a Jornada. Trocar de ciclo e verificar que nenhum dado do ciclo anterior aparece. Conferir se nomes das etapas, responsáveis, prazos e datas estão legíveis e se o PDF pode ser baixado para compartilhamento manual.

## Revisão do protótipo publicado no Netlify — V8.1.1

27/11/2026. Registro de ajustes e testes de aceite da Turma NR-1 simulada.

| Tela ou fluxo | Achado | Ajuste e critério de aceite |
|---|---|---|
| Plano de ação — abrangência | A captura mostra “10 setores”, mas há 10 execuções em 7 setores distintos. Três setores aparecem em mais de um prazo. | Mostrar cada medida uma vez e exibir “10 execuções em 7 setores” neste cenário. Identificar cada execução pela abrangência cadastrada, como setor, turno ou grupo de exposição, e mostrar responsável, prazo, situação e evidência juntos. Preservar os registros distintos ao editar ou reagendar. |
| Plano de ação — layout | O seletor corta “Não iniciada”, a situação se repete logo abaixo e os comandos de evidência quebram em várias linhas. | Exibir a situação completa uma vez e organizar os comandos junto à evidência correspondente. Conferir leitura e acionamento dos controles em computador e celular. |
| Painel executivo e documentos | O painel mostra “9 medidas registradas”, o Plano mostra “8 medidas · 9 aplicações por setor” e Documentos NR-1 mostra “9 ações”. Atrasos e evidências pendentes aparecem no mesmo contador do painel. | Usar os mesmos conceitos, rótulos e fontes de contagem nas três telas. Exibir riscos prioritários, atrasos e evidências pendentes separadamente. Conferir a atualização dos indicadores no mesmo ciclo após editar uma execução. |
| Navegação e Jornada | O menu fecha a cada troca de página. “Painel executivo” abre uma tela intitulada “Visão geral”. Foram abertas 22 páginas do menu administrativo e acionadas oito etapas da Jornada. | Manter aberto o grupo ativo, destacar a página atual e alinhar título e menu. Conferir se cada atalho abre a tela e o ciclo correspondentes. |
| Responsável — tarefas | O Plano mistura tarefas atribuídas ao responsável conectado com tarefas de outras pessoas e exibe comandos de edição em linhas de terceiros. A capacidade de gravar nessas linhas ficou sem verificação. | Destacar as tarefas próprias e restringir a edição conforme a atribuição. Em dados fictícios, atualizar a situação de uma tarefa própria, anexar evidência, salvar e reabrir para verificar a persistência. Conferir o comportamento em tarefas de terceiros. |
| Documentos NR-1 e pasta fiscal | A prévia do Plano fornece um extrato TXT demonstrativo. Como fiscal, a pasta de teste abriu somente com o extrato fictício selecionado, em modo de leitura e sem botão de download. A seleção atual não ofereceu atas, comprovantes ou a versão aprovada do relatório técnico. O acesso foi revogado, o status “Revogado” foi confirmado e nenhum e-mail foi enviado. | Distinguir extrato, relatório completo e comprovante. Permitir selecionar arquivos e versões por item e revisar a composição da pasta antes de gerar o acesso. Dar código a cada medida e registrar a versão e a data de geração do extrato. No teste externo, verificar se o fiscal identifica, na própria pasta, o grupo exposto, a medida, o responsável, o prazo, a situação e a evidência vinculada. Conferir os limites dos arquivos selecionados e testar a reabertura após revogação. |

### Verificações pendentes

- Completar a inspeção visual página a página e testar os atalhos da Jornada até seus destinos.
- Revisar layout e controles em tela estreita nos perfis de administradora, responsável e fiscal.
- Executar o teste de alteração, salvamento e reabertura com anexo no perfil de responsável.
- Repetir os três fluxos na V8.1.4, com dados fictícios, e registrar o resultado por cenário. A auditoria acima corresponde à V8.1.1 publicada. Os ajustes descritos continuam como itens de implementação e aceite.

## Fiscalização de SST — NR-1, NR-17 e dispensa do PGR

Pesquisa de 27/11/2026. O MTE orienta que a inspeção de riscos psicossociais combine, conforme o caso, análise documental, observação do trabalho e entrevistas. O auditor pode verificar a coerência entre a atividade real, a escuta dos trabalhadores, os perigos, os critérios de avaliação, as medidas implementadas e o acompanhamento de sua eficácia. Pode requisitar documentos e obter cópias. A empresa observa o canal e o prazo da notificação, inclusive pelo DET quando indicado.

- **Com PGR.** A NR-17 trata da avaliação ergonômica da organização do trabalho, incluindo fatores psicossociais relacionados ao trabalho. A NR-1 integra esse processo ao GRO. Os resultados da AEP alimentam o inventário do PGR, e as medidas decorrentes entram no plano de ação. A AET aprofunda a análise quando aplicável. Questionário é opcional e seus resultados exigem análise e integração ao processo.
- **ME e EPP dispensadas do PGR.** A dispensa do item 1.8.4 requer grau de risco 1 ou 2, ausência de exposição ocupacional a agentes físicos, químicos e biológicos no levantamento preliminar e declaração digital. Pequeno porte, por si só, é insuficiente. A dispensa é da elaboração do PGR. A AEP registrada é o principal documento para evidenciar a gestão ergonômica e psicossocial, com as medidas e os registros de acompanhamento pertinentes. ME e EPP de grau 1 ou 2 devem realizar AET nos casos do item 17.3.4.1 da NR-17, quando indicada pelo acompanhamento de saúde ou quando a análise de acidente ou doença apontar relação com as condições de trabalho. O MEI tem regra própria de dispensa do PGR no item 1.8.1, com as demais obrigações aplicáveis a verificar.
- **Proposta para a Rumo Insights.** Em Documentos NR-1, permitir que a empresa selecione e apresente os documentos em leitura durante a visita pela própria conta, exibindo apenas a seleção. Prever convite externo individual e temporário como alternativa, com escopo, expiração e revogação. A empresa deve poder exportar os documentos selecionados para atender uma requisição formal. Para ciclos dispensados do PGR, centralizar a AEP, as medidas e as evidências de acompanhamento, sem tornar o inventário do PGR obrigatório nesse fluxo. Registrar o enquadramento da dispensa e sua base.
- **Aceite.** Testar um ciclo com PGR e um ciclo de ME/EPP dispensada. No primeiro, navegar da AEP ao inventário, à medida, à evidência e ao acompanhamento. No segundo, fazer a mesma demonstração a partir da AEP e dos registros de prevenção. Conferir a seleção no modo acompanhado, a exportação e a expiração e revogação do convite. Proposta registrada para implementação e validação.

### Fontes oficiais

- [MTE — Perguntas e Respostas GRO/PGR, maio de 2026](https://www.gov.br/trabalho-e-emprego/pt-br/assuntos/inspecao-do-trabalho/manuais-e-publicacoes/2026/perguntas-e-respostas-gro-pgr-maio-2026)
- [MTE — Programa de Gerenciamento de Riscos e condições de dispensa](https://www.gov.br/trabalho-e-emprego/pt-br/assuntos/inspecao-do-trabalho/pgr)
- [MTE — Texto da NR-17, Portaria MTP nº 423/2021](https://www.gov.br/trabalho-e-emprego/pt-br/assuntos/inspecao-do-trabalho/seguranca-e-saude-no-trabalho/sst-portarias/2021/portaria-mtp-no-423-nova-nr-17.pdf)
- [Regulamento da Inspeção do Trabalho, Decreto nº 4.552/2002, art. 18](https://www.planalto.gov.br/ccivil_03/decreto/2002/d4552.htm)
- [MTE — Domicílio Eletrônico Trabalhista](https://www.gov.br/trabalho-e-emprego/pt-br/servicos/empregador/domicilio-eletronico-trabalhista-det/conheca-o-det/conheca-o-det)

## Revalidação local da V8.1.4 — 27/11/2026

O ZIP e o HTML conferem com os hashes do manifesto da V8.1.4. Em Chromium local e com dados fictícios, passaram novamente 381 combinações de abertura de tela e largura (390, 768 e 1440 px, sete usuários empresariais), 22 cenários de navegador e 25 de lógica. A matriz de abertura mede carregamento, erros e largura do documento, com verificação separada de rolagem de tabela por teclado. Inspeção visual e cobertura de controles por cenário continuam necessárias.

| Prioridade | Evidência na V8.1.4 | Ajuste e aceite |
|---|---|---|
| Alta | Como Carlos Lima, perfil gestor, em 390 px, consegui alterar a situação de uma execução atribuída a Joana Prado. A alteração persistiu após recarregar. | Vincular permissão de edição à atribuição ou à delegação autorizada e destacar as tarefas próprias. Validar com dois responsáveis e uma administradora, incluindo gravação indevida rejeitada e delegação autorizada aceita. |
| Alta | No mesmo percurso, anexei um TXT fictício. A referência ficou ligada à execução após recarregar, mas a prévia declarou que o original não foi armazenado. O formulário salva o nome do arquivo. | Armazenar o binário em ambiente privado sob conta da Rumo Saudável. Só confirmar sucesso após salvar arquivo e vínculo. Verificar reabertura em outro aparelho com usuário autorizado, isolamento entre empresas, restauração e revogação. Anexos reais dependem desse fluxo. |
| Alta | Na pasta fiscal local, código incorreto foi recusado. Código correto abriu só o extrato selecionado, sem download. Depois da revogação, a reabertura foi recusada. A seleção continua restrita a extratos. | Exigir seleção e prévia das versões e evidências, apresentação acompanhada, escopo temporário e revogação. Validar o encadeamento da AEP à medida e à evidência, em cenário com PGR e cenário dispensado. |
| Média | O código ainda usa a quantidade de execuções para rotular “setores” no cabeçalho expandível, repete o status na execução e aplica o responsável da primeira linha ao agrupamento. | Padronizar medidas e execuções no Painel, Plano e Documentos. Mostrar a abrangência e o responsável por execução. Conferir o exemplo de 10 execuções em 7 setores em tela estreita e larga. |
| Média | A Jornada mantém salvamento ao alterar o campo, referência em texto e fluxo de evidências fora da atividade. | Implementar o formulário e os vínculos já definidos neste documento. Testar salvar, descartar, reabrir, alterar ciclo e retomar do Painel. |

Os testes locais não alteraram o endereço publicado nem registraram dados reais. A rodada fiscal em largura estreita e a inspeção visual detalhada de cada tela ainda não foram executadas.

## Inspeção visual e pasta fiscal em tela estreita — V8.1.4

### Pasta fiscal

Teste executado em Chromium com janela de 390 × 844 px e dados fictícios da Indústria Exemplo. Criei um acesso local para apenas o extrato do Plano de ação, com leitura. O código incorreto foi recusado. O correto abriu a pasta com um único documento. A prévia abriu sem botão de download, com rolagem interna e sem transbordamento horizontal da página. A reabertura após revogar o acesso foi recusada. O fluxo passou dentro do escopo de extratos da demonstração.

**Ajuste visual.** A prévia mostra um bloco contínuo de texto. Em tela estreita, separar as execuções por abrangência e usar rótulos em linhas próprias para risco, responsável, prazo, situação e evidência. O botão Voltar deve permanecer fácil de localizar também em extratos longos.

### Interface empresarial

Inspecionei as regiões iniciais das 22 áreas do perfil RH em capturas a 390 e 1440 px. Esta inspeção complementa as 381 verificações automatizadas de abertura e largura. As capturas mostram trechos de telas longas e não equivalem à revisão de todos os estados.

| Onde | Achado visual | Critério de aceite |
|---|---|---|
| Navegação móvel | O cabeçalho ocupa cerca de 190 px e o contexto do ciclo ocupa outros 180 px. O título da tela começa por volta de 410 px. Informações de demonstração e ciclo voltam a aparecer em vários módulos. | Compactar o cabeçalho e o contexto. Em 390 px, exibir o título e o primeiro controle ou indicador essencial sem rolar, mantendo seleção de ciclo e saída acessíveis. |
| Plano de ação e Painel executivo | Na versão móvel, a busca e os atalhos vêm antes da lista de medidas. Em tela larga, o cronograma também antecede a lista. O Painel exibe “Visão geral”, diferente do item de menu. | Tornar a lista e o filtro de situação fáceis de alcançar. Validar as 10 execuções em sete setores, incluindo situação sem corte, responsável por execução e controles junto à evidência. Alinhar título e menu. |
| Evidências e atas, Permissões, Autorizações, Ciclos e Comparativos | As tabelas rolam lateralmente. Colunas como situação, arquivo ou ação são omitidas da vista inicial, apesar da orientação de rolagem. | Mostrar os campos essenciais e a ação principal no cartão ou na linha inicial a 390 px. Preservar tabela completa em tela larga. |
| Buscas em Cadastro, Permissões, Auditoria, Plano e Documentos | O texto de exemplo do campo aparece cortado quando o botão Limpar fica ao lado. | Usar texto de exemplo curto e legível em 390 px. |
| Jornada | A lista das oito etapas aparece antes da tarefa selecionada no celular. Na entrada, o progresso geral está visível, mas falta um destino direto para retomar. | Mostrar o próximo passo e o botão Continuar Jornada antes da lista. Levar à atividade no ciclo selecionado. Testar troca de ciclo e reabertura. |
| Documentos NR-1 | A administração apresenta controles de pasta, revisão e exportação, com tabelas e listas distintas. A pasta externa recebe extratos selecionados. | Distinguir, na seleção e na prévia, extrato, relatório aprovado e evidência. Testar apresentação acompanhada e convite temporário quando essas funções estiverem implementadas. |

Os percursos foram executados em cópia local com dados fictícios. A publicação no Netlify não foi alterada. Os ajustes acima aguardam implementação.

## Permissões do projeto e do Plano de ação

Prioridade alta. Implementação e testes de aceite pendentes.

- A administradora da empresa pode nomear dois ou mais administradores no mesmo projeto, na criação ou depois, em configurações de acesso. Os administradores podem editar o plano inteiro e atribuir responsáveis às execuções do projeto em que foram nomeados. A administradora da empresa pode revogar essa autorização.
- Ao criar ou editar uma execução no Plano de ação, a administradora da empresa ou um administrador do projeto pode selecionar uma ou mais pessoas no campo **Responsáveis**. A atribuição, após ser salva, autoriza essas pessoas a atualizar a situação e registrar evidências naquela execução. A delegação fica explícita na lista de responsáveis.
- Ao retirar alguém da lista, a permissão decorrente da atribuição é revogada. Se a pessoa também for administradora do projeto, continua com a permissão correspondente a esse perfil até que ela seja revogada.
- Aplicar as permissões no servidor. Registrar no histórico quem concedeu ou retirou autorizações, quem mudou as atribuições e quem atualizou a execução, com data e hora.

**Critérios de aceite.** Verificar que dois administradores conseguem editar todo o plano do mesmo projeto e atribuir responsáveis. Repetir o caso de Carlos e Joana: Carlos tem a gravação bloqueada quando somente Joana está atribuída e ele não administra o projeto. Após incluir Carlos, ambos conseguem salvar atualizações e registrar evidências. Após retirar Carlos, a gravação volta a ser bloqueada se ele não tiver outra autorização. Verificar ainda o isolamento entre projetos, a revogação de acesso administrativo e o histórico de cada alteração.


## Revisão das recomendações e pendências para implementação

28/11/2026. Os apontamentos anteriores registram observações da auditoria. Os critérios abaixo refinam a implementação. A revisão é do planejamento.

| Tema | Solução revisada e aceite |
|---|---|
| Painel e Jornada | Mostrar a mesma próxima atividade e o prazo, quando definido, no primeiro bloco do Painel Executivo e no topo da Jornada, antes das etapas. Usar a mesma regra para identificar a próxima atividade do ciclo nas duas telas. Conferir troca de ciclo, ausência de prazo e ciclo concluído. |
| Navegação e celular | Compactar cabeçalho e contexto, manter o grupo ativo do menu aberto e alinhar o título ao menu. Tornar visíveis os campos e comandos essenciais nas telas estreitas. Inspecionar telas representativas de cada perfil e testar os botões e atalhos de ponta a ponta, inclusive os que cruzam módulos. |
| Plano de ação e indicadores | Apresentar cada medida uma vez e agrupar abaixo suas execuções. Exibir abrangência, responsáveis, prazo, situação e evidência por execução. Compartilhar regras de contagem entre Painel, Plano e Documentos. Verificar dez execuções em sete setores e conferir a leitura em celular e computador. |
| Permissões | Manter vários administradores por projeto e vários responsáveis por execução. Autorizar cada alteração no servidor conforme empresa, projeto e papel. Testar atribuição e revogação, escopo entre projetos, autoria no histórico e atualizações simultâneas. |
| Jornada, Inventário e Evidências | Abrir o levantamento do Inventário a partir da etapa correspondente, inclusive em ciclo sem respostas. Usar salvamento explícito de situação, responsáveis, prazo e datas. Vincular evidência existente por referência ao registro original. Confirmar o salvamento apenas após a gravação e verificar a reabertura da atividade e da evidência pelos dois módulos. |
| Documentos e fiscalização | Priorizar apresentação acompanhada de documentos selecionados pela empresa. Na prévia móvel, mostrar uma seção por execução. Prever exportação para requisições formais e convite individual temporário como alternativa. Verificar seleção, versões, expiração e revogação. Usar os dois cenários previstos, com PGR e com enquadramento de dispensa já registrado. |
| Orientações, avisos e resumo | Preservar a orientação prática em cada etapa e gerar prévia e PDF a partir dos mesmos dados do ciclo. Manter aviso copiável e compartilhamento manual no protótipo. Deixar o envio real de e-mail para a integração com o servidor. |

### Pendência para o desenvolvedor — armazenamento privado de anexos

Rosalina vai definir o serviço com o desenvolvedor. A conta deve ficar sob controle da Rumo Saudável. Na avaliação, considerar custo, isolamento por empresa, controle de acesso, backup e restauração, exportação e exclusão. A escolha e a integração ficam pendentes. Até lá, identificar os anexos como simulados. Com o armazenamento integrado, usar um arquivo fictício para verificar gravação do conteúdo, abertura em outro aparelho autorizado, isolamento por empresa, restauração e revogação do acesso externo.

### Ordem de trabalho

Avançar com Painel, Jornada, navegação e Plano de ação no protótipo. Validar os percursos nos perfis de administração, responsável e fiscal. A autorização no servidor e o armazenamento privado são condições para disponibilizar os fluxos correspondentes com documentos reais.
