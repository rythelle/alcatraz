# Comandos

## TUI interativa

A TUI é a forma mais fácil de tocar o Alcatraz. Abra quando quiser com `alcatraz` (sem argumentos). Navegue com as setas ou `j`/`k`, `Enter` para selecionar, `q` para sair.

**Telas (aperte a tecla para pular):**

| Tela | Tecla | O que faz |
| --- | --- | --- |
| **Dashboard** | `d` | Menu de todas as operações (o padrão ao abrir) |
| **Run** | `r` | Sobe a sandbox com um caminho de projeto ou um alias salvo |
| **Exec** | `e` | Roda um comando avulso dentro do container sem abrir shell |
| **Shell** | `s` | Abre um shell bash/zsh interativo (sobe o container se preciso) |
| **Workspaces** | `w` | Vê e troca entre projetos. O `s` abre um shell em um deles, sem reiniciar o container se ele já estiver montado (via `PROJECT_PATHS`, por exemplo) |
| **Status** | `t` | Confere se os containers estão rodando, o workspace atual e o uso de recursos |
| **Stats** | (nenhuma) | Uso de tokens e custo por dia e modelo, medido pelo Guard |
| **Sessions** | (nenhuma) | Conversas de IA retomáveis por modelo. Aperte `1` a `4` para reabrir uma num shell (roda `claude --continue` e companhia), ou `s` para um shell simples |
| **Checkpoints** | (nenhuma) | Navega pelos snapshots do workspace e faz rollback no lugar. Digite um `#` ou hash, deixe vazio para o mais recente, e confirme |
| **Logs** | `l` | Acompanha os logs ao vivo dos serviços `alcatraz`, `guard` ou `squid` |
| **Tests** | `x` | Roda `test-guard` (testes de padrões do Guard) ou `test-security` (a suíte de isolamento) |
| **Guard** | `g` | Gerencia as regras do Guard: adiciona, lista, testa ou audita redações. É a versão TUI do `alcatraz guard` |

**Fluxos comuns:**

- **Iniciar um projeto:** aperte `r`, digite caminho ou alias, `Enter`
- **Rodar um comando:** aperte `e`, digite o comando, `Enter`. Sem prompt de shell, ele só executa
- **Ver status:** aperte `t` para ver containers rodando e o workspace atual
- **Gerenciar regras do Guard:** aperte `g` para adicionar redações próprias, testar padrões e ver o modo
- **Ver logs:** aperte `l`, escolha o serviço (alcatraz/guard/squid) e acompanhe a saída ao vivo
- **Salvar um atalho de projeto:** na tela Run, digite o caminho e aperte `Enter`. Vai aparecer a opção de salvar como alias para a próxima vez
- **Reconstruir a imagem:** Dashboard → **Rebuild & Run** → confirme. Você precisa disso depois de mudar o código do Guard ou o `Dockerfile.alcatraz`, por exemplo para pegar recursos novos como o `stats`. Nada se perde: credenciais, sessões, caches e a memória do Mega Brain vivem em volumes ou caminhos do host, e só o `/tmp` é limpo.

**Dentro da tela Guard (aperte `g`):**

- `a` adiciona uma regra nova, literal ou regex
- `l` lista suas regras próprias com os valores mascarados
- `t` passa um texto pelo motor de redação ao vivo
- `s` mostra o modo atual (balanced ou strict)
- `m` alterna o modo entre balanced e strict
- `d` apaga uma regra própria
- `u` mostra a auditoria do que foi redigido desde a inicialização
- `r` mostra o status de recarga do `guard-rules.yml`

**Dicas:**

- Se o container não estiver rodando, a maioria das telas sobe ele para você.
- Toda a navegação de menu funciona sem mouse.
- Aperte `?` em qualquer tela para a ajuda de contexto, onde ela existir.

## Comandos

Tudo passa pelo `alcatraz`.

