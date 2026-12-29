# Conferência do layout V8.1.12

A referência é o [HTML entregue em dist](Rumo_Insights_V8_1_12_Desenvolvedor-6/dist/index.html). O primeiro perfil da empresa nesse arquivo apresenta 22 áreas. A comparação parte desse perfil. A versão anterior em `app/docs` fica fora desta conferência.

O protótipo mantém cadastros, conteúdos e permissões no navegador. Na aplicação, o menu acompanha os módulos e os controles concedidos ao perfil pela API. Quando há vários ciclos, um atalho pode pedir a escolha de um deles. Os módulos ligados a uma avaliação dependem do seu estado e das liberações. Por isso, o número de atalhos de um perfil em uma foto não equivale ao número de telas conferidas.

## Mapa de telas da empresa

| Área do protótipo | Onde conferir na aplicação | Diferença relevante |
| --- | --- | --- |
| Painel executivo | Administração da empresa, ciclo do painel | Mostra situação da coleta, próxima atividade e contagens do plano. O conteúdo dos alertas segue as liberações da API. |
| Jornada de gestão | Jornada do ciclo | Navegação por etapas e seletor de atividade. A edição depende das designações. |
| Ciclo e links | Ciclos e links, gerenciar coleta | Ações de acordo com a situação da coleta e links emitidos no servidor. |
| Resultados | Resultados, adesão, questionário e matriz | A barra mostra a parcela desfavorável. A API também fornece a classe e a base. |
| Escuta qualitativa | Resultados do questionário, escuta qualitativa | Aparece no contexto da avaliação liberada. O caderno e a revisão ficam com a equipe técnica. |
| Instrumento | Painel do ciclo, Instrumento | Mostra nome, versão, itens e escalas do instrumento reconhecido. A edição de originais fica na administração metodológica. |
| Inventário de riscos | Levantamento preliminar e matriz de risco | A preparação e a caracterização após a coleta ficam em momentos diferentes. |
| Plano de ação | Plano do ciclo ou planos da equipe | As medidas reúnem as execuções por setor. O conteúdo depende das atribuições da pessoa. |
| Monitoramento e eficácia | Monitoramento e eficácia ou Gestão contínua | A revisão de eficácia depende da permissão. |
| Evolução e comparativos | Comparativos | Os ciclos elegíveis determinam quais comparações estão disponíveis. |
| Pesquisas pulso | Pesquisa pulso na demonstração | Área prevista na referência. O aviso informa que a coleta ainda não está disponível. |
| Biblioteca colaborativa | Biblioteca colaborativa e materiais de apoio | A curadoria usa uma área própria. |
| Documentos NR-1 | Documentos do ciclo | Seleção, apresentação e acesso externo por versão. |
| Relatórios | Relatórios e devolutiva do ciclo | Ações por versão e perfil. As edições e assinaturas dependem da equipe habilitada. |
| Evidências e atas | Jornada, evidências e atas do ciclo, e execuções do plano | Os anexos aparecem junto das atividades e medidas de origem. |
| Empresa e campos | Empresa, estrutura e população, marca e preparação da coleta | Os campos de coleta acompanham a configuração do ciclo. |
| Usuários e permissões | Contatos, convites, acesso do RH, permissões da Jornada e do plano | Contatos, contas e atribuições têm controles separados. |
| Autorizações à Rumo | Sem equivalente integral | O protótipo reúne solicitações e autorizações temporárias por área. Transferência de carteira e acesso de equipe têm outros efeitos e não substituem essa tela. |
| Notificações | Notificações ou Meus avisos | Preferências e envios por conta e categoria. |
| Trilha de auditoria | Auditoria | A consulta e a exportação seguem a abrangência do perfil. |
| Metodologia | Painel do ciclo, Metodologia | Resumo do instrumento e matriz. A governança de versões e gabaritos tem acesso próprio. |
| Central de ajuda | Ajuda e materiais de apoio | Conteúdo publicado para a empresa. |

A entrada individual usa o provedor de identidade. A entrada de desenvolvimento permite escolher um perfil fictício. O formulário de senha de demonstração do HTML não faz parte da autenticação da aplicação. A coleta e os documentos compartilhados têm páginas públicas próprias, sem o menu administrativo. O visitante precisa de convite e código de verificação para consultar a seleção.

## Equipe Rumo e administração

