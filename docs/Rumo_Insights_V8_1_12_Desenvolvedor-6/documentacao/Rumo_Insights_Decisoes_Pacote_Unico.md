# Rumo Insights — decisões para o pacote único

Revisão de 29/11/2026. Este registro consolida as decisões da revisão do protótipo e os testes de entrega. As alterações desta revisão aguardam implementação conjunta. A correção de identificação V8.1.8 já existe em um ZIP separado. A demonstração consultada no Netlify ainda exibia V8.1.5.

## Experiência do cliente e identidade

- O protótipo deve reproduzir a experiência da versão final em cada perfil, com o mesmo layout, navegação, textos, botões, estados e permissões previstos para o acesso. Usar dados de teste para demonstrar os fluxos. Retirar da experiência do cliente os selos “Dados fictícios”, “Versão de teste” e as notas internas. Instruções de implementação e critérios de teste pertencem à documentação do desenvolvedor.
- Todas as telas têm uma frase curta abaixo do título para explicar o significado da informação ou orientar a ação. Usar linguagem formal, clara e direta em toda a interface e nos documentos.
- Mostrar a empresa em contexto e identificar a pessoa e seu perfil no cabeçalho, por exemplo, Rota Sul e Rafael Dias · RH. Na modalidade white label, usar a marca da parceira e exibir o nome da empresa cliente. Atualizar o nome da empresa quando houver troca de contexto. Aplicar o padrão de marca às telas e aos PDFs. Menção à tecnologia Rumo Insights depende do acordo com a parceira.
- O RH de acompanhamento consulta o andamento da coleta. Após as liberações, consulta os agregados e baixa os relatórios disponíveis ao seu perfil. Na entrega à empresa, ampliar as permissões da mesma conta, conforme autorização, para os módulos contratados, como Inventário, Relatórios e Plano de Ação.
- O Consultor parceiro começa com acesso de apoio à equipe Rumo, limitado às empresas atribuídas e com ações registradas. A configuração da empresa pode restringir o acesso ao acompanhamento em leitura, retirando a edição de Jornada e Plano.

- Revisão de primeiro acesso, áreas internas da equipe Rumo: aprovada. Renomear “Configuração complementar” para “Configurações do ciclo” e “Notas” para “Notas da operação”. Manter “Governança” com uma frase breve que explique os critérios e controles técnicos reunidos na tela. Mover “Próximos módulos” para o planejamento interno da Rumo. Quando um recurso futuro precisar aparecer no protótipo, identificá-lo como “Previsto” no próprio local. Restringir as áreas internas à equipe Rumo autorizada.

## Resultados e acompanhamento

- Na visão do cliente, usar “Resultados do questionário” como nome da opção e como título único da página. Setor, filial, turno e outros recortes entram como filtros conforme o cadastro do ciclo e as regras de privacidade.

| Opção em Resultados | Conteúdo, acesso e texto para o cliente |
|---|---|
| Adesão à coleta | Participação geral, número de questionários finalizados, total de trabalhadores e percentual. Mostrar todos os filtros cadastrados para o ciclo, como filial e setor, respeitando a proteção de recortes que possam identificar respondentes. Atualizar automaticamente em tempo real. Texto sugerido: “Veja a proporção de trabalhadores que concluíram o questionário, no total e por grupo disponível.” |
| Resultados do questionário | Agregados liberados após o encerramento da coleta. O botão fica visível desde o início. Enquanto desativado, exibe “Resultados ainda não disponíveis”. Quando liberado, ativa automaticamente e o aviso desaparece. Texto sugerido: “Consulte as respostas agregadas por dimensão. Esses dados são uma das fontes da avaliação de riscos psicossociais.” |
| Matriz de risco | Reutilizar a matriz 5 × 5 existente, com os principais riscos do ciclo. Exibir ao cliente autorizado após validação e liberação da classificação. Texto sugerido: “Veja os principais riscos do ciclo e como a combinação de probabilidade e severidade define o nível de cada um.” |

