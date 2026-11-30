# Rumo Insights V8.1.12 — pendências para o desenvolvedor

Atualizado em 30/11/2026. A V8.1.12 inclui a revisão dos textos de uso. O último link privado conhecido é da V8.1.11. A validação local da V8.1.12 conferiu a orientação inicial de 22 telas do perfil RH no Chromium. A planilha detalha a validação funcional local da V8.1.11.

## 1. Completar o protótipo e os cenários de aceite

| Referência | Pendência | Critério de aceite |
|---|---|---|
| P2-5 | Montar o cenário fictício de **10 execuções em 7 setores** e completar os cenários de empresa com PGR e de empresa dispensada. | Conferir contagens e vínculos em Painel, Plano e extrato. Percorrer o fluxo documental aplicável em cada empresa. O caso Carlos e Joana já foi testado localmente na V8.1.11 e entra no reteste de regressão. |
| Pacote único | Conferir o bloco **Atualizações desde seu último acesso** e a continuidade da Jornada. | Mostrar data e autoria nas atualizações. Ao usar um atalho da Jornada, voltar à mesma atividade e ao mesmo ciclo. Verificar preferências de avisos e link direto à atividade. |
| Pacote único | Verificar a consistência das orientações, legendas e identificação de empresa, ciclo e marca. | Revisar os estados de leitura e edição em cada perfil, os relatórios e a apresentação com a marca da parceira. |
| Documentos compartilhados | Conferir a prévia móvel do Plano por execução. | No celular, localizar medida, setor, responsável, prazo e situação na prévia dos documentos selecionados. |
| Questionário e devolutiva | Confirmar o comportamento esperado do ciclo criado por **Criar teste** e a disponibilidade de slides. | O ciclo isolado recebe respostas e atualmente não oferece encerramento. A devolutiva funcionou pelo ciclo regular, com PDF e Word. A exportação em slides está indisponível. |

## 2. Retestes no endereço publicado e em aparelho físico

| Fluxo | O que confirmar |
|---|---|
| Versão publicada | Publicar a V8.1.12 no ambiente de teste e confirmar a versão após autenticar. Usar dados fictícios. |
| Carteira e consultor parceiro | Conferir os totais por perfil, as empresas atribuídas, a retirada de acesso e os modos de leitura e edição técnica. Os testes anteriores foram locais. |
| Jornada, Plano e permissões | Retestar navegação, gravação e recuperação de rascunho, histórico, designação, autoria e os casos de edição de execução. |
| Questionário até devolutiva | Abrir pelo convite, enviar respostas, encerrar o ciclo regular e abrir os arquivos exportados. |
| Anexo Psicossocial | Baixar Word e Excel pelo Inventário. No Word, conferir uma tabela editável por setor, orientação horizontal e cabeçalhos repetidos em páginas seguintes. |
| Demais exportações e pasta externa | Abrir os arquivos gerados. Validar seleção, prévia, acesso restrito, vencimento e revogação no ambiente aplicável. |
| Safari no iPhone físico | Testar os submenus da Jornada e a legibilidade e o toque em Plano, Inventário, Evidências, Usuários e documentos externos. |

## 3. Integração de produção

- Autenticação, permissões efetivas e isolamento entre empresas e carteiras no servidor, incluindo revogação em sessões já abertas.
- Coleta e sincronização entre aparelhos, tratamento de edição simultânea e trilha de auditoria protegida.
- Armazenamento privado, exportação e recuperação dos anexos originais. Acesso externo com validade e revogação efetivas.
- Envio real de convites e avisos. Rascunho por IA para escuta qualitativa com revisão humana.

## Pontos aguardando decisão

As sugestões P2-9 e P3-12 tratam de fonte única para as datas de coleta no relatório técnico e da posição do aviso de confirmação no celular. A planilha segue como referência para a classificação desses itens.
