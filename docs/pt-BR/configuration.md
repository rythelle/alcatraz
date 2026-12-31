# Configuração

## Credenciais

As credenciais OAuth ficam em volumes Docker nomeados e sobrevivem entre sessões. Autentique uma vez e esqueça.

| Ferramenta         | Como funciona a autenticação                              |
| ------------------ | --------------------------------------------------------- |
| **Claude Code**    | OAuth: rode `claude` dentro do container uma vez          |
| **Gemini CLI**     | OAuth: rode `gemini auth` dentro do container uma vez     |
| **OpenAI / Codex** | Chave de API: defina `OPENAI_API_KEY` no `.env`           |
| **opencode**       | Chave do provedor: defina `ANTHROPIC_API_KEY` ou similar no `.env` |

**Primeira configuração de OAuth:**

```bash
alcatraz shell
# Dentro do container:
claude        # abre o navegador para o OAuth (Claude Code)
gemini auth   # fluxo de autenticação interativo (Gemini CLI)
exit
# As credenciais sobrevivem ao stop/run, então você faz isso uma vez só
```

> **Nota:** rode `alcatraz clean && alcatraz run <projeto>` uma vez depois de instalar ou atualizar, para criar o volume do diretório home. Depois disso, as credenciais OAuth sobrevivem ao `alcatraz stop`.

**Chaves de API (OpenAI, opencode):**

```bash
# No .env:
OPENAI_API_KEY=sk-...
ANTHROPIC_API_KEY=sk-ant-...
```

### Identidade git e tokens de repositório

Para toda IA commitar como você e conseguir dar push sem improvisar, defina no `.env`:

```bash
ALCATRAZ_GIT_NAME="Seu Nome"
ALCATRAZ_GIT_EMAIL=voce@users.noreply.github.com
ALCATRAZ_GIT_TOKEN_GITHUB=github_pat_...     # fine-grained, limitado aos repos que a IA precisa
ALCATRAZ_GIT_TOKEN_GITLAB=glpat-...          # opcional
ALCATRAZ_GITLAB_HOST=gitlab.com              # ou seu GitLab self-hosted
```

- A identidade é gravada com `git config --global` no boot. O `user.name` / `user.email`
  do próprio repo continua valendo.
- Os tokens nunca vão para o disco. O `~/.gitconfig` só aponta um credential helper
  (`alcatraz-git-credential`) que lê o token do ambiente na hora do push/fetch; nada fica no
  volume persistido do home nem numa URL de remote (`git remote -v`). Também são exportados
  como `GH_TOKEN` / `GITLAB_TOKEN` para o `gh` / `glab`.
- O host do GitLab entra na allowlist do Lighthouse **só enquanto** houver token do GitLab.
- Use tokens fine-grained limitados aos repos que a IA deve mexer (GitHub: *Contents: read
  and write*; GitLab: project access token com `read_repository` / `write_repository`). Se
  um agente ecoar um deles, o Guard redige.
- Commits de checkpoint mantêm a identidade própria `alcatraz <checkpoint@alcatraz.local>`.

## Módulos opcionais

Estes vêm **desligados por padrão**. Ligue um pela tela **Modules** da TUI, com
`alcatraz modules <nome> on` ou pelo bloco de módulos do `.env`, e rode `alcatraz run`.
Cada um tem uma página própria com a história completa:

- **[Mega Brain](modules/mega-brain.md)** dá memória persistente por projeto,
  que carrega no início da sessão e salva no fim, entre sessões e modelos. O
  `mega-brain pause` e o `resume` interrompem uma tarefa no meio e retomam depois, sem
  depender do `--resume` nativo da ferramenta. Caminho do vault: `AI_CONTEXT_PATH`. Ative
  com `ALCATRAZ_MOD_MEGABRAIN=on`.

- **[spawn](modules/spawn.md)** joga a exploração barulhenta para uma sandbox
  irmã descartável (projeto somente leitura, mesmo egresso Guard e Lighthouse), roda uma
  tarefa de forma não interativa e devolve só a conclusão, mantendo a sessão principal
  enxuta. Ative com `ALCATRAZ_MOD_SPAWN=on`.

- **[websearch](modules/websearch.md)** deixa a sandbox pedir ao *host* uma
  busca na web e imprime os resultados ali no shell, sem colocar um único motor de busca na
  allowlist do Lighthouse. O host não roda agente nenhum para isso: um pedido aprovado é
  exatamente um GET https. Toda query é validada, checada pelo Guard, aprovada por um
  humano e registrada. Ative com `ALCATRAZ_MOD_WEBSEARCH=on`.

Independentemente dos módulos, toda sessão de IA começa com um bloco curto
**`alcatraz-instructions`**: os valores de mock que o Guard deixa passar (sempre), uma regra
de "diga o porquê e o que foi rejeitado" em decisões não triviais (sempre), mais a regra de
memória do Mega Brain quando esse módulo está ligado.

## Configuração (`.env`)

Copie o `.env.example` para `.env` e ajuste. O Docker Compose lê o `.env` automaticamente na inicialização.

