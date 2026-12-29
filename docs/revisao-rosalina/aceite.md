# Matriz de decisões e testes

[Voltar à revisão](README.md) · [Execuções e limites](execucao.md) · [Acesso e administração](gestao.md) · [Método e coleta](metodo.md) · [Jornada e documentos](jornada.md)

Fonte principal · [Rev5.1](../Rumo_Insights_V8_1_12_Desenvolvedor-6/documentacao/RUMO_INSIGHTS_REV5_1_ESCOPO_V8.md), decisões nas linhas 10–29, precedência nas linhas 73–83 e testes nas linhas 506–522 e 542–556. [Plano de execução](../plano-execucao.md), regras nas linhas 472–540 e casos complementares nas linhas 588–608. As decisões DEC da Rev5.1 são diferentes das [linhas D da planilha](decisoes.md). Os testes T01–T32 também são diferentes dos [textos T-1 a T-14](historico.md).

**Como ler**. “Exercitado” indica um comportamento observado na revisão local, limitado à coluna de evidência. “Parcial” inclui implementação com lacunas ou critérios ainda sem comprovação conjunta. “Bloqueio” identifica uma dependência sem caminho operacional encontrado. “Demonstração” delimita o cenário fictício. “Futuro” segue o horizonte do pacote. Os testes de integração usam dados previamente preparados. Não há aprovação clínica, jurídica, editorial ou de produção nesta matriz.

## Decisões da responsável pelo produto

| ID | Critério | Situação | Evidência e limite |
|---|---|---|---|
| DEC-01 | Link individual e código por e-mail | Exercitado em parte | Firefox leu documento permitido e voltou à pasta, com código local. Validade, revogação e downloads têm testes adicionais na demonstração. Repetir com SMTP real e outro aparelho. |
| DEC-02 | Pessoa com ou sem conta | Parcial | Cadastro de contato e convite exercitados. Conferir unificação de vínculo existente e a administração de permissões após o aceite. Lembrete não pode criar acesso. |
| DEC-03 | Pulso | Demonstração prevista | Protótipo visual, desenho no banco e aviso de demonstração. Falta a indicação equivalente no acesso individual se o módulo estiver visível. A operação recorrente ficou para evolução. |
| DEC-04 | Ciclos simultâneos e abrangência | Parcial | Há seleção de ciclo e dados congelados. Conferir sobreposições com unidades e grupos. G1 demonstrou retenção indevida de textos na troca. |
| DEC-05 | Central de Aprendizagem | Futuro | Previsão de arquitetura. Cursos, matrículas e certificação estão fora do aceite da V8. |
| DEC-06 | Tutoriais e vídeos por modalidade | Parcial | Gestão e acesso existem. Seletor de parceira sem opções compatíveis. Testar vídeo, alternativa externa, marca e retirada em sessão ativa. |
| DEC-07 | Revisão técnica e aprovação configuráveis | Bloqueio operacional | Há revisão e liberação. Instalação nova não habilita revisor nem credencial. Fluxo de aprovação do Plano e configuração por empresa incompletos. |
| DEC-08 | Comparação numérica e interpretação | Parcial | Dois ciclos, linha, tabela, variação e revisão humana. Confirmar critérios homologados de interpretação, comparabilidade e contextos diferentes. |
| DEC-09 | Identidade FAROL por contrato | Parcial | Marca contratual versionada e logotipo de relatório. Verificar aplicação de ponta a ponta com marca própria, inclusive entrada, coleta, e-mails e arquivos. |
| DEC-10 | Notificações ajustáveis com prioridades protegidas | Exercitado em parte | Destinatários, frequência e prioridades implementados. Falta ensaiar entregas reais, falha e novas tentativas. WhatsApp é sugestão. |
| DEC-11 | Estrutura e grupos opcionais | Parcial | Há estrutura, versões e vínculos. Grupos sobrepostos testados em demonstração. Conferir seleção do ciclo, justificativa, unicidade e supressão na emissão final. |
| DEC-12 | Biblioteca e curadoria humana | Parcial | Oferta, autorização e curadoria no código. Confirmar habilitação de curador e remoção de identificadores indiretos. Apoio de IA sem operação comprovada. |
| DEC-13 | Compartilhar experiências por escolha | Exercitado em parte | Há conteúdo de experiência, autorização, retirada e recusa local antes do envio. Conferir em rede a recusa e a nova autorização após edição material. |
| DEC-14 | Perguntas próprias e oficiais do pulso | Arquitetura | Há desenho de dados. Quando ativado, validar versão, aprovação, autoria e isolamento do questionário principal. |
| DEC-15 | Relatórios comparativos personalizáveis | Lacuna | A comparação em tela não oferece os dois modelos comparativos editáveis com histórico, Word, PDF e PowerPoint. Os arquivos comuns do ciclo têm outro propósito. |
| DEC-16 | Jornada parcialmente personalizável | Exercitado em parte | Roteiro, responsáveis, adaptação, rascunho e evidência existem. Completar retorno contextual, três opções de saída e controle de atribuições. |
| DEC-17 | Atualização de conteúdo e versões | Exercitado em parte | A suíte individual cobre edições e adoção. Repetir aviso, permanência na edição anterior e migração de ciclo em uso sem alterar documentos anteriores. |
| DEC-18 | Eficácia fundamentada | Exercitado em parte | Meta, base, prazo, participação, evidências e conclusão aparecem no código. Conferir uma mesma medida em três ciclos e a independência de quem avalia. |
| DEC-19 | Administração de módulos e publicação | Parcial | Configuração, versão, prévia e restauração existem. O menu individual só aplica parte das configurações. Validar dependências e publicação experimental por cliente. |
| DEC-20 | Importação inteligente de instrumentos | Demonstração e lacuna | Existe governança e há sugestão assistida na demonstração. A edição declarativa não alimenta o ciclo nativo. Faltam extração operacional e homologação integral. |

