# Primeiro acesso e comparação das telas

[Voltar à revisão](README.md) · [Decisões de interface](decisoes.md) · [Auditoria de origem](historico.md)

Os números remetem à coluna **Linha na fonte** da aba **Primeiro acesso**. As linhas 19 a 40 correspondem aos 22 destinos abertos no Firefox com Marina Costa no HTML V8.1.12. A ordem abaixo segue a planilha. As outras 12 linhas tratam de vários perfis. O quadro reúne observação no navegador e inspeção dos componentes de acesso individual. A [execução local](execucao.md) distingue os percursos feitos dos testes a repetir.

## O que aparece sem importar os dados do protótipo

- **Administração Rumo**. Operação comercial, Pedidos de transferência recebidos, Consultar empresas, Trilha de auditoria, Meus avisos e Acessos ativos. Em Operação comercial aparecem cadastro, catálogo, pedidos, versões da Jornada, identidade FAROL, tutoriais, módulos e contratos. Não há acesso à publicação do método.
- **Administração da cliente**. Painel da empresa, Preparar novo ciclo, Resultados e matriz de riscos, Adesão à coleta, Gestão contínua, Estrutura e população da empresa, Pedidos de novo ciclo, Contatos da empresa, Convidar pessoas para a empresa, Logomarca nos relatórios, Transferência da empresa, Situação contratual da empresa, Consultar empresas, Trilha de auditoria, Meus avisos e Acessos ativos. Biblioteca, Notificações e Ajuda aparecem dentro de Situação contratual.
- **Cliente com revisão técnica e ciclo encerrado**. Aparecem mais oito destinos no teste preparado. São Jornada de gestão, Gerenciar coleta, Instrumento, Medidas e execuções do plano, Documentos do ciclo, Inventário · Levantamento preliminar, Histórico do ciclo e Metodologia. Os destinos dependem dos componentes disponíveis (`workspace-shell.js:23–45`). A contagem de atalhos não mede completude.

[Marina no protótipo com ciclo encerrado](evidencias/ref.png) · [Empresa nova](evidencias/cliente.png) · [Administrador inicial](evidencias/admin.png) · [Empresa com ciclo encerrado](evidencias/encerrado.png)

## Critérios que atravessam várias telas

| Linha | Perfil ou percurso | Resultado | O que conferir no próximo aceite |
|---|---|---|---|
| 7 | Entrada da cliente | Acesso individual | OIDC substitui o seletor fictício. Nome na lateral e papel em Acessos ativos. Mostrar empresa, ciclo e papel juntos desde a entrada. |
| 8 | RH de acompanhamento | Bloqueio após liberação | Há adesão com CSV e atualização. Repetir com Rafael sem outro papel e abrir questionário agregado, matriz e relatório nos momentos permitidos. Ver N-1. |
| 9 | RH autorizado | Parcial | Faltam o atalho de adesão e o estado de coleta em andamento na mesma navegação de Resultados. Conferir denominador e recorte junto a cada gráfico. |
| 10 | RH e SST | Parcial | Há grade e riscos listados. Falta situar cada perigo na célula e ligar ao registro do Inventário com retorno ao mesmo recorte. |
| 11 | Edição | Parcial | Salvar e retomar rascunho funcionou na Jornada. Ao trocar de tarefa, a confirmação é binária. Testar salvar, descartar e continuar também ao mudar de ciclo. Ver G1. |
| 12 | Resumo do programa | Parcial | Próximos passos por etapa existem. Faltam as tabelas de Atividade, Responsável e Prazo conforme D-36. Conferir cabeçalhos na quebra de página. |
| 13 | Equipe Rumo | Parcial | Diretório e filtros existem. Falta um percurso único da carteira à empresa e de volta com a seleção preservada. |
| 14 | Equipe interna | Parcial | Módulos, conteúdos e metodologia são separados. Confirmar o destino de Governança, notas e módulos futuros por perfil autorizado. |
| 15 | Trabalhador | Exercitado em parte | Firefox concluiu e reiniciou. Rever a apresentação e o termo, o tratamento de erro por campo, o link inválido e a volta à entrada. |
| 16 | Visitante externo | Exercitado em parte | Código em caixa local, leitura e voltar/avançar funcionaram. Repetir com duas versões, download seletivo, revogação durante leitura e celular real. |
| 17 | Toque, foco e gráficos | Exercitado em parte | Matriz e dez execuções abertas em 390 e 1200 px. Conferir menus, zoom, leitor de tela, retorno e Safari físico. |
| 18 | Marca própria | Parcial | Logo de relatório e identidade contratual existem. Cabeçalho, entrada e área individual usam marca fixa. Conferir PDF, convite, coleta e tela externa. |

## Destinos da administradora de RH