- A adesão detalhada sai de Ciclo e links e fica em Resultados → Adesão à coleta. Na visão inicial de acompanhamento, priorizar situação do ciclo, prazo e adesão geral. A navegação “Ver adesão da coleta” aponta para a seção de adesão.
- Na primeira tela de acompanhamento, destacar a situação da coleta acima dos números. Para coleta ativa, mostrar “Coleta em andamento” e indicar o prazo de resposta em separado. Quando houver encerramento registrado, mostrar “Coleta encerrada em [data]”. O fim do prazo, sozinho, não comprova o encerramento. Mostrar separadamente a situação de liberação dos resultados ou o motivo da indisponibilidade.
- Evidência da tela de Rafael, Rota Sul, ciclo 2026-1: aparece o período de 20/10 a 10/11, sem um destaque explícito do estado da coleta. O recorte Empresa toda tem três respondentes e os resultados estão bloqueados por ficar abaixo do mínimo de cinco. O botão “Limpar” fica no bloco de filtros. Rosalina relatou que “Limpar” e as opções de Setor (Todos, Motorista, Logística e Administração) não responderam nessa tela. Na próxima rodada, testar cada filtro, a comparação e o botão Limpar em um cenário com resultados liberados e recortes elegíveis e em outro com bloqueio de privacidade. Verificar se Limpar retorna à visão geral e como trata o seletor de comparação. Registrar o resultado de cada controle, distinguindo bloqueio esperado de falha.
- No texto abaixo dos filtros, retirar “Até 3 filtros” e a explicação de “Combinação”. Mostrar somente a orientação de privacidade: “Para proteger o anonimato, opções que deixariam menos de cinco respondentes no grupo selecionado ou fora dele ficam indisponíveis.” A alteração é no texto da interface.
- Rosalina observou que o acesso como Rafael ainda apresenta o menu antigo, com Resultados, Escuta e Relatórios. No pacote único, aplicar a estrutura já aprovada, incluindo Visão geral, Avaliação e Gestão de riscos, nos acessos do cliente, exibindo para cada perfil os itens autorizados. Conferir o agrupamento, a ordem e os destinos em todos os perfis do cliente. O acesso do Rafael é o exemplo observado. A causa da divergência ainda precisa ser verificada.
- Linha 3 da tabela de revisão, “Resultados do questionário”: Rosalina aprovou o texto para coleta em andamento e o ajuste e destino. Texto aprovado: “A coleta está em andamento. Você já pode acompanhar a adesão. As pontuações agregadas estarão disponíveis após o encerramento e a liberação.” O botão **Ver adesão à coleta** aponta para a tela **Adesão à coleta**. Junto aos gráficos, indicar recorte, número de respostas e direção de cada fator. Usar os rótulos das categorias além das cores.
- Textos complementares propostos para a linha 3. Mostrar o estado da coleta e a disponibilidade dos resultados separadamente. Usar a data de encerramento registrada, quando houver.

| Situação | Texto proposto para a tela |
|---|---|
| Coleta ainda não iniciada | “A coleta ainda não começou.” |
| Coleta suspensa | “A coleta está temporariamente suspensa.” |
| Prazo vencido, sem encerramento registrado | “O prazo para responder terminou em [data]. O encerramento da coleta ainda não foi registrado.” |
| Coleta encerrada, aguardando liberação | “Coleta encerrada em [data]. Os resultados do questionário aguardam liberação.” |
| Coleta encerrada, com respostas insuficientes | “Coleta encerrada em [data]. Para proteger o anonimato, os resultados ficam indisponíveis quando há menos de cinco questionários concluídos.” |
| Resultados liberados | “Coleta encerrada em [data]. Consulte os resultados agregados do questionário.” |
| Recorte indisponível por privacidade | “Os resultados deste recorte estão indisponíveis para proteger o anonimato.” Oferecer **Ver resultado geral** se ele estiver disponível. |

- Linha 4 da tabela de revisão, “Matriz de risco”: aprovada por Rosalina. Oferecer a Matriz de risco como opção própria no menu de Resultados e mantê-la também no Inventário de riscos, junto aos registros detalhados da classificação e às evidências. Usar a mesma classificação do ciclo nos dois caminhos. Na visão de Resultados, exibir a matriz após validação e liberação para pessoas com permissão de consulta. RH e SST são exemplos de perfis que podem receber essa permissão. Oferecer “Ver registro no Inventário” com destino ao registro correspondente, quando autorizado. Identificar os eixos, os níveis e os critérios na legenda.
- A conclusão da avaliação integra o questionário, a escuta qualitativa e outras evidências. O relatório técnico final fica disponível para download depois de concluído, revisado e assinado. A liberação do questionário e a do relatório técnico são eventos distintos.

- Escuta qualitativa: aprovado o uso de IA para agrupar os temas das respostas abertas e produzir o primeiro rascunho da síntese, destacando padrões e pontos a aprofundar. A equipe técnica revisa e valida a síntese antes da liberação ao cliente.

## Ciclo e links

