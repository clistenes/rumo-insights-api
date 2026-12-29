# Rumo Insights · revisão para o teste de Rosalina

> O texto abaixo registra a versão anterior às correções. Consulte o [reteste e as condições atuais de aceite](reteste.md).

**29/12/2026 · Recomendo adiar o aceite integral.** A versão analisada permite ensaiar parte da operação com ambiente preparado e dados fictícios. Com o login configurado, a empresa nova consegue entrar, mas fica bloqueada ao preparar o primeiro ciclo. Há também uma falha de redação entre ciclos e um aviso coletivo que não aparece no Painel. Essas três ocorrências merecem correção antes do ensaio autônomo.

[Planilha filtrável para reteste](revisao-rosalina.xlsx) · [Testes e capturas](execucao.md) · [Comparação das telas](telas.md) · [Troca de ciclos](g1.md)

## O que já funcionou no ensaio preparado

No Firefox foi possível registrar uma atividade, retomar um rascunho, vincular uma ata a duas atividades, abrir e fechar a coleta, consultar a matriz liberada e acessar um documento por código de e-mail local. A verificação das origens nos dez arquivos por cenário confirmou a ocultação com contagens de 5 e 3 e a exibição autorizada com 5 e 5. [Ver capturas e limites dos testes](execucao.md).

## O que Rosalina encontrará

1. **Como administradora da cliente**, ela acessa a empresa e abre **Preparar novo ciclo**. O sistema informa “A preparação aguarda a publicação de uma edição do COPSOQ II-Br pela equipe metodológica”. O primeiro administrador Rumo também entra, mas nenhum dos dois perfis pode publicar. [Texto observado no Firefox](evidencias/preparar-ciclo.txt).
2. **Com o cenário preparado**, aparecem Jornada, coleta, Plano, documentos e resultados conforme as permissões. O teste habitual cria uma edição, contrato, setores, ciclo e um usuário com administração da cliente **e** revisão técnica. Esse acúmulo de permissões não representa a conta inicial da empresa.
3. **Como administradora da Rumo**, ela terá acesso à operação comercial, à carteira e à auditoria. Há lacunas na habilitação da equipe, na concessão de acesso temporário pela cliente, na gestão das parceiras e na navegação entre empresas. Este percurso requer um ensaio separado.

## Ordem recomendada de correção e aceite

A ordem é uma recomendação desta revisão. Os códigos originais permanecem nos anexos. **Antes do teste** indica impedimento ou resultado que pode induzir a erro. **Antes do aceite** indica diferença funcional a resolver ou validar. **Antes do uso real** exige evidência adicional do ambiente e dos responsáveis.

