# Rumo Insights — conferência das decisões na V8.1.10

Foram conferidos os 30 itens da aba **Problemas** e os 14 da aba **Revisão de texto** da planilha Auditoria_Rumo_Insights_V8_1_5.xlsx. A tabela de primeiro acesso complementou a revisão. Quando houve decisão posterior, foi considerada a redação mais recente do pacote único.

**Base da conferência.** ZIP da V8.1.10, com `index.html` de SHA-256 iniciado em `f6d92fc8`. Inspeção do código e execução de lógica em Node para estados da coleta, permissões, alertas, dados fictícios, extrato e Jornada. O aceite em navegador e aparelho físico e a situação do link publicado não foram verificados nesta rodada.

| Situação | Itens dos 30 |
|---|---:|
| Implementado localmente | 12 |
| Parcial | 11 |
| Pendente | 3 |
| Exige reteste visual | 2 |
| Sugestão sem aprovação registrada | 2 |

## Decisões e requisitos da auditoria

| ID | Situação | Evidência na V8.1.10 e o que falta |
|---|---|---|
| P1-1 | Implementado | O cartão das empresas da Rumo e o Painel usam `planCounts` para medidas e execuções. |
| P1-2 | Implementado | `companyReportAlert` mostra o alerta agregado depois do encerramento, mesmo com um único relato válido. Aparece no Painel e no Inventário. A linha de risco classificado continua sujeita à regra de cinco respostas. |
| P1-3 | Parcial | Inventário usa respostas válidas. A decisão posterior moveu a adesão para Resultados, que conta questionários concluídos. Falta mostrar ali, de modo explícito, o total analisado por setor para conciliar com o Inventário. |
| P1-4 | Implementado | **Salvar andamento**, **Andamento salvo**, datas efetivas e as três opções ao sair com alterações. O vínculo e o nome do anexo são locais. |
| P1-5 | Implementado | Painel e Jornada chamam o mesmo resumo do ciclo. Prévia e PDF usam tabelas dos próximos passos por etapa, com data de geração e datas de conclusão registradas. |
| P1-6 | Reteste visual | Botões de etapa e seções expansíveis têm implementação. Falta reproduzir e validar no iPhone/Safari afetado com a V8.1.10. |
| P2-1 | Implementado | Há três modos de edição da Jornada. O padrão aplicado é **Só administradores**. |
| P2-2 | Implementado | O estado **Prazo vencido** aparece no Painel e em Ciclo e links. Ações de prorrogação e encerramento aparecem a quem tem permissão de gestão. |
| P2-3 | Reteste visual | Há transformação de tabelas em cartões nos quatro módulos. Falta verificar a altura do título e todos os campos e botões em tela estreita. |
| P2-4 | Parcial | Os dois modos existem. Situação e evidências passam pelo aviso quando aplicável. Em edição e reagendamento, há caminhos reservados à gestão do plano. Falta aplicar o mesmo critério em todos os pontos de alteração e testar Carlos e Joana. |
| P2-5 | Pendente | A base não oferece o caso de 10 execuções em 7 setores nem a conta de Joana. A regra PGR/AEP existe, mas falta um par de cenários de aceite preparado e testado. |
| P2-6 | Implementado | Data inválida mantém o formulário de evidência aberto, marca o campo e mostra a mensagem junto dele. |
| P2-7 | Parcial | Há papéis, carteira atribuída e autorizações para áreas protegidas. O teste em Node confirmou que a consultora ainda recebe **Editar** em Usuários. Faltam a matriz completa de papéis, o ajuste por área e o controle de assinatura por credencial. |
| P2-8 | Parcial | Jornada, situação do Plano e dados principais do cadastro registram alterações. Há edições de campos e permissões que ainda gravam sem valor anterior e novo. |
| P2-9 | Sugestão | O período ainda tem fontes distintas na identificação, no ciclo e em textos de metodologia já emitidos. A sugestão de fonte única está sem aprovação registrada nesta auditoria. |
| P2-10 | Parcial | **Suspensa** e **Cancelada** funcionam. A situação atualiza datas efetivas em alguns fluxos. Falta exibir e gerenciar as datas previstas e efetivas de forma consistente por execução. |
| P3-1 | Pendente | A lista técnica filtra a carteira, mas os indicadores do topo ainda usam a lista global de empresas e assinaturas. |
| P3-2 | Parcial | O seletor mostra situação e arquivo identificado. A tabela ainda é construída por outra rotina e conserva suas próprias situações. |
| P3-3 | Implementado | O extrato gerado inclui versão, data e rótulos como **M1 · Execução 1 · Operação**. Confirmado em Node. |
| P3-4 | Parcial | A busca tenta selecionar linhas de usuários e passou a contar **pessoas**. A deduplicação por identificador, incluindo o painel complementar de contatos, ainda não está garantida. |
| P3-5 | Implementado | A disponibilidade dos resultados tem textos próprios para coleta em preparação, aberta, suspensa, vencida e encerrada. |
| P3-6 | Implementado | A rota antiga permanece como página que orienta o uso do link individual. O formulário antigo ficou inacessível por essa rota. A pasta individual é o fluxo ativo. |
| P3-8 | Implementado | O código gera CSV da Trilha e Word e Excel do anexo psicossocial. Falta retestar o download pelos botões e abrir os arquivos obtidos no navegador da V8.1.10. |
| P3-9 | Implementado | Há exemplos curtos por módulo e sugestões enquanto se digita. A legibilidade em 390 px permanece para o reteste visual. |
| P3-10 | Parcial | Os dados principais têm **Salvar cadastro** e **Salvo**. Matriz e alguns campos complementares continuam com gravação imediata. |
| P3-11 | Parcial | A atividade mostra histórico com data, autoria e campos alterados. A trilha registra antes e depois. Na própria atividade ainda falta identificar expressamente conclusão anterior e reabertura. |
| P3-12 | Sugestão | A confirmação continua fixa no rodapé e pode cobrir comandos. A mudança de posição ou a liberação do toque está sem aprovação registrada nesta auditoria. |
| N-1 | Parcial | Rafael já tem o perfil **RH · acompanhamento**. O teste em Node confirmou leitura de Resultados, Ciclo e Relatórios. Falta a criação em um clique ao abrir o ciclo. A decisão mais recente permite acesso aos agregados e relatórios após as liberações previstas. |
| N-2 | Pendente | A consultora técnica da Rumo tem restrição de carteira e recebe edição em módulos. Falta o perfil de consultor parceiro limitado às empresas atribuídas, com o modo de somente leitura definido no pacote único. |
| N-3 | Parcial | Há filtro por pessoa e período e exportação em PDF e CSV. O relatório ainda herda as lacunas de registro de acessos e de valores anteriores e novos. |