```bash
alcatraz                          # TUI interativa
alcatraz run [PATH|ALIAS]         # Sobe a sandbox montando PATH ou um alias salvo (salva como favorito)
alcatraz run --rebuild            # Sobe forçando a reconstrução da imagem
alcatraz shell [PATH|ALIAS]       # Abre um shell (sobe, ou reinicia para montar o projeto, se preciso)
alcatraz exec 'COMANDO'           # Roda um comando avulso no container
alcatraz modules [NOME on|off]    # Lista/alterna módulos opcionais (edita o .env)
alcatraz spawn "<tarefa>"         # [módulo] Roda uma tarefa numa sandbox irmã descartável
alcatraz spawn-watch              # [módulo] Atende do host os pedidos de spawn/websearch feitos no shell
alcatraz stop                     # Para todos os containers
alcatraz status                   # Mostra o status e o workspace atual
alcatraz stats                    # [módulo] Relatório de uso de tokens/custo medido pelo Guard
alcatraz sessions                 # [módulo] Lista sessões de IA retomáveis por modelo
alcatraz logs [SERVIÇO]           # Acompanha logs: alcatraz (padrão), guard, squid
alcatraz save NOME [PATH]         # Salva um alias de workspace
alcatraz list                     # Lista os aliases salvos
alcatraz remove NOME              # Remove um alias salvo
alcatraz clean                    # Para + apaga containers e volumes (destrutivo)
alcatraz checkpoint [MSG]         # [módulo] Tira um snapshot do workspace (automático no run/exec)
alcatraz checkpoints              # [módulo] Lista os checkpoints do workspace
alcatraz rollback [N|HASH]        # [módulo] Restaura os arquivos do workspace para um checkpoint
alcatraz resources                # Estatísticas de recursos do Docker ao vivo
alcatraz guard ...                # Gerencia as regras do Guard (add/list/mode/test/status/audit/allow/mocks)
alcatraz build                    # Constrói as imagens localmente (após editar squid.d/ ou os Dockerfiles)
alcatraz version                  # Mostra a versão da CLI
alcatraz completion SHELL         # Script de completion (bash, zsh, fish, powershell)
alcatraz test-guard               # Roda os testes do sanitizador do Guard
alcatraz test-security            # Roda a suíte completa de isolamento de segurança
```