- Linha 17 da tabela de revisão, “Ciclo e links”: validada por Rosalina para implementação no pacote único. Mostrar situação, prazo e link do questionário. Retirar Pendências, Adesão por setor e notas internas de servidor. Mostrar “Prazo vencido” quando aplicável e explicar o efeito antes de confirmar suspensão ou encerramento. Exibir ações de gestão apenas ao RH administrador ou a outro perfil com a permissão correspondente.
- Entrada do trabalhador no questionário: o trabalhador recebe previamente o link da pesquisa no convite da empresa. Ao abrir o link, deve chegar diretamente à tela de apresentação do questionário do ciclo correspondente, com a ação “Iniciar questionário”, sem digitar código nem fazer login. Ajustar a orientação de primeiro acesso para descrever esse percurso e testá-lo até a devolutiva. Sugestão de texto para a tela: “Leia as orientações e selecione Iniciar questionário para começar.”
- Retirar desta tela os blocos Pendências e Adesão por setor. Canal de denúncia e responsável por apurar relatos deixam de aparecer nesse bloco para o cliente. Manter o foco em situação, prazo, aplicação e acesso ao questionário, com gestão do ciclo para os perfis autorizados.
- Mostrar a situação no próprio Ciclo de aplicação. Com a data limite vencida, exibir “Prazo vencido” e bloquear novas respostas. Em Gestão de ciclos, quem tem permissão pode prorrogar o prazo. Uma nova data válida permite voltar a coletar quando o ciclo estiver ativo.
- “Suspender coleta” abre uma janela antes de aplicar a mudança. Explicar que novos envios serão interrompidos temporariamente e que as respostas recebidas serão preservadas. Oferecer Cancelar e Confirmar suspensão. Após confirmação, mostrar “Coleta suspensa” e a ação Retomar coleta. Se o prazo tiver vencido, exigir prorrogação para voltar a receber respostas.
- Aplicar a regra de confirmação a ações que mudam o estado da coleta e a exclusões. Explicar o efeito e identificar o item antes de confirmar. Prever recuperação de exclusões acidentais por pessoa autorizada, preservando vínculos e registrando autor e data da exclusão e da restauração.

## Documentos e exportações

- Revisão de primeiro acesso: Rosalina validou as linhas “Biblioteca colaborativa” e “Relatórios — cliente” para o pacote único.
- Todos os documentos seguem identidade profissional, sóbria e minimalista, com uma família tipográfica, no máximo duas cores na identidade editorial e hierarquia consistente. Usar como referência o relatório técnico existente no próprio protótipo, em Documentação → Relatórios → Indústria Exemplo. Seu PDF exportado ainda precisa de conferência visual.
- Resumo do programa: o download foi confirmado pela usuária. Redesenhar o PDF e agrupar todos os próximos passos em uma tabela por etapa, com Atividade, Responsável e Prazo. Melhorar títulos, espaçamento e quebras de página.
- Relatório técnico: conferir a divergência entre o estado “Assinado” e os botões “Baixar texto do rascunho”. Verificar o conteúdo baixado e alinhar o rótulo à versão efetivamente disponibilizada.
- Inventário: exibir os botões de exportação Word e Excel conforme as permissões. Validar ambos os downloads e abrir os arquivos.
- Nome aprovado na revisão de primeiro acesso: “Documentos compartilhados — acesso externo”. A empresa seleciona os documentos e concede acesso por convite individual temporário, limitado à seleção autorizada.
- Documentos compartilhados — acesso externo: mostrar a mesma situação do documento na tabela e no seletor. No seletor, indicar em campo separado o arquivo que será incluído, por exemplo “Extrato demonstrativo”.

## Verificação antes da entrega

| Área | Critério de aceite |
|---|---|
| Painel e Jornada | Conferir Continuar Jornada, gravação nos três modos de edição, troca de ciclo com alteração pendente e PDF do resumo. |
| Plano de Ação | Conferir contagens no Painel, Plano e extrato fiscal, incluindo o cenário de 10 execuções em 7 setores. Testar o caso Carlos e Joana em todos os pontos de edição, cobrindo aviso, autorização, autoria e preservação do responsável. Aplicar as regras a todo módulo em que o mesmo fluxo exista. |
| Permissões e fluxos internos | Testar botões, gravação e downloads nos perfis aplicáveis, incluindo Consultora, Suporte e RH de acompanhamento. Completar o questionário fictício até a devolutiva. |
| Documentos compartilhados — acesso externo | Conferir prévia com os documentos selecionados e demonstrar criação, expiração e revogação do acesso. Verificar leitura no celular. |
| Celular — navegação e gráficos | Reteste pendente para a próxima rodada. Verificar se botões, menus e cartões respondem ao toque, se a seção ativa é identificável, se gráficos, títulos e legendas são legíveis e se o retorno abre a mesma atividade da Jornada no mesmo ciclo. Conferir os cartões de Plano, Inventário, Evidências e Usuários e os submenus da Jornada. Reproduzir o problema no aparelho e navegador afetados quando disponíveis. |
| Ciclo e resultados | Demonstrar prazo vencido, prorrogação, cancelamento da confirmação, suspensão e retomada. Conferir navegação, estados de liberação, filtros e acesso de leitura. |