## Cenários de teste da Rev5.1

| ID | Caso | Situação | Evidência e próximo teste |
|---|---|---|---|
| T01 | Isolamento, inclusive suporte | Exercitado em parte | Testes individuais de carteira, atribuições, transferência e arquivos. Repetir a mesma matriz de perfis em duas parceiras e confirmar revogação em sessão aberta. |
| T02 | Setores e histórico | Parcial | Estrutura e histórico na implementação. Repetir sem setor, setor único e múltiplos, renomear e desativar, comparar bytes de arquivo antigo. |
| T03 | Teste isolado e oficial | Parcial | Firefox confirmou invalidação do link de teste na abertura oficial. Faltam no acesso individual apuração e documentos identificados de teste, limpeza e repetição integral. |
| T04 | Agenda, prazo, concorrência e reenvio | Exercitado em parte | Suíte individual, envio com repetição e formulário aberto no fechamento. Repetir disputa entre envio e encerramento em carga e conferir contadores. |
| T05 | Dispositivo compartilhado | Exercitado em parte | Firefox concluiu e retomou para outra pessoa. A longa espera de expiração e a conferência em aparelho real ficaram pendentes. |
| T06 | Cálculo, matrizes e compostos | Exercitado em parte | Testes Go de cortes, inversão, ausência, duas matrizes, P zero e compostos. O gabarito de 21 casos é complementar. Requer validação independente do método vigente. |
| T07 | Base, complemento e divulgação | Exercitado em parte | Supressão secundária, base e origem em R1–R3. Faltam cruzamentos e sucessivas exportações confrontando relatórios, anexos e pasta. |
| T08 | Escuta e IA | Parcial | Há escuta reservada e revisão humana. Falta o agrupamento contextual real com os casos de negação, ironia e identificação da Rev5.1. |
| T09 | Recomendação, divergência e aprovação | Parcial | Recomendações, decisões e execução existem. Faltam vínculo a vários perigos e percurso completo de parecer, discordância e aceite pela empresa. |
| T10 | Documentos vinculados à apuração | Bloqueio na instalação | Arquivos gerados no ensaio preparado. Faltam habilitação do assinante na instalação e comparação editorial e numérica integral com a base congelada. |
| T11 | Devolutiva e aprovação | Falha reproduzida | G1 retém prévia e texto entre ciclos. Há arquivos e seleção de medidas. Conferir alternativas de seção, exclusões com aviso, gráficos e apresentação final. |
| T12 | Pasta externa | Exercitado em parte | Código, leitura, voltar e vencimento de convite no Firefox. Repetir expiração, revogação em leitura e retirada de versão com dois visitantes independentes. |
| T13 | Ciclo de vida comercial | Parcial | Capacidade, módulos, atraso e encerramento cobertos em partes. Testar troca de plano, fim de vigência sem registro adicional e bloqueio após a janela. |
| T14 | Pulso | Escopo reduzido | Vigora DEC-03. A interface visual da proposta é o referencial V8. A pesquisa operacional e a recorrência são posteriores. |
| T15 | Recuperação, incidente e dependências | Pendente de ensaio | Há testes de revogação e recuperação histórica. Falta simulação conjunta de restauração de cópia completa, falha de serviço e continuidade da auditoria. |
| T16 | Acessibilidade e mobilidade | Exercitado em parte | Teclado e larguras limitadas no Firefox. Pendentes leitor de tela, contraste, ampliação, baixa conectividade, documentos acessíveis e iPhone real. |
| T17 | Integridade e venda desligada | Parcial | Controle contratual e originais separados. Repetir consulta de versões após mudança de plano e capacidade. Venda automática continua fora do fluxo operacional. |
| T18 | Posição repetida | Regra posterior aplicada | Sempre primeira, intermediária, última e 39/40 testadas. 40/40 entra em adesão e sai da pontuação. Confirmar amostras próximas a 79%, 80% e 90% no formulário final. |
| T19 | Autoridade sobre severidade | Bloqueio operacional | Publicação nativa precisa de autor e revisor distintos. Falta habilitação inicial e edição com simulação específica de severidade. |
| T20 | Consistência de P, S e nível | Exercitado em parte | Testes Go e revisão da matriz preservam automático e avaliação complementar. Reconciliar painel, registro, plano e arquivos da mesma revisão. |
| T21 | Carteira com e sem marca própria | Parcial | Aplicar a regra mais recente. Identificação permitida no escopo autorizado sem marca própria. Com marca própria preservar identidade nos totais, busca, arquivos e custos. |
| T22 | Contrato de parceira e serviços | Parcial | Catálogo, proposta e capacidade existem. Faltam percurso único de contratação integrada, detalhamento de preços e autorização temporária por cliente. |
| T23 | Limiares e abertura concorrente | Exercitado em demonstração | Casos de capacidade passaram com dados fictícios. Repetir 79/80/90/100%, excedente e simultaneidade com contas individuais e conferir um alerta por limite. |
| T24 | Compra online | Futuro condicionado | Não cobrar aquisição online na V8. Quando autorizada, homologar pagamento, reconciliação, estorno e renovação fora da produção. |
| T25 | Consumo e conciliação de IA | Demonstração | A operação com dois modelos, custo real, falha e reconciliação por contrato não foi demonstrada no acesso individual. |
| T26 | Portabilidade e retorno | Exercitado em parte | Firefox verificou ZIP, ata e prévia de ciclo existente. Completar dois ciclos com versão assinada e reimportação em instalação limpa e posterior. |
| T27 | Encerramento e transferência | Exercitado em parte | Suíte individual exercita contratos e transferência. Validar 15 dias de consulta/exportação e expiração da carteira anterior. Não autorizar descarte automático por prazo proposto. |
| T28 | Tutoriais e marca | Falha por inspeção | A gestão recebe clientes diretas para um seletor de parceiras. Corrigir a fonte e repetir substituição, perfil, fallback e restrição contratual. |
| T29 | Afirmações com evidência | Parcial | Rascunho e revisão disponíveis. Conferir baixa adesão e setor com zero respostas, incluindo a base documental de qualquer afirmação de observação ou escuta. |
| T30 | Simulação financeira | Parcial | Preços e propostas disponíveis. Simulação de custo de IA da demonstração e visão financeira reduzida não comprovam margem e conciliação operacionais. |
| T31 | Busca, filtros e paginação | Exercitado em parte | Diretório, seleção de ciclos e filtros de inventário exercitados. Repetir em cada lista com acentos, CNPJ, código, Limpar, lista vazia, teclado e toque. |
| T32 | Proteção de busca e contagens | Parcial | Aplicar a distinção de T21. Repetir os sete perfis com alteração de atribuição e acesso expirado, inclusive sugestões e contagens. |

