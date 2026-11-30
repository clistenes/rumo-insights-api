# Rumo Insights V8.1.4 — revisão final dupla

27 de novembro de 2026 · Escopo: protótipo demonstrativo com dados fictícios.

## Decisão

As duas passagens foram realizadas: código/dados/integridade e navegador/layout/fluxos. A revisão encontrou falhas novas nas retentativas de criação de medida e contato; elas foram corrigidas e os percursos foram reexecutados. A V8.1.4 é a candidata revisada desta rodada. Não houve publicação.

A conclusão de revisão não significa homologação de produção nem teste exaustivo de todas as combinações possíveis. Os limites e os recursos parciais continuam registrados abaixo.

## 1. O que mudou após a V8.1.3

### Confirmação dos formulários

Na V8.1.3, uma falha de salvamento podia deixar em memória uma medida ou contato ainda não confirmado. Uma nova tentativa podia duplicar a medida ou bloquear o contato por e-mail já cadastrado.

Na V8.1.4, os formulários síncronos acumulam as alterações e fazem uma única gravação da base ao final do envio. Em caso de falha, os objetos de estado retornam à condição anterior, os campos preenchidos e o formulário são restaurados e não é mantida mensagem de sucesso. A retentativa grava uma única medida ou um único contato. A submissão nativa do formulário também usa esse fluxo.

Esse mecanismo é local e foi aplicado à submissão dos formulários da demonstração. Não é uma transação de banco, não resolve concorrência entre dispositivos e não garante atomicidade de todo botão ou campo que grava fora de formulário.

### Layout e coerência da interface

- Tabelas que excedem o contêiner recebem indicação de rolagem e podem ser focalizadas para usar as setas do teclado.
- O teste específico confirmou rolagem por teclado no celular simulado.
- Retiradas afirmações de que os anexos já são criptografados ou de que os registros locais de auditoria são imutáveis.
- A tela de autorização passou a explicar corretamente que o acesso técnico depende da modalidade e das autorizações, e que os controles desta demonstração são de interface.
- Layout editorial dos quatro relatórios ilustrativos preservado; não houve mudança de instrumento, escores, matriz ou severidades.

## 2. Passagem de código e dados

| Verificação | Resultado |
|---|---|
| ZIP recebido versus HTML extraído | SHA-256 da V8.1.3 conferido antes de modificar a cópia |
| Vinte e um cenários anteriores de lógica | Passaram novamente na V8.1.4 |
| Quatro regressões de recuperação/confidencialidade | Passaram novamente: base corrompida, formato incompatível, falha de migração e origem pequena protegida |
| Criação de medida após falha | Retentativa sem duplicação; nenhum registro parcial mantido em memória |
| Criação de contato após falha | Retentativa conclui e persiste uma única pessoa sem conta |
| Múltiplos pedidos de save no formulário | Uma única gravação da base no caso de referência |
| Submissão nativa | Uma medida criada, sem dupla execução |
| Biblioteca original | 104 medidas preservadas |
| Quatro modelos HTML/PDF originais | Preservados byte a byte |
| Exportações | Geradores acionados novamente; downloads pelos botões incluídos na passagem de navegador |

Os testes de recuperação e confidencialidade são específicos; não substituem revisão metodológica, de segurança ou de proteção de dados independente.

## 3. Passagem de navegador e layout

### Cobertura

- **381 combinações de tela/perfil/largura**, com os sete usuários empresariais de demonstração e larguras 1440, 768 e 390 px.
- **68 controles representativos**, repetidos nas três larguras: **204 acionamentos**. Incluem ações de navegação interna, edição, prévia, solicitações, anexos simulados, configuração e download.
- **22 cenários funcionais**, descritos abaixo.
- Inspeção visual de montagens das 22 áreas do perfil RH nas três larguras e de modais capturados nos percursos. As montagens mostram trechos das páginas; não se afirma leitura visual individual de todo o conteúdo de todas as páginas longas.

Na execução final não houve erro de JavaScript, página vazia ou transbordamento total da página nos 381 percursos de menu. Nos 204 acionamentos, o verificador também não encontrou sobreposição dos campos visíveis dentro dos modais testados.

### O que significam os 204 acionamentos

Foram escolhidos representantes dos tipos de controles visíveis e habilitados do perfil RH, evitando repetir cada botão idêntico de cada linha de dados. O teste abre os detalhes que contêm o controle, aciona-o e verifica erro, abertura/efeito imediato, largura da página e sobreposição de campos. Abrir um formulário não equivale a preencher, salvar e testar todos os seus estados. Os envios completos estão cobertos pelos 22 cenários funcionais.

### Os 22 cenários funcionais