Comandos marcados com `[módulo]` pertencem a um módulo (checkpoints, sessions e stats vêm ligados; spawn e websearch são opt-in). Quando o módulo está
desligado eles somem do `--help` e imprimem um aviso "enable with `ALCATRAZ_MOD_…=on`" em
vez de rodar. Veja [Módulos](../../README.pt-BR.md#o-core-e-os-módulos-ao-redor-dele).

O subcomando `guard` gerencia o `~/.alcatraz/guard-rules.yml`. Veja [Guard](guard.md#guard):

```bash
alcatraz guard add --name <n> --literal <valor>   # ou --regex <padrão>
alcatraz guard list                               # regras próprias (mascaradas)
alcatraz guard mode balanced|strict               # mostra ou define a sensibilidade
alcatraz guard test "<texto>"                     # passa o texto pelo motor ao vivo
alcatraz guard status                             # regras, modo, estado de recarga
alcatraz guard audit                              # o que foi redigido
alcatraz guard allow "<valor>" --type cpf         # deixa passar um literal de mock (mocks.yml do projeto)
alcatraz guard allow "<valor>" --global           # …ou na allowlist do guard-rules.yml
alcatraz guard mocks                              # todos os valores sempre liberados, por origem
alcatraz guard mocks --approve                    # aprova neste host os valores PENDENTES dos projetos
```

**Aliases de workspace** deixam você trocar de projeto sem digitar caminhos inteiros:

```bash
alcatraz save api ~/projects/my-api
alcatraz save web ~/projects/my-web

alcatraz run api    # monta ~/projects/my-api
alcatraz stop
alcatraz run web    # monta ~/projects/my-web
```

### Checkpoints de workspace: um botão de desfazer para seus arquivos

Um checkpoint é um snapshot dos **arquivos do seu projeto** ao qual você pode voltar. Pense
nele como um desfazer no nível da sandbox. Funciona para **todos** os modelos, não só para
o `/rewind` do Claude, e reverte até **efeitos colaterais de bash** que um rewind no nível
do chat não alcança: um script que apagou arquivos, uma refatoração que descarrilhou, uma
sobrescrita.

**Como ele não atrapalha.** Todo `alcatraz run` e `exec` tira um snapshot automático,
respeitando o `.gitignore`, e o guarda num *repositório sombra* no host
(`~/.alcatraz/checkpoints/`), fora do projeto. Isso nunca toca nas suas branches, no que
está staged, no seu índice de trabalho nem no histórico de commits, e nunca roda git sobre
o `.git` do projeto: o sandbox pode escrever nessa pasta, então a config dela (hooks,
`core.fsmonitor`, filtros) nunca é confiada no host. É uma linha do tempo paralela que só o
Alcatraz enxerga, e o sandbox não consegue reescrevê-la. O único requisito é o projeto ser
um repositório git, então rode `git init` se não for. Snapshots tirados antes desta mudança
ficaram em `refs/alcatraz/checkpoints` no repositório do projeto.

**Pela TUI**, abra **Checkpoints** no menu principal. Ele lista seus snapshots com o 1 sendo
o mais recente, você digita um número ou um hash, e ele faz o rollback ali mesmo.

**Pela CLI:**

```bash
alcatraz checkpoints                 # lista: 1. 03824f8  2026-07-04 20:50  auto: session start
alcatraz rollback                    # restaura o snapshot mais recente
alcatraz rollback 3                  # ...ou o 3º (ou um hash de commit)
alcatraz checkpoint "pre-refactor"   # tira um snapshot manual com rótulo
```

**O rollback também é reversível.** Antes de restaurar, ele tira um snapshot do estado atual
e imprime o hash, então se você voltou longe demais, `alcatraz rollback <hash>` te traz para
frente de novo. Desligue os snapshots automáticos com `ALCATRAZ_AUTO_CHECKPOINT=0`.

> **Checkpoints e sessions.** Eles desfazem coisas diferentes. Um **checkpoint** restaura
> seus **arquivos**, o que está em disco. Uma **sessão** (abaixo) restaura uma **conversa**
> de IA, o contexto do modelo. Eles se complementam: dá para reabrir a conversa de ontem *e*
> voltar os arquivos para um ponto bom conhecido.

**O `PROJECT_PATHS`** vai no `.env` e monta projetos extras ao lado do ativo. Todos os projetos, o iniciado com `alcatraz run` e cada caminho em `PROJECT_PATHS`, aparecem em `/workspace/projects/<nome-da-pasta>` dentro do container:

```bash
# .env
PROJECT_PATHS=/home/voce/projects/api,/home/voce/projects/web
# Dentro do container:
#   /workspace/projects/my-app   ← projeto ativo (do alcatraz run)
#   /workspace/projects/api      ← de PROJECT_PATHS
#   /workspace/projects/web      ← de PROJECT_PATHS
```

**O que sobrevive aos ciclos de `stop` e `run`:**

| Dado                         | Sobrevive | Armazenamento                    |
| ---------------------------- | --------- | -------------------------------- |
| Os arquivos do seu projeto   | Sim       | Bind mount do host (`/workspace/projects/<nome>`) |
| Auth do Claude / opencode    | Sim       | Volumes nomeados                 |
| Sessões de IA / histórico    | Sim       | Volumes nomeados (`~/.claude`, `~/.codex`, `~/.gemini`, estado do opencode) |
| Cache do npm                 | Sim       | Volumes nomeados                 |
| Memória do Mega Brain        | Sim       | Caminho no host (`AI_CONTEXT_PATH`) |
| `/tmp`, histórico do shell   | Não       | tmpfs, limpo no stop             |

> O `alcatraz clean` remove tudo, volumes nomeados inclusive. Use só quando quiser zerar o estado por completo.

### Retomando sessões: continuar uma conversa de IA

Uma *sessão* é uma conversa de IA salva que dá para retomar de onde parou. Cada CLI guarda
seu histórico num volume nomeado, então as sessões sobrevivem aos ciclos de `stop` e `run`
e até a uma reconstrução de imagem. Só o `alcatraz clean` apaga.

**O que é a tela Sessions.** Abra **Sessions** no menu principal e você recebe uma única
**lista navegável, da mais nova para a mais antiga**. Só aparecem as ferramentas que de fato
têm sessões salvas, então nada de parede de linhas vazias. Cada linha é uma sessão
retomável:

```
   TOOL       TITLE                                    PROJECT           WHEN
▶  Claude     Corrigir acentuação no login             retro-job-hub     2026-07-05 02:33
   Claude     add-resume-export                        resume-adapter    2026-07-04 18:12
   Codex      Adicionar retry no cliente da API        retro-job-hub     2026-07-04 02:33
   opencode   1 session (latest)                       1 session (lat…   2026-07-03 21:40

  ↑/↓ select • enter resume • s shell • r refresh • ESC back
```

O **TITLE** é a coisa mais explícita que se sabe da sessão: um título manual (`/rename` no
Claude, thread renomeada no Codex), depois a tarefa ativa do Mega Brain em que a sessão
trabalhou, depois o resumo gerado pela própria CLI (Claude), depois a primeira mensagem que
você digitou (~60 caracteres) e, por fim, o nome do projeto. Um arquivo de sessão corrompido
só cai para a próxima fonte: a sessão sempre aparece.

Selecione uma e aperte **enter**. O Alcatraz abre um shell que a retoma e continua
interativo. Sessões do Claude e do Codex são listadas **individualmente**: cada linha carrega
o diretório real do projeto e o id, lidos do arquivo da sessão, então o enter roda
`claude --resume <id>` / `codex resume <id>` no projeto certo. Gemini e opencode ganham uma
linha cada, que chama o seletor nativo deles ou continua a mais recente.

**Escolhendo *qual* sessão pela CLI:**

| CLI | Retomar a mais recente | Escolher uma específica |
|---|---|---|
| Claude Code | `claude --continue` | `claude --resume` (seletor) ou `claude --resume <id>` |
| Codex | `codex resume` (seletor) | `codex resume` e escolher |
| Gemini CLI | não tem | salve com `/chat save <tag>`, depois `/chat resume <tag>` |
| opencode | `opencode --continue` | `opencode --session <id>` |

**Sessões são por projeto.** Uma sessão pertence ao diretório do projeto onde foi criada, e
retomar age sobre o projeto *ativo*. Para alcançar as sessões de outro projeto, troque o
projeto ativo em **Workspaces** primeiro e então abra Sessions. Num shell você também pode
simplesmente dar `cd` no projeto e rodar `claude --resume` lá.

### `alcatraz spawn`: sandboxes irmãs descartáveis

O `spawn` joga a exploração barulhenta, tipo ler arquivos grandes ou perseguir cadeias de
chamadas, para uma irmã descartável da sandbox. Ela recebe o projeto somente leitura e o
mesmo egresso Guard e Lighthouse, roda uma tarefa de forma não interativa e devolve só a
conclusão, para a sessão principal ficar enxuta. Uma ponte dentro do shell deixa um agente
pedir um spawn sem nunca ganhar acesso ao Docker.

É um **módulo opcional, desligado por padrão**. Ative com `ALCATRAZ_MOD_SPAWN=on`, ou pela
tela Modules da TUI. Para a história completa, as flags e a ponte de pedidos, veja
**[docs/pt-BR/modules/spawn.md](modules/spawn.md)**.

### `websearch`: pesquisar na web de dentro da jaula

A sandbox não tem rota para a internet, e motores de busca ficam fora da allowlist de
propósito. O `websearch` não muda isso. Ele pede ao **host** que faça uma consulta e imprime
os resultados de volta no shell, então os achados de um agente caem direto no contexto dele.

```bash
# dentro do alcatraz shell
websearch "bun 1.2 breaking changes"
```

No host, o `alcatraz spawn-watch` (alias `alcatraz bridge`) atende o pedido. Nenhum agente e
nenhum shell rodam para uma busca: um pedido aprovado é exatamente um GET https. Como a
própria query sai da caixa, ela precisa parecer termos de busca (uma linha, no máximo 256
caracteres, sem URLs ou blobs codificados), passa pelo motor do Guard e é recusada de cara
se carregar um segredo, um humano aprova cada uma, e tudo é limitado por taxa e registrado.

É um **módulo opcional, desligado por padrão**. Ative com `ALCATRAZ_MOD_WEBSEARCH=on`. Para
a história completa e o modelo de ameaça, veja
**[docs/pt-BR/modules/websearch.md](modules/websearch.md)**.