O desenvolvedor deve testar os botões, os fluxos e os arquivos gerados. Rosalina valida a experiência, o conteúdo e o layout. No protótipo, demonstrar os comportamentos com dados fictícios. A implementação e a validação em servidor e banco de dados abrangem atualização em tempo real, permissões efetivas, persistência entre sessões, edição simultânea, recuperação de registros, trilha, acessos externos aos documentos compartilhados e guarda privada de originais.

## Diretrizes de trabalho para reduzir o retrabalho

1. Usar este consolidado como referência para a entrega. Conferir as decisões anteriores antes de pedir nova confirmação. Quando houver revisão explícita, aplicar a decisão mais recente e registrar seu alcance.
2. Resolver escolhas técnicas de rotina e reunir em uma única rodada apenas as decisões de produto que dependem de Rosalina. Cabe ao desenvolvedor testar a execução. Rosalina valida a experiência e o conteúdo.
3. Atualizar este documento durante a revisão. Alterar o protótipo em um único pacote após Rosalina encerrar os ajustes. Registrar a versão do pacote e conferir se corresponde à versão publicada.
4. Para cada ajuste, registrar o comportamento esperado, os perfis e telas afetados e o teste que comprova a entrega. Reutilizar regras, componentes e fontes de dados comuns onde se aplicarem.
5. Antes da entrega, executar os fluxos do início ao fim, verificar efeitos nas telas relacionadas, testar permissões e regressões, abrir os arquivos exportados e conferir computador e celular. Registrar evidência, versão testada e verificações pendentes. Distinguir demonstração com dados fictícios da validação com servidor e banco de dados.

## Complementos da conferência de 28 e 29 de novembro

| Tema | Detalhes incorporados ao pacote |
|---|---|
| Painel e Jornada | Painel inicial da administração. Exibir a mesma próxima atividade e o prazo, quando definido, no primeiro bloco do Painel e no topo da Jornada. Continuar Jornada abre a atividade do ciclo selecionado. Usar Abrir Jornada antes do início. Mostrar início efetivo, responsável geral e progresso. Em Atualizações desde seu último acesso, mostrar até três mudanças do ciclo, com data e autoria. Destacar tarefas atribuídas à pessoa conectada. |
| Orientações e designação | Em cada etapa, orientar com propósito, resultado esperado, base normativa, exemplo prático e erro a evitar, distinguindo exigência de orientação. Em Definir responsáveis, usar pessoa cadastrada ou contato institucional e preparar aviso copiável com atividade, prazo e link. Registrar preferência por atualizações. Envio real por e-mail fica para a integração. |
| Andamento e evidências | Padronizar os campos, salvar explicitamente situação, responsáveis, prazo e datas efetivas e confirmar após gravação. Oferecer Salvar e sair, Descartar alterações e Continuar editando. Permitir anexar ou vincular evidência existente e reabrir pelos dois módulos. Anexar não conclui a atividade. Abrir Levantamento preliminar diretamente da Jornada, inclusive sem respostas, com local, atividade, situação observada, fonte e providência. |
| Plano e permissões | Uma linha por medida, com execuções agrupadas e seus próprios responsáveis, abrangência, prazo, situação e evidência. Padronizar contagens no Painel, Plano e Documentos. Mostrar riscos prioritários, atrasos e evidências pendentes separadamente. Permitir vários administradores por projeto e vários responsáveis por execução. Atribuição salva concede a edição prevista e remoção revoga essa autorização, preservadas outras permissões válidas. Registrar autoria, concessão e revogação. Testar isolamento e conflito de edição. |
| Navegação e celular | Manter o grupo ativo aberto, destacar a tela atual e alinhar título e menu. Compactar cabeçalho e contexto. Priorizar campos e ações essenciais nos cartões e tabelas em largura estreita, com rótulos e busca legíveis. Testar atalhos entre módulos e situação completa no Plano. |
| Resumo e documentos | Painel e Jornada usam a mesma prévia e o mesmo PDF do ciclo selecionado. Incluir início, responsável geral, data de geração, concluídas, em andamento e próximos passos. Mostrar datas registradas e evitar cruzamento de ciclos. A revisão e o compartilhamento com o comitê são manuais no protótipo. |
| Documentos compartilhados — acesso externo | Priorizar apresentação acompanhada dos itens selecionados pela empresa. Distinguir extrato, versão aprovada do relatório e evidências. Permitir prévia, exportação para requisições e convite individual temporário com escopo, expiração e revogação. Identificar medida, versão e data do extrato. Em celular, separar execuções e manter Voltar acessível. Testar cenários com PGR e com dispensa já registrada, incluindo o percurso da AEP às medidas e evidências. |
| Anexos reais | Serviço pendente de definição com o desenvolvedor, em conta controlada pela Rumo Saudável. Testar arquivo original, vínculo, acesso autorizado em outro aparelho, isolamento por empresa, restauração e revogação. |
| Aplicação do questionário | Usar texto de consulta voltado ao cliente, como “Consulte como o questionário será aplicado neste ciclo”. Exibir “Preenchido pelo próprio trabalhador” e “Uso de dispositivo compartilhado”, conforme configuração. Retirar as notas de implementação da experiência do cliente. |