1. Login inválido e envio por Enter.
2. Turma encerrada reconhecida em seis módulos e após recarga, com 184 respostas.
3. Contato sem conta, seleção para notificações e persistência.
4. Registro de eficácia com validação de campos e vínculo à medida.
5. Downloads por botões: plano PDF/Word e devolutiva PDF.
6. Prévias individuais em Documentos NR-1.
7. Duas abas com a mesma base inicial, preservação de respostas, recarga e bloqueio após encerramento.
8. Questionário completo em viewport móvel, abertas opcionais, limpeza e liberação do aparelho.
9. Falha ao salvar eficácia, formulário mantido e retentativa.
10. Base corrompida preservada, abertura normal bloqueada e recuperação baixada.
11. Novo ciclo: preparação, abertura, suspensão, retomada, encerramento e alternância.
12. Módulos: rascunho, prévia, aplicação, restauração e núcleo protegido.
13. Pasta externa: código errado/correto, documento selecionado, leitura e revogação.
14. Medida: cancelamento, inclusão, edição e recarga.
15. Comparativo compatível e bloqueio por versão metodológica divergente.
16. Contribuição: recusa, autorização não pré-marcada e retirada.
17. Gestor sem resultados/inventário; edição/leitura de eficácia conforme permissão.
18. Criação de medida com falha e retentativa sem duplicar.
19. Criação de contato com falha e retentativa concluída.
20. Formulário com múltiplos pedidos de salvamento confirma em uma única gravação.
21. Submissão nativa cria apenas uma medida.
22. Tabela móvel informa a rolagem e responde às setas do teclado.

O caso de duas abas usa despachos de gravação em ordem após ambas carregarem a mesma base. Não é teste de carga nem prova de simultaneidade entre dispositivos. Os testes usaram Chromium em HTTP local, com requisições externas HTTPS bloqueadas. QR por CDN e reprodução de vídeos não foram homologados.

## 4. Avaliação do layout

O layout mantém a prioridade de riscos e alertas na entrada, menu agrupado e recolhível, contexto de empresa/ciclo e formulários de demonstração. Não foi observado transbordamento do documento nas larguras testadas. Modais amostrados foram inspecionados e seus campos passaram no detector de sobreposição.

As tabelas de inventário, documentos, permissões e outras listagens extensas ainda exigem rolagem horizontal em telas pequenas. Isso está agora indicado, mas permanece uma limitação de usabilidade frente a uma futura apresentação móvel específica. A revisão não equivale a certificação WCAG, verificação de todos os contrastes, leitor de tela, Safari/Firefox ou teste em aparelhos físicos.

## 5. Pendências que esta revisão não elimina

- Backend autenticado, isolamento multiempresa, autorização de servidor, arquivos protegidos e auditoria íntegra.
- Concorrência administrativa, gravações fora de formulários, falhas abruptas em qualquer etapa, restauração e múltiplos dispositivos.
- Validação metodológica independente, direitos de uso e proteção contra inferência em filtros/grupos/abertas/exports.
- Funcionalidades parciais da Rev5.1: grupos sobrepostos, conteúdo e contratos, revisão documental completa, vídeos válidos, interpretação automatizada homologada, importação real de instrumentos, relatórios comparativos completos e PPTX.
- E-mail/IA reais, assinatura/imutabilidade, anexos reais e integrações de produção.
- Cobertura de todas as variantes de perfil, dado, formulário e estado; testes adicionais de acessibilidade, desempenho e navegadores.

A matriz das 20 decisões e o detalhamento do que é parcial continuam documentados na [revisão V8.1.3](https://chatgpt.com/library?file_id=libfile_8f7a4e00fd648191a1134ab44b539678&account_id=personal). Nenhuma dessas pendências é considerada resolvida apenas porque o menu, o controle ou a tela passou no ensaio.

## 6. Entrega e uso

O ZIP da candidata contém apenas o site demonstrativo, o LEIA-ME e os relatórios ilustrativos. O ZIP de evidências reúne scripts, resultados e manifesto de integridade; as capturas internas de navegador não foram incluídas.

Usar a V8.1.4 como referência demonstrativa revisada e base de trabalho técnico. Não inserir dados reais nem apresentá-la como plataforma comercial homologada. As versões anteriores permanecem preservadas.

## 7. Ajuste aprovado para a próxima revisão da Jornada

Na V8.1.4, o destaque indica a etapa em exibição. Ao recarregar o protótipo ou trocar de ciclo, a Jornada volta à etapa 1, mesmo quando já há atividades registradas nas etapas seguintes.

Adicionar ao topo da Jornada o bloco **Próxima atividade pendente**, com o nome da etapa, o nome da atividade e o botão **Continuar jornada**. O botão abre a atividade indicada no ciclo em foco. Preservar a livre navegação pelas oito etapas e os contadores existentes.

**Aceite:** testar um ciclo novo, um ciclo com atividades concluídas em várias etapas, um ciclo sem pendências e a troca entre ciclos com avanços diferentes. Após recarregar, o bloco deve refletir os registros do ciclo selecionado. Quando houver uma pendência, o botão deve levar diretamente à atividade indicada. Quando todas as atividades aplicáveis estiverem concluídas, mostrar essa situação sem oferecer um destino pendente inexistente. Conferir a leitura do bloco no computador e no celular.

Ajuste registrado, com implementação e teste pendentes.