| Referência | Prioridade | Constatação | Critério para encerrar |
|---|---|---|---|
| RI-01, RI-10, T19 | Antes do teste | Cadastro inicial e convites não habilitam autor e revisor do método, revisor de ciclo e assinante. O primeiro ciclo fica bloqueado. | Partir de uma base nova. Habilitar pessoas distintas, registrar revisão e direitos, publicar edição, configurar contrato e abrir ciclo. Habilitar e revogar credencial. Preservar a separação das funções. |
| G1, T10, T11 | Antes do teste | O editor conservou texto e prévia de A em B. Com a mesma revisão, o clique de salvar o relatório enviaria a redação errada. | Alternar A, B e C, com e sem rascunho, revisões iguais e diferentes. Tratar edição pendente e conferir campos, seleção de medidas, prévia, pedido enviado e documento final. |
| P1-2, R1–R4 | Antes do teste | Dez válidas em dois setores. O aviso geral estava em Resultados e faltou no Painel. O motor gerou os encaminhamentos. | Exibir o aviso no Painel e no Inventário respeitando a base. Com 0–4 válidas e relato, só aviso e nenhuma ação. Com 5 ou mais, conferir setor, complemento, evidência e documento. |
| N-1, D-4, D-9 | Antes do teste | RH apenas de acompanhamento consulta adesão, mas o papel isolado não alcança os agregados após liberação. | Oferecer o acesso na abertura e testar a mesma conta antes e depois de cada liberação, sem transformá-la em administradora. |
| RI-09, D-29 | Antes do teste | A abertura do questionário e o termo prometem anonimato absoluto, em desacordo com o texto de referência. | Revisar com a responsável os textos de participação e o que se informa sobre finalidade coletiva, limites de confidencialidade e canal externo. |
| RI-03, C1 | Antes do aceite | Convite e QR aparecem na emissão. Após atualizar, o link some e resta substituir o convite. O teste isolado não oferece o ciclo documental completo. | Explicitar como guardar ou voltar a distribuir o convite vigente com segurança, sem invalidar links por engano. Demonstrar reinício isolado, documentos de teste e abertura oficial zerada. |
| D-3, D-7–25, D-49–57 | Antes do aceite | Contexto global incompleto, orientação por tela irregular, atalhos, menu de resultados, localização de riscos e legendas divergentes. | Percorrer os 22 destinos com RH, conferir empresa, pessoa, ciclo e perfil, achar a matriz e voltar ao mesmo perigo sem instrução externa. |
| P1-4, P2-10, J1, T09 | Antes do aceite | Saída de edição binária, poucos atalhos de retorno, execuções sem Suspensa e Cancelada, parecer e aprovação do Plano incompletos. | Repetir 10 execuções em 7 setores, modos de Carlos e Joana, reprogramação, discordância e medida ligada a vários perigos. Conferir extrato e histórico. |
| D-35–40, D1, DEC-15 | Antes do aceite | Resumos e relatórios diferentes dos modelos. Há códigos D20–D23 em documentos da cliente e linhas de pendência indistinguíveis. O aviso de confidencialidade se divide entre slides. Comparativos editáveis e consulta conjunta de evidências incompletos. | Conferir modelos com os mesmos dados, textos em português, prioridades, responsável e prazo, histórico de versão, gráficos, impressão e apresentação. |
| RI-01, RI-11, T21–22 | Antes do aceite | Faltam gestão completa de permissões após aceite, tela de Autorizações à Rumo e habilitação operacional da parceira. | Conceder e retirar acesso por escopo e prazo. Conferir recusa, expiração, auditoria e efeito em sessão já aberta. Repetir com e sem marca própria. |
| RI-12, RI-16, A1 | Antes do aceite | Carteira, contratos, financeiro e suporte têm cobertura parcial. O seletor de parceira em tutoriais recebe clientes diretas. | Demonstrar os sete cenários de totais, seleção de parceira, contrato com serviços, navegação por empresa e restrições de conteúdo. |
| RI-05, RI-14, DEC-19–20 | Antes do aceite | IA de escuta, custos, importação de instrumento e publicação modular não estão integralmente operacionais no acesso individual. | Separar o que será demonstrado do que terá operação real. Conferir revisão humana, edição congelada e publicação sem alterar ciclos anteriores. |
| RI-17, T15–16, U1 | Antes do uso real | Ensaio local com serviços de teste. Não há comprovação nesta revisão de ambiente privado, restauração integral, identidade real, aparelho físico ou aceite técnico do método. | Registrar ensaios do ambiente alvo, revogação entre aparelhos, entregas, recuperação, acessibilidade e aprovações por perfil e versão. |

## Anexos de rastreabilidade

| Pergunta de revisão | Onde conferir |
|---|---|
| Quais testes foram executados e quais falhas foram reproduzidas? | [Execução local, documentos e capturas](execucao.md) e [teste da troca de ciclos](g1.md) |
| Onde estão as 22 telas de RH e os 12 critérios complementares de primeiro acesso? | [34 linhas de primeiro acesso](telas.md) |
| O que ocorreu com as decisões de produto e os testes vigentes? | [DEC-01 a DEC-20, T01 a T32 e os 11 casos adicionais](aceite.md) |
| Quais textos e comportamentos ainda divergem? | [62 linhas D da planilha de mudanças](decisoes.md) |
| O que aconteceu com os achados da auditoria anterior? | [30 achados e 14 revisões de texto](historico.md) |
| Quais arquivos e regras explicam as diferenças? | [Administração e carteira](gestao.md), [ciclo e método](metodo.md), [Jornada, Plano e documentos](jornada.md) |

## Como preparar o reteste

1. **Repetir em instalação nova** com o mesmo fluxo oferecido ao cliente. Confirmar a publicação por duas pessoas, capacidade e revisão do ciclo, sem registros técnicos previamente inseridos. Manter uma conta apenas de empresa para Rosalina.
2. **Separar os papéis** de RH de acompanhamento, SST, gestor atribuído, revisor, assinante, consultora, suporte, cliente com marca própria e visitante. Conferir o que cada um realmente vê. Não usar uma conta com todos os papéis para validar permissões.
3. **Montar dados fictícios controlados**. Usar três ciclos, dois percursos documentais, dez execuções em sete setores, bases 0/4/5, origens 5/3 e 5/5 e uma medida ligada à reavaliação. Repetir troca de ciclo com edição pendente.
4. **Executar o roteiro sem orientação do desenvolvedor**. Entrar, preparar, responder, encerrar, conferir aviso, liberar, localizar matriz, assumir medida, comprovar, gerar documentos, compartilhar e revogar. Registrar evidência, versão e resultado de cada reteste na planilha.
5. **Encerrar por escopo aprovado**. Registrar o que fica em demonstração e o que pertence à V1 comercial. Pulso operacional, LMS e venda online têm tratamento próprio. P2-9 e P3-12 continuam sugestões sem aprovação no pacote. A proposta de prazo de guarda não autoriza descarte automático.

A revisão cobre as versões listadas em [execução](execucao.md). Não houve alteração do produto, de permissões permanentes ou da produção. A avaliação técnica não substitui a homologação de Rosalina ou a revisão independente de método e privacidade.