## Casos adicionais do plano de execução

| ID | Caso | Situação | Evidência e limite |
|---|---|---|---|
| R1 | 0, 4 e 5 válidas mais uma excluída | Motor exercitado, Painel falhou em outro cenário | Nos três casos o aviso foi calculado. Abaixo de cinco não houve detalhe nem encaminhamento. Com cinco, os quatro tipos foram encaminhados sem mudança de indicadores. O ensaio do Painel usou dez válidas. |
| R2 | Setor protegido, complemento pequeno ou setor divulgável | Motor exercitado | Cada tipo isolado em pares de setores 4/6, 6/4 e 5/5. Os dois primeiros encaminham em Empresa toda e o terceiro no setor. Sem setores em R1. |
| R3 | Origem múltipla 5/3 e 5/5 | Motor exercitado | Nos quatro tipos, a primeira distribuição ocultou tudo e a segunda permitiu as duas origens. Nas saídas verificadas a proteção funcionou. No PPTX o aviso foi dividido entre slides. Falta conferir as mesmas amostras na tela e no convite externo. |
| R4 | Estado, evidência e repetição | Exercitado em parte | Sem relato, nenhum aviso. Resultado idêntico ao recalcular. Suíte individual exigiu comprovação. Falta recuperar uma falha durante o fechamento e conferir original e pendência. |
| M1 | Método e privacidade | Exercitado em parte | Ver T06, T07, T18 e T20. Homologar gabarito próprio da versão e conferir exposições sem escore na apresentação. |
| C1 | Teste até devolutiva | Parcial | Firefox confirmou duas sessões, teste, oficial e matriz. Revisão, publicação e devolutiva testadas por API. Falta a jornada completa com perfis separados, incluindo RH. |
| J1 | Dez execuções, sete setores e atribuições | Exercitado em parte | Firefox usou o cenário preparado, rascunho e anexos. Repetir Carlos e Joana em cada modo, retirada da atribuição sem sair e comparação com o extrato. |
| D1 | PGR e dispensa registrada | Exercitado em parte | Há teste com PGR, XML e acesso externo. Conferir visualmente Word multipágina, dispensa fundamentada, validade, recuperação e download seletivo. |
| A1 | Carteiras, auditoria e marca | Exercitado em parte | Casos históricos no conjunto de demonstração. Repetir os sete perfis com login individual, conferir totais, antes/depois, PDF e CSV após retirar consultor. |
| G1 | Continuidade entre ciclos | Falha reproduzida | Em 0/0, 1/1 e 1/2 a devolutiva conservou texto e prévia. Nas duas revisões iguais o relatório tentou salvar o texto de A em B. Repetir com três ciclos, contribuição recusada e publicação incompleta. |
| U1 | Uso na interface real | Parcial | Firefox local, teclado e duas larguras de conteúdo. Faltam combinação por perfil e aparelho, iPhone físico, ambiente privado e validação dos textos pela responsável. |
