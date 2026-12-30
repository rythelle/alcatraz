*[English](../../modules/routing.md) · [Português](routing.md)*

# Roteamento de modelo: tarefas triviais num modelo pequeno

> **Módulo opcional (opt-in, desligado por padrão).** Ative com
> `ALCATRAZ_MOD_ROUTING=on` no `.env`, ou pela tela **Modules** da TUI, e rode
> `alcatraz run`.

Achar um arquivo, renomear um símbolo ou editar três linhas não precisa do modelo grande
da sessão. Com o roteamento ligado, toda sessão de IA começa com uma regra curta mandando
delegar essas tarefas a um modelo pequeno, e o destino da delegação é instalado em cada CLI.

## Dois níveis

A fonte única é [`routing/tiers.md`](../../../routing/tiers.md):

| Nível | Exemplos | Claude | Codex |
|---|---|---|---|
| `small` | achar arquivo/símbolo, renomear, editar ≤ ~10 linhas, ler/resumir um arquivo, rodar testes | subagente `quick` em `ALCATRAZ_ROUTING_CLAUDE_SMALL` (padrão `haiku`) | `codex exec -m $ALCATRAZ_ROUTING_CODEX_SMALL "<tarefa>"` |
| `main` | todo o resto | modelo da sessão | modelo da sessão |

Se o resultado do `small` falhar ou vier incompleto, o modelo principal faz a tarefa ele
mesmo, sem delegar de novo.

## O que é instalado

| CLI | Destino da delegação | Instruções |
|---|---|---|
| Claude Code | `~/.claude/agents/quick.md` (`model:` vindo do `.env`; ferramentas Read, Grep, Glob, Edit, Bash), gerado no boot a partir de `routing/agents/quick.md` | parte de roteamento do bloco de início de sessão |
| Codex | nada a instalar: o Codex não tem modelo por agente, então o texto manda rodar `codex exec -m <modelo>` | mesmo bloco; sem linha de delegação quando não há modelo |
| opencode | `~/.config/opencode/agent/quick.md`, só com `ALCATRAZ_ROUTING_OPENCODE_SMALL` definido (`provider/model`) | mesmo bloco |
| Gemini | nenhum | mesmo bloco (tarefas pequenas, curtas) |

Desligar o módulo remove os agentes gerados no próximo boot. Um `quick.md` escrito por você
nunca é sobrescrito nem removido: só arquivos com o marcador `alcatraz-routing:` são tocados.

## Configuração

```env
ALCATRAZ_MOD_ROUTING=on
ALCATRAZ_ROUTING_CLAUDE_SMALL=haiku
ALCATRAZ_ROUTING_CODEX_SMALL=gpt-6-luna            # vazio = o Codex faz as tarefas pequenas
ALCATRAZ_ROUTING_OPENCODE_SMALL=anthropic/claude-haiku-5-5
```

Nomes de modelo mudam com frequência; por isso ficam no `.env`, não no código.

## O bloco de início de sessão

O roteamento é uma parte do bloco `alcatraz-instructions`, montado por `alcatraz-helper
instructions` a cada início de sessão (Claude, Codex e Gemini pelos hooks `SessionStart`,
opencode pelo plugin):

| Parte | Incluída quando |
|---|---|
| Roteamento de modelo | `ALCATRAZ_MOD_ROUTING=on` |
| Reforço do Mega Brain | `ALCATRAZ_MOD_MEGABRAIN=on` |
| Lista efetiva de mocks (allowlist do Guard) | sempre |
| Regra de justificar decisões | sempre |