| Variável | Padrão | Descrição |
| -------- | ------ | --------- |
| `OPENAI_API_KEY` | (nenhum) | Chave de API da OpenAI / Codex. Injetada no container em tempo de execução. |
| `ANTHROPIC_API_KEY` | (nenhum) | Chave de API para o opencode (backend Anthropic) ou outras ferramentas que leem esta variável. |
| `GOOGLE_API_KEY` | (nenhum) | Chave de API do Google / Gemini (auth por chave, alternativa ao OAuth). |
| `AI_CONTEXT_PATH` | `./.ai-context` | Caminho no host para o vault de memória do Mega Brain. Aponte para uma pasta do Obsidian ou OneDrive para sincronizar entre máquinas. |
| `PROJECT_PATHS` | (nenhum) | Lista separada por vírgulas de caminhos de projeto extras para montar ao lado do workspace ativo. Cada um aparece em `/workspace/projects/<nome-da-pasta>` dentro do container. |
| `ALCATRAZ_VAULT` | `1` | Tokenização reversível do Guard. `1` significa que as redações viram tokens opacos restaurados no caminho da resposta; `0` significa marcadores destrutivos `[REDACTED]`. |
| `MEGABRAIN_AUTOSAVE_SECS` | `300` | Intervalo do autosave periódico do Mega Brain, em segundos. `0` desliga o timer, embora o snapshot no SIGTERM continue valendo. |
| `NODE_VERSION` | `22.19` | Versão do Node.js pré-instalada no container via NVM. Mude antes de reconstruir (`alcatraz run --rebuild`). |
| `MEGABRAIN_GROUP_PREFIX` | (nenhum) | Opcional. Repositórios cujo nome começa com este prefixo são agrupados numa subpasta do vault. Use junto com `MEGABRAIN_GROUP_DIR`. |
| `MEGABRAIN_GROUP_DIR` | (nenhum) | Nome da subpasta do vault usada quando um repositório casa com `MEGABRAIN_GROUP_PREFIX`. Por exemplo, prefixo `acme-` e dir `Acme` dá `{vault}/Acme/acme-web`. |
| `COMPOSE_PROJECT_NAME` | `alcatraz` | Nome do projeto no Docker Compose. Controla o prefixo do nome dos containers. Mude só se rodar várias instâncias do Alcatraz. |
| `ALCATRAZ_MOD_CHECKPOINTS` | `on` | Módulo de rede de segurança: desfazer arquivos do workspace (checkpoints e rollback). |
| `ALCATRAZ_MOD_SESSIONS` | `on` | Módulo de rede de segurança: listar e retomar conversas de IA. |
| `ALCATRAZ_MOD_STATS` | `on` | Módulo de rede de segurança: relatório de tokens e custo medido pelo Guard. |
| `ALCATRAZ_MOD_MEGABRAIN` | `off` | Módulo opt-in: memória persistente por projeto. Veja [docs/pt-BR/modules/mega-brain.md](modules/mega-brain.md). |
| `ALCATRAZ_MOD_SPAWN` | `off` | Módulo opt-in: sandboxes irmãs descartáveis. Veja [docs/pt-BR/modules/spawn.md](modules/spawn.md). |
| `ALCATRAZ_MOD_WEBSEARCH` | `off` | Módulo opt-in: buscas na web feitas pelo host. Veja [docs/pt-BR/modules/websearch.md](modules/websearch.md). |
| `ALCATRAZ_GIT_NAME` / `ALCATRAZ_GIT_EMAIL` | (nenhum) | Identidade git global dentro da sandbox. Vazio não mexe no git. |
| `ALCATRAZ_GIT_TOKEN_GITHUB` | (nenhum) | Token do GitHub, entregue ao git por um credential helper a partir do ambiente (nunca gravado em disco). Também `GH_TOKEN`. |
| `ALCATRAZ_GIT_TOKEN_GITLAB` | (nenhum) | Token do GitLab, mesmo mecanismo. Também `GITLAB_TOKEN`. Sua presença libera o `ALCATRAZ_GITLAB_HOST` no Lighthouse. |
| `ALCATRAZ_GITLAB_HOST` | `gitlab.com` | Host do GitLab para o token acima. |
| `ALCATRAZ_SEARCH_PROVIDER` | auto | websearch, lado host: `ddg` (sem chave), `brave` ou `searxng`. |
| `BRAVE_SEARCH_API_KEY` | (nenhum) | websearch, lado host: seleciona e autentica o provedor Brave. |
| `ALCATRAZ_SEARXNG_URL` | (nenhum) | websearch, lado host: URL base de uma instância SearXNG que devolva JSON. |

O bloco `ALCATRAZ_MOD_*` é a fonte única da verdade para o estado dos módulos,
compartilhada pela CLI e pela tela Modules da TUI. Um valor definido no
ambiente sobrescreve a linha do `.env`. Uma instalação existente sem o bloco de módulos
recebe os padrões injetados uma vez, com um aviso, então ninguém perde um recurso em
silêncio.

**Exemplo de `.env`:**

```bash
OPENAI_API_KEY=sk-...
ANTHROPIC_API_KEY=sk-ant-...
AI_CONTEXT_PATH=/mnt/c/Users/seu-usuario/OneDrive/Documents/AIContext
PROJECT_PATHS=/home/seu-usuario/projects/api,/home/seu-usuario/projects/shared-lib
```