## Revisão de texto

| ID | Situação | Conferência |
|---|---|---|
| T-1 | Parcial | A Metodologia usa **Proteção de identidade**, mas permanecem menções a anonimato em materiais e telas. O texto do filtro segue a decisão posterior do pacote único. |
| T-2 | Parcial | A distinção entre 11 dimensões e 23 subdimensões aparece na metodologia e em partes do instrumento. Permanecem referências a 23 dimensões em outras telas ou documentos. |
| T-3 | Parcial | A lógica usa alerta e ação obrigatória quando aplicável. Falta uniformizar a orientação e o prazo em todas as redações metodológicas. |
| T-4 | Implementado em Resultados | O aviso explica a ação para a empresa toda quando falta o recorte por setor. A redação completa entre módulos requer conferência. |
| T-5 | Implementado | Propósito, resultado esperado e exemplo de evidência estão separados na Jornada. |
| T-6 | Sugestão | Texto de Empresa e campos sobre textos do questionário sem revisão integral comprovada. |
| T-7 | Implementado no ponto principal | O bloco de instruções ao desenvolvedor saiu da apresentação do Instrumento. |
| T-8 | Parcial | **Não relatado** foi substituído por uma frase contextualizada. A redação ainda é genérica para algumas categorias. |
| T-9 | Sugestão | **Não preenchido** continua visível no bloco de ambiente e atividades. |
| T-10 | Sugestão | A expressão com **em risco em burnout e estresse** permanece. |
| T-11 | Parcial | Resultados mostra **Adesão abaixo de...** como título. Falta reaplicar a redação em formatos relacionados, onde aparecer. |
| T-12 | Parcial | O Painel tem cartão com situação e prazo. Próximas atividades ainda usa estados compactos como **Revisão técnica**. |
| T-13 | Sugestão | Permanecem plurais entre parênteses em várias telas. |
| T-14 | Sugestão | A Jornada ainda oferece o modelo em TXT. |

## Complementos do registro e do primeiro acesso

| Decisão | Situação na V8.1.10 |
|---|---|
| Orientação de primeiro acesso, cabeçalhos e identidade | Há frases de orientação nas principais páginas e identificação da empresa/ciclo/pessoa no cliente. A consistência em todas as telas, PDFs e white label continua pendente. |
| Resultados em três opções | Adesão, Resultados do questionário e Matriz de risco estão disponíveis como opções. Grade compartilhada com o Inventário e atalho para o registro. Liberação e privacidade estão na lógica local. |
| Entrada do trabalhador | O convite de um ciclo aberto leva à apresentação com **Iniciar questionário**, sem código digitado ou login. Falta o percurso completo até a devolutiva em navegador. |
| Jornada | Início e responsável geral no topo, datas efetivas, resumo, vínculo de evidência, base normativa e exemplos existem. **Saiba mais** aparece como referências gerais. O aviso copiável existe, mas abre a entrada geral e falta gravar a preferência de atualizações. O retorno aponta à etapa, sem restaurar o foco na atividade específica. |
| Painel executivo | Tem a próxima atividade e os atalhos para a Jornada. **Atualizações desde seu último acesso** permanece pendente. |
| Áreas internas | **Configurações do ciclo**, **Governança** e **Notas da operação** foram adotados. Próximos módulos saiu do menu. |
| Escuta qualitativa e monitoramento | A visualização para o cliente filtra sínteses revisadas. O rascunho por IA real depende de integração. Monitoramento contém exemplo de linha de base e decisão de manter ou ajustar a medida. |
| Documentos compartilhados | Há prévia, seleção, convite simulado com validade e revogação local. A prévia do documento ainda usa bloco contínuo. Faltam originais privados, testes do convite entre dispositivos e o cenário PGR/AEP de ponta a ponta. |

**Aceite em produção.** Login real, isolamento entre empresas, autorizações no servidor, revogação em outra sessão, edição simultânea, histórico protegido, coleta entre dispositivos, envio de e-mails e guarda/restauração de originais dependem da integração. Os testes históricos da V8.1.5 continuam associados à versão em que foram executados.

[Decisões do pacote único](https://chatgpt.com/library?file_id=libfile_178566a79b948191b0257e5ae81744e5&account_id=personal)