O HTML inclui três perfis da equipe. O roteiro abre as carteiras e a primeira empresa de cada uma. Além do menu da empresa, há a visão de carteira, Notas da operação, Configurações do ciclo e Governança. Na aplicação, a carteira depende dos vínculos, a configuração fica na preparação do ciclo e a governança se divide entre o instrumento e a Jornada. Não há uma tela equivalente de notas internas da operação.

O perfil com administração comercial apresenta outros 13 destinos. A tabela registra onde comparar cada um. Os agrupamentos da aplicação dependem das atribuições e do modo de entrada.

| Destino na referência | Implementação e limites |
| --- | --- |
| Identidade FAROL | A administração define a exibição do método por contrato e tipo de marca. |
| Vídeos e tutoriais | O cadastro e a publicação ficam nos materiais de ajuda. |
| Conteúdos e versões | A edição, a revisão e a adoção ficam na administração da Jornada. |
| Curadoria de medidas | A biblioteca tem perfil de curadoria e controles próprios. |
| Importar instrumento | A administração metodológica trabalha com originais e rascunhos sujeitos a revisão. |
| Módulos e menus | A configuração publicada determina a visibilidade dos destinos. |
| Consultorias e parceiros | A carteira e a gestão de equipe da consultoria ficam separadas. |
| Contratos e licenças | Contratos, capacidade e acesso comercial usam controles por empresa. |
| Catálogo de produtos e serviços | O catálogo alimenta as propostas comerciais. |
| White Label | A gestão de marca própria fica na consultoria e nos termos de identidade. |
| Financeiro | Os papéis comerciais e financeiros operam contratos. Não há reprodução integral do cadastro financeiro do HTML. |
| Controle de custos de IA | O uso dos modelos e o simulador de custo utilizam operações e tokens registrados na demonstração. |
| Suporte | O perfil consulta o diretório no escopo autorizado. Não há cadastro de chamados equivalente ao do HTML. |

## Firefox instalado em 29 de dezembro de 2026

O [roteiro de navegação no Firefox](aceite-firefox-local.md) passou pelos 15 perfis da demonstração em 1.340 e 320 px. Com o histórico usado nesta rodada, o teste abriu 129 destinos em cada largura. O total inclui atalhos repetidos entre perfis e áreas exibidas após a escolha de um ciclo. A quantidade depende das permissões e dos dados.

No Firefox 157, a comparação com o HTML de referência percorreu as 22 áreas da empresa. As cinco medidas de entrada e as 21 propriedades de estilo do painel verificadas em tela ampla coincidiram. Essa medição abrange o cartão de entrada, o logotipo, as fontes, as cores, a barra lateral, o título e os espaçamentos principais.

Os atalhos de evidências e atas, pareceres, exportação do histórico e transferência agora indicam o recurso que abrem. A autorização temporária à Rumo ainda não tem tela e fluxo equivalentes. Os cadastros financeiro e de chamados continuam com as diferenças descritas acima. Pesquisa pulso continua sinalizada como prevista. A posição dos controles de demonstração, os agrupamentos de formulários e o conteúdo condicionado aos dados diferem do protótipo.

## Resultado da conferência local de 28 de dezembro de 2026

**O layout não está aplicado integralmente em todas as telas.** A entrada, a identidade e a navegação compartilham elementos da V8.1.12. Na empresa, a aplicação ainda apresenta vários recursos como seções dentro do ciclo. A referência usa páginas independentes. Os atalhos da Administração Alfa incluem propostas e contratos, enquanto a escuta e as evidências aparecem no contexto dos dados. A quantidade de atalhos, isoladamente, não comprova a cobertura das áreas.

Foram corrigidos o aviso de chaves repetidas na Jornada, a abertura da Jornada e do Plano pelo menu, a repetição dos indicadores do plano aberto e o excesso de largura do seletor de perfil e das legendas do questionário. O teste diferencia os campos visíveis dos que o navegador mantém em seções fechadas.

Na rodada final com Playwright 1.66.1, os três motores percorreram os 15 perfis da demonstração, os 22 atalhos iniciais da Administração Alfa, as oito páginas de cinco perguntas e a página de perguntas abertas. Foram usadas larguras de 320, 390, 768, 1.000, 1.001 e 1.280 px. Os painéis expandidos e os atalhos usam subconjuntos dessas larguras. Cada verificação corresponde a uma combinação de estado da interface e largura, com 1.179 verificações ao todo.

