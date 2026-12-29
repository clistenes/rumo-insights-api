# Navegação local no Firefox

O roteiro usa o Firefox instalado e o geckodriver no `PATH`. Cada execução cria um perfil temporário sem janela. O teste consulta a demonstração já ativa em `http://localhost:3000`, com a API em `http://localhost:8080`. Use as seis cargas de demonstração no PostgreSQL local. A preparação do banco está no [guia da API](../README.md).

Com os projetos lado a lado, a partir da pasta da API, execute

```sh
docker compose up -d --build --wait api mailpit
docker compose -f ../app/compose.yml up -d --build --wait frontend
python3 -B tests/navegador_sistema.py
python3 -B tests/navegador_sistema.py --largura 320
```

O teste lê os perfis do seletor, abre os destinos de cada menu, verifica o item ativo e procura erros do navegador, alertas visíveis, identificadores repetidos e excesso de largura. Quando um grupo reúne mais de uma opção, o roteiro abre a primeira. Ao fim, confere a saída da demonstração e as rotas públicas de coleta e documentos sem convite.

As verificações com muitos registros dependem dos dados disponíveis. Em uma instalação pequena, o roteiro percorre os mesmos menus sem criar ciclos adicionais.

| Área | Verificação com histórico extenso |
| --- | --- |
| Painel da Alfa | Segunda página, busca vazia, busca por código, troca de ciclo e abertura dos resultados do ciclo escolhido |
| Jornada | Link para outro ciclo e abertura das evidências nos perfis autorizados |
| Exportação | Marcar um ciclo, mudar de página e voltar sem perder a marcação |
| Revisão técnica | Abrir a fila e carregar o conteúdo do parecer selecionado |
| Carteira da parceira | Escolher outra cliente e conferir os controles de atribuição correspondentes |

O roteiro não envia os formulários de negócio. Faça testes de gravação, revogação e restauração em instalações descartáveis. Para conferir o escopo visual, consulte o [mapa da V8.1.12](aceite-layout-v8.md).

## Medições de 29 de dezembro de 2026

Em cada largura, 1.340 e 320 px, o Firefox instalado percorreu 129 destinos nos 15 perfis, sem falhas detectadas pelo roteiro. O número de destinos inclui os que aparecem em vários perfis. Abaixo estão as alturas do documento antes e depois das correções, com a janela de 1.340 px e a mesma base de demonstração.

| Perfil | Antes | Depois |
| --- | ---: | ---: |
| Administração Beta | 51.361 px | 4.100 px |
| Joana | 46.480 px | 1.395 px |
| Carlos | 31.857 px | 1.029 px |
| Gestão da Horizonte | 10.292 px | 2.611 px |

A Alfa tinha 1.908 ciclos. Uma consulta completa demorou 5,03 s. A consulta do índice levou 0,15 s e a do primeiro detalhe, 0,02 s. A revisão técnica tinha 710 ciclos na fila. O JSON serializado em Python passou de cerca de 14,9 MB com todos os textos para 101 KB no índice. A fila resumida levou 0,16 s e o primeiro detalhe, 0,03 s. São amostras locais, sujeitas à carga da máquina, ao conteúdo e ao estado do cache.

Uma troca rápida de perfil podia registrar como falha de banco uma consulta interrompida pelo navegador. Antes da correção, três consultas concluídas geraram zero alertas e três canceladas geraram três alertas. A repetição após a correção gerou zero alertas em ambos os grupos. A API distingue o cancelamento de contexto pelo código 499. Falhas internas e prazos excedidos continuam seguindo o tratamento de erro anterior.

## Outras verificações locais

Os 75 testes HTTP da demonstração passaram em uma instalação descartável com as seis cargas, a API e o Mailpit. Passaram também os seis testes Node dos seletores e rótulos, os testes Go e o `go vet` nas compilações padrão e de demonstração.

| Roteiro no Firefox | Cenários exercitados |
| --- | --- |
| `navegador_individual.py` | Build estático, login de teste, Jornada, rascunho, coleta oficial, matriz, plano, documentos, exportação e saída |
| `navegador_ciclos.py` | Ciclos homônimos, criação, convite de teste e retorno ao oficial |
| `navegador_escuta.py` | Edição concorrente, revisão, cancelamento de sugestão e retirada de acesso em 320 px |
| `navegador_instrumento.py` | Conferência de trechos, valores originais, critérios, revisão desatualizada e custo |
| `navegador_visitante_demo.py` | Retirada de liberação antes do download e durante a transferência, seguida da revogação do convite |
| `navegador_retorno.py` | Recuperação em duas abas, ciclos homônimos, dez execuções em sete setores, originais e larguras de 320 a 1.200 px |

Os ensaios de sugestão usaram o serviço fictício local e exercitaram a indisponibilidade do serviço. A rodada usou o provedor local de identidade e dados de demonstração. Não incluiu avaliação de qualidade de modelos, serviços externos de produção nem espera pelos prazos reais das modalidades opcionais de longa duração.

## Reproduzir a seleção e a criação de ciclos

Com as imagens de desenvolvimento preparadas, execute `python3 -B tests/navegador_ciclos.py`. Esse roteiro cria uma instalação descartável com 42 ciclos homônimos. Confere a identificação das opções, a busca por código, a página seguinte, a escolha da Jornada e a seleção para exportação. Em seguida cria um novo ciclo pelo formulário, emite o convite de teste e volta ao ciclo oficial.

## Consultas da API

As rotas de listagem de ciclos na demonstração e de pareceres da Jornada aceitam `?view=index` para obter a lista resumida. O parâmetro `?cycle=<uuid>` limita o resultado ao ciclo escolhido. Os dois aceitam combinação. O retorno continua sendo uma lista. As verificações de módulo, empresa, função e designação são as mesmas da consulta completa em cada rota.

Os períodos e os identificadores dos setores no índice de ciclos permitem conferir sobreposição sem precisar carregar as respostas de todos os ciclos. A fila de pareceres só carrega os textos das alterações ao consultar os detalhes. O servidor mantém o retorno completo para quem consulta as rotas sem os parâmetros.
