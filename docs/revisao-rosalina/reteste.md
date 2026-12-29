# Rumo Insights · reteste das correções de 29/12/2026

A [revisão original](README.md) e sua [planilha](revisao-rosalina.xlsx) registram a linha de base. Esta página registra o que mudou depois da revisão. Os testes usam dados fictícios e um emissor de identidade de teste. A homologação funcional com Rosalina e a aprovação metodológica continuam separadas.

## Preparação de uma instalação nova

1. Aplique as migrações até a 0073 e atualize a API e a interface. O [passo a passo do primeiro ciclo](../../README.md#preparar-o-primeiro-ciclo-e-habilitar-a-equipe) explica as concessões e a ordem das ações em DEV e produção.
2. Use identidades distintas para autoria e revisão. O pacote inclui o texto de participação e as regras do método. Uma mudança nesses arquivos exige revisão e publicação da edição correspondente. Verifique rascunhos e agendamentos pendentes antes da atualização. A empresa não pode usar um pacote diferente para abrir uma preparação antiga.
3. Deixe a conta da Rosalina só com administração da empresa para o ensaio de cliente. Separe os acessos de revisão, assinatura e acompanhamento de RH. Garanta vigência, capacidade, estrutura e população antes de abrir a coleta.
4. Use o teste descartável com respostas fictícias. A abertura oficial invalida o convite anterior e apaga respostas e apuração de teste. Uma coleta oficial consome a capacidade contratada.

## Cobertura por pendência

| Referência | Mudança disponível | Conferência e limite |
|---|---|---|
| RI-01, RI-10, T19 | O assistente do banco cria a parceira e concede, lista ou retira papéis e credenciais. A empresa gerencia os perfis elegíveis após o aceite. | Testes de provisionamento nos dois modos em bases descartáveis. Na API, usuários distintos fazem a publicação e a sessão perde acesso após revogação. A revisão profissional e a configuração do emissor real dependem dos responsáveis. |
| G1, T10, T11 | Relatório e devolutiva separam o estado por ciclo e consultam o usuário antes de descartar redação pendente. A seleção não muda quando o servidor atualiza a ordem da lista. | [Três combinações de revisões](evidencias/g1/apos-correcoes.json) com pedidos interceptados em Chromium. A suíte OIDC compara também o original assinado e o download da pasta. |
| P1-2, R1–R4 | O painel mostra o aviso coletivo da apuração oficial encerrada. Prioridades e matriz dependem da liberação. A consulta leva ao perigo e mostra a classificação revisada. | Painel, liberação e inventário em Firefox. Conferência de origens em dez arquivos de cada cenário abaixo. |
| N-1, D-4, D-9 | O convite de RH pode ser restrito ao ciclo. A adesão e as publicações do RH usam permissões distintas da administração. | Conferência pela API antes e depois das liberações. O Firefox verifica a oferta do convite na abertura. |
| RI-09, D-29 | O texto de participação explica finalidade coletiva, confidencialidade e limites da proteção. | Conferir a redação com Rosalina e publicar o novo pacote. Os originais das coletas já abertas permanecem congelados. |
| RI-03, C1, T03 | Recuperação do último convite na mesma aba por até oito horas mediante revalidação no servidor. Encerramento do teste com apuração, matriz, plano simulado e relatórios em PDF e Word. | Firefox com dez respostas, recuperação do convite, download, reinício e abertura da coleta oficial. A suíte da API cobre base pequena, exclusão, invalidação e descarte. A recuperação termina na saída da conta e não é um histórico de links. |
| D-3, D-7–25, D-49–57 | Empresa ativa compartilhada entre as áreas de cliente, perfil e ciclo do painel, atalhos de adesão e de produtos, estados da coleta, legenda e localização de perigo. | As áreas de empresa respeitam a organização escolhida. Áreas próprias da Rumo e de consultoras mantêm o escopo específico. O percurso autônomo nos 22 destinos precisa de validação por perfil. |
| P1-4, P2-10, J1, T09 | Guardar rascunho, descartar ou continuar a edição. Atalhos de retorno, execução suspensa ou cancelada, justificativa de reprogramação, vínculo a vários perigos, parecer e decisão da empresa. | [Ensaio de interface](evidencias/j1/test.sh) e integração OIDC. Repetir o cenário ampliado de dez execuções em sete setores com os responsáveis reais do ensaio. |
| D-35–40, D1, DEC-15 | Resumo do programa por etapa com responsáveis e prazos. Relatórios com nomes de perigos, destaques e medidas detalhadas. Capa e sumário do técnico. Situação editorial comum, consulta de evidências da Jornada e do Plano e comparativos com redação e histórico. | Comparativos ficam na comparação enquanto as bases estiverem liberadas. A consulta conjunta respeita o módulo e as permissões da empresa. Conferir a identidade visual final e a impressão com o modelo da responsável. |
| RI-11, T21–22 | Solicitação de acesso técnico com motivo. A cliente direta escolhe o ciclo e pode aprovar, recusar ou revogar. Prazo de 1 a 30 dias e auditoria de leitura. | A suíte testa negativa, vencimento, revogação e isolamento de emissor. Consulta restrita ao solicitante e à área escolhida. A relação de arquivos não libera o conteúdo. Não há transferência automática para outras empresas ou carteiras. |
| RI-12, RI-16, A1 | Cadastro simples e completo, recuperação de rascunho, preferências para novos ciclos e seletor de parceiras para tutoriais. A ficha da parceira reúne contratos próprios, condições de marca e totais agregados da carteira e da equipe. | A suíte OIDC conferiu a seleção da parceira no tutorial, o sigilo das identidades e as negativas por perfil. CNPJ e CNAE têm validação de formato. O grau de risco é informado manualmente. Validar separadamente contratos integrados com serviços e faturamento, personalização integral da marca e os sete cenários de totais por perfil. |
| RI-05, RI-14, DEC-19–20 | O menu recebe a ordem e nomes publicados para áreas da cliente. O catálogo aceita classificação por regras locais de TXT e parágrafos do DOCX, com revisão de cada linha. A escuta oferece assistência local opcional, limite de operações e registro de uso. | O mecanismo local de escuta recebe categorias controladas. Foi testado com serviço simulado. Não comprova interpretação de ironia e negação em relatos reais. Propostas avulsas não substituem a edição nativa do ciclo. A classificação de texto não interpreta imagens ou fórmulas. |
| RI-17, T15–16, U1 | [Ensaio de restauração](../../../bd/testes-restauracao.md) em dois PostgreSQL descartáveis. | Restauração lógica desde 0067, migrações repetidas, dois documentos e seus hashes, permissões, sessão e auditoria. Não cobre recuperação de infraestrutura AWS, autenticação externa, entrega real de e-mail nem aparelho físico. |

## Resultados dos ensaios locais

- A suíte OIDC passou em PostgreSQL temporário, inclusive com aprovação independente do método, escuta simulada, permissões por perfil e revogação durante sessão.
- O Firefox percorreu a Jornada, ata compartilhada, apuração descartável, coleta oficial com dois perfis de navegador, retentativa de envio, alerta coletivo, acesso à matriz, consulta de documento por convite, preferências da empresa e portabilidade. A conferência responsiva usou áreas de conteúdo de 390 e 1.200 px.
- Passaram os 75 testes de regressão da instalação isolada com dados fictícios, 11 testes do provisionamento com Auth0 simulado e 6 testes do frontend em Node. A reprodução dos editores passou nas três combinações e os 12 testes de componentes da Jornada e do Plano passaram em Chromium.
- O banco DEV local recebeu as seis migrações. A segunda execução confirmou as mesmas 73 versões. A instalação de teste com OIDC é descartada. A instalação DEV persistente depende das credenciais próprias do emissor para o login.

## Conferência documental

Exemplos com dados fictícios do caso de origens protegidas. Veja o [resumo executivo](evidencias/reteste/executive-1.png), a [tabela de medidas](evidencias/reteste/executive-2.png), a [capa técnica](evidencias/reteste/technical-1.png) e o [sumário](evidencias/reteste/technical-2.png).

Cada cenário produziu Inventário em Word e Excel, Resumo executivo e Relatório técnico em PDF e Word e Devolutiva em PDF, Word, TXT e PowerPoint. O teste inspecionou o conteúdo textual de PDFs e os XML dos pacotes Office.

| Contagens por origem | Resultado nos dez arquivos |
|---|---|
| Cinco e três | As duas origens ficaram ocultas. Os dez arquivos trazem o aviso de proteção. |
| Cinco e cinco | Os dez exibem as duas origens autorizadas. |

A paginação da apresentação mantém juntos os parágrafos que cabem em um slide. Os percentuais destacados usam as dimensões divulgáveis da empresa, sem misturar exposição e escore. As medidas usam o responsável e o prazo registrados no rascunho, com indicação de dados a definir.

## Repetição dos testes

Execute da raiz da API com os repositórios `app/` e `bd/` ao lado. Os testes de navegador precisam do Firefox, do geckodriver e dos pré-requisitos descritos no [README](../../README.md). Os testes de componentes em Chromium usam respostas simuladas. A suíte OIDC e o Firefox exercitam a API com banco temporário.

```bash
python3 -B ../bd/tests/first_admin.py
python3 -B ../bd/tests/restauracao_isolada.py
python3 -B tests/oidc_isolado.py
python3 -B tests/navegador_individual.py
python3 -B tests/navegador_individual.py --cadastro
bash docs/revisao-rosalina/evidencias/g1/test.sh
bash docs/revisao-rosalina/evidencias/j1/test.sh
```