| Motor | Verificações | Falhas | Excesso máximo na largura da página |
| --- | ---: | ---: | ---: |
| Chromium | 393 | 0 | 0 px |
| Firefox | 393 | 0 | 0 px |
| WebKit | 393 | 0 | 0 px |

Na versão 1.56.1, o processo de rede do WebKit registrou falhas internas da GLib, inclusive em uma execução isolada. O roteiro passou a usar a imagem e o controlador 1.66.1 e a aguardar o destino ativo pelo nome após a escolha do ciclo. A nova rodada concluiu o acesso a Documentos NR-1 e não repetiu as interrupções. O Firefox do sistema também perdeu conexão com o geckodriver em tentativas anteriores. Os percursos foram repetidos até a conclusão.

O ensaio com login individual e provedor de teste abriu a matriz e dez execuções em 390 e 1.200 px, verificou o prazo real da exportação e percorreu o convite externo com código por e-mail local. Em duas sessões independentes, a primeira saiu por inatividade em 30,9 minutos. A segunda permaneceu aberta. A saída local e a global também foram conferidas.

### Demais testes locais

| Roteiro | Resultado |
| --- | --- |
| API e banco | Passaram os 66 testes HTTP de demonstração, os testes Go nos modos verificados, o `go vet`, os testes de instrumento e apuração e a verificação SQL do pulso. |
| Cálculo e rótulos | Passaram 21 casos de cálculo e quatro testes Node de rótulos de portabilidade. O verificador de cálculo mantém pendente a confirmação do recorte mínimo de cinco pessoas. |
| Cópia e migração | A restauração conferiu 56 grupos. A passagem da migração 61 para a 66 preservou dois ciclos e quatro originais. Em outra cópia, duas leituras de originais corresponderam ao manifesto e outras quatro foram recusadas à empresa sem permissão. |
| Portabilidade e acesso externo | O ensaio de duas abas verificou a expiração real de 15 minutos, o reenvio e a confirmação com resposta perdida. O percurso repetido conferiu os originais e o histórico de 320 a 1.200 px. A pasta externa bloqueou downloads revogados antes e durante a transferência. |
| Instrumentos e escuta | A importação assistida verificou os valores originais, a revisão e o custo com serviço simulado. A escuta preservou os rascunhos e a retirada do módulo removeu as informações da aba. Também foi possível registrar a nota com o serviço desligado. |

Na amostra exploratória de seis notas fictícias, o Qwen3-Embedding 0,6B sugeriu o tema esperado em cinco casos e o Qwen2.5 1,5B em três. O Qwen2.5 atingiu o limite de três minutos quando concorreu com um navegador em carga intensa. A repetição isolada terminou. Esses resultados não validam o uso sem revisão humana.

## Como reproduzir

Com os repositórios lado a lado e as imagens locais de desenvolvimento preparadas, execute na raiz da API.

```sh
python3 -B tests/layout_containers.py --saida /tmp/rumo-layout
```

O roteiro usa a imagem Playwright 1.66.1, PostgreSQL, a API e o frontend em contêineres temporários. Na primeira execução obtém o controlador de navegador no diretório de testes. A opção `--rapido chromium` reduz a quantidade de perfis e larguras. A opção `--saida` conserva as capturas PNG e um JSON por navegador. Use uma pasta exclusiva para os testes. Os dados são fictícios.

Após uma execução completa com Chromium, abra o `index.html` da pasta de saída. O comparativo reúne as capturas das 22 áreas da empresa, indica onde não há tela independente e inclui as telas administrativas de referência. Para testar um motor por vez, acrescente `chromium`, `firefox` ou `webkit` ao comando.

O [teste de navegador](../tests/layout.cjs) abre o HTML com as fontes servidas localmente, registra as áreas de referência e compara propriedades calculadas da entrada, identidade, cabeçalho, navegação e espaçamentos. Na aplicação, percorre os perfis, abre painéis, verifica o menu móvel e mede o conteúdo e os controles. Rolagem em uma tabela longa é permitida dentro do seu contêiner. Rolagem lateral da página é falha. As capturas permitem inspecionar diferenças de composição e conteúdo que essas medidas não detectam.

A comparação automatizada cobre elementos da interface e estados específicos. A equivalência visual integral requer a conferência dos demais estados de dados, permissões, diálogos e documentos. O WebKit no Linux não cobre o Safari no iPhone físico.