| Linha | Tela da referência | Resultado | Na aplicação e critério para encerrar o item |
|---|---|---|---|
| 19 | Painel executivo | Falha reproduzida | Situação, próxima tarefa e contadores aparecem. Falta aviso coletivo no Painel. Conferir também riscos prioritários, Ver adesão à coleta e chamada de continuidade conforme o estado. |
| 20 | Jornada de gestão | Parcial | Oito etapas e 40 atividades. A atividade 1.4 abre o levantamento e volta. Repetir com Plano, acessos e documentos, três modos, retirada de atribuição e edição pendente. |
| 21 | Resultados | Parcial | Adesão separada. Resultados e matriz compartilham seletor para ciclos encerrados. Conferir três opções nomeadas, textos por estado e legendas D-7 a D-25. |
| 22 | Escuta qualitativa | Parcial | Acesso na avaliação. Separar visualmente agrupamento determinístico, temas revisados e conclusão humana. IA de agrupamento indisponível no acesso individual. |
| 23 | Ciclo e links | Parcial | Preparar novo ciclo e Gerenciar coleta. Ao recarregar, o convite desapareceu. Rever confirmações de mudança e a oferta de RH na abertura. |
| 24 | Instrumento | Parcial | Guia no ciclo com itens e escalas. Conferir versão congelada, perguntas adicionais, remoção de notas técnicas para cliente e legenda aprovada. |
| 25 | Inventário de riscos | Parcial | Levantamento preliminar, matriz e caracterização separados. Conferir estado sob apuração, navegação por perigo, bases e exportação Word/Excel por setor. |
| 26 | Plano de ação | Parcial | Medidas e execuções agrupadas, 104 recomendações, responsáveis e anexos. Faltam Suspensa e Cancelada, motivo da reprogramação e fluxo completo de parecer e aprovação. |
| 27 | Monitoramento e eficácia | Parcial | Gestão contínua registra indicadores e revisão. Mostrar exemplo para linha de base e diferenciar concluir execução de comprovar eficácia. Repetir com participação e evidência. |
| 28 | Evolução e comparativos | Parcial | Há comparação de dois ciclos compatíveis. Faltam edição e emissão de comparativos executivo e detalhado. Demonstrar o motivo do bloqueio quando as bases não são comparáveis. |
| 29 | Pesquisas pulso | Demonstração prevista | O HTML mostra a proposta. Há desenho de dados e aviso na demonstração. O acesso individual não oferece o mesmo destino. A coleta recorrente é futura. |
| 30 | Biblioteca de medidas | Parcial | Acesso na área contratual. Conferir atalho a partir do Plano, recusa sem envio, autorização específica e curadoria com outro usuário. |
| 31 | Relatórios | Bloqueio e falha | Edição requer revisor e assinatura exige credencial. G1 reproduzido. Comparar modelos, estado assinado, versão baixada e apresentação da devolutiva. |
| 32 | Evidências e atas | Parcial | Originais vinculados à Jornada e ao Plano. Uma ata em duas atividades foi exercitada. Falta visão conjunta com intervenções, comprovantes e filtros. |
| 33 | Documentos NR-1 | Parcial | Seleção e acesso externo no ciclo. Confirmar AEP com PGR e com dispensa registrada, status idêntico entre seleção e pasta e original restaurado. |
| 34 | Empresa e campos | Parcial | Estrutura e população, marca e ajustes de coleta separados. Falta cadastro simples/completo com identificação empresarial da cliente direta. |
| 35 | Usuários e permissões | Parcial | Contatos, convites e atribuições em áreas separadas. Falta gestão geral da conta já aceita por módulo, com leitura, edição, retirada e validade. |
| 36 | Autorizações à Rumo | Sem equivalente integral | Demonstrar solicitação motivada, módulos, aceite ou recusa pela cliente, vigência, acesso limitado, revogação e histórico. Transferência de carteira tem outra finalidade. |
| 37 | Notificações | Parcial | Meus avisos e preferências na área contratual. Testar prioridades protegidas, frequência, contato sem conta e entrega real, inclusive em caso de falha. |
| 38 | Trilha de auditoria | Exercitado em parte | Consulta e arquivos PDF/CSV no acesso individual. Conferir filtros combinados, pessoa, antes/depois, Jornada, dados empresariais e ausência de conteúdo reservado. |
| 39 | Central de ajuda | Parcial | Ajuda na área contratual. Seletor de parceira na gestão recebe só clientes diretas. Conferir links contextuais, retirada e substituição de vídeo por perfil e plano. |
| 40 | Metodologia | Parcial | Guia no ciclo. Rever fator de risco e de proteção, direção das pontuações, faixas, matriz e exposição conforme D-49 a D-57. |

[Gestão e acesso](gestao.md) detalha os perfis internos e de parceiras. [Método e coleta](metodo.md) trata do trabalhador, do RH e do revisor. [Jornada e documentos](jornada.md) cobre Plano, devolutiva e fiscalização. A [matriz de decisões](decisoes.md) aponta arquivos e linhas. Não se validaram todas as combinações de permissões, dados e tamanhos em cada tela.