Referência da conferência: [Rumo_Insights_Melhorias_da_Jornada.md](https://chatgpt.com/library?file_id=libfile_2b06735b32c881919d29488e45209507&account_id=personal), revisão de 28/11, e decisões discutidas na revisão de 29/11.

## Leitura dos pontos de corte

Na tabela de pontuação do questionário, substituir os rótulos “Risco” e “Proteção” da primeira coluna por “Fator de risco” e “Fator de proteção”. Inserir a legenda logo acima da tabela:

- **Fator de risco.** Quanto maior a pontuação, menos favorável é o resultado.
- **Fator de proteção.** Quanto maior a pontuação, mais favorável é o resultado.

Conferir a correspondência entre a tabela e o cálculo aplicado, incluindo os valores exatos de 33,33 e 66,67. Cada valor deve aparecer em uma única faixa por linha. A alteração de texto entra no pacote único de ajustes.

Retirar a linha **Exposição** da tabela de pontos de corte, incluindo as células “Não” e “qualquer Sim”. A tabela exibe apenas **Fator de risco** e **Fator de proteção**.

Em **Avaliação → Resultados do questionário**, identificar o tipo nas linhas por dimensão (**Fator de risco** ou **Fator de proteção**) e exibir a legenda junto às pontuações, com a mesma redação e direção da tabela de pontos de corte. Usar as mesmas definições nos demais locais em que essas pontuações forem interpretadas, incluindo o bloco **Fatores de proteção identificados**.

- **Fator de risco.** Condição de trabalho que pode prejudicar a saúde, como sobrecarga. Quanto maior a pontuação no questionário, menos favorável é o resultado.
- **Fator de proteção.** Condição de trabalho que ajuda a proteger a saúde, como apoio da liderança. Quanto maior a pontuação no questionário, mais favorável é o resultado.

Critério de aceite. Na visão do cliente, conferir se o tipo e o sentido da pontuação ficam claros sem abrir a metodologia. A legenda se refere à pontuação do questionário. A matriz exibe a classificação da avaliação por probabilidade e severidade.

## Auditoria de usabilidade no primeiro acesso

- Revisar todas as telas acessíveis por perfil, em computador e celular, a partir da perspectiva de alguém que nunca usou a plataforma. Verificar se a pessoa entende onde está, para que serve a tela, o significado dos dados e qual ação pode tomar.
- Nos formulários, verificar campos obrigatórios, instruções de preenchimento quando necessárias, mensagens de erro junto ao campo, confirmação de salvamento e saída com alterações pendentes.
- Manter o item de menu atual destacado e usar o mesmo nome na navegação e no título. Manter as legendas de risco e proteção próximas às pontuações. Verificar os caminhos entre Adesão à coleta, Resultados do questionário, Matriz de risco e Inventário.
- Proposta para validação na auditoria: quando a pessoa sair de uma atividade da Jornada por um atalho, oferecer **Voltar à atividade da Jornada** no destino, retornando à mesma atividade e ao mesmo ciclo. No Painel, **Continuar Jornada** leva ao próximo passo pendente. Exibir cada ação apenas aos perfis com acesso à Jornada.
- Percorrer tarefas completas sem instruções externas, como localizar a matriz a partir do menu, interpretar uma pontuação, preencher e salvar um registro e voltar à atividade de origem. Registrar por tela, perfil e dispositivo o ponto de confusão, a correção e o resultado do reteste. A revisão segue no consolidado até o fechamento do pacote.

